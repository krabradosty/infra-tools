package main

import (
	"context"
	"fmt"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/grpc-ecosystem/go-grpc-middleware"
	"github.com/pkg/errors"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"infra-tools/fleet/config"
	"infra-tools/fleet/rpc"
	"infra-tools/fleet/scheduler"
	"infra-tools/foundation/database"
	"infra-tools/foundation/log"
	"infra-tools/foundation/telemetry"
	"infra-tools/proto/fleet/rpc/controller"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func main() {
	logger, err := log.Init()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	if err = run(context.Background(), logger); err != nil {
		logger.Error("Server fail: ", err)
		os.Exit(1)
	}
	logger.Info("Server successfully terminated")
}

func run(rootCtx context.Context, logger *zap.SugaredLogger) error {
	ctx, cancel := context.WithTimeout(rootCtx, 3*time.Second)
	defer cancel()
	gConf, err := config.Load(ctx, config.DefaultConfigPath)
	if err != nil {
		return err
	}
	logger.Info("Global config has been loaded")

	// ==============================================
	// Channel to listen for an interrupt or terminate signal from the OS.
	// Use a buffered channel because the signal package requires it.
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	// ================================================================
	// Set up Telemetry
	if gConf.Telemetry.Tracing.Enabled {
		tp, err := telemetry.SetupTraceProvider(ctx, "fleet", gConf.Version, gConf.Telemetry.Tracing.URL, gConf.Telemetry.Tracing.TLS)
		if err != nil {
			return err
		}
		defer func() {
			if err := tp.Shutdown(ctx); err != nil {
				logger.Error(err)
			}
		}()
	}

	// =========================================================================
	// Start Database
	db, err := database.Open(gConf.Postgres)
	if err != nil {
		return errors.Wrap(err, "connection to postgres")
	}
	defer func() {
		logger.Infof("Database Stopping : %s", gConf.Postgres.Host)
		if err := db.Close(); err != nil {
			logger.Info("Database connection failed to close gracefully: ", err)
		}
	}()
	logger.Info("Database is initialized")

	logger.Info("Config: ", gConf)

	// =========================================================================
	// AWS SDK
	ctx, cancel = context.WithTimeout(rootCtx, 3*time.Second)
	defer cancel()
	intConfig, err := awsConfig.LoadDefaultConfig(ctx, awsConfig.WithRegion(gConf.AWS.Int.Region))
	if err != nil {
		return errors.Wrap(err, "create aws int config")
	}
	stsSvc := sts.NewFromConfig(intConfig)
	prodConfig, err := awsConfig.LoadDefaultConfig(ctx, awsConfig.WithRegion(gConf.AWS.Prod.Region),
		awsConfig.WithCredentialsProvider(stscreds.NewAssumeRoleProvider(
			stsSvc,
			gConf.AWS.Prod.RoleToAssume,
			func(options *stscreds.AssumeRoleOptions) {
				options.RoleSessionName = "fleet_prod"
			},
		)),
	)
	if err != nil {
		return errors.Wrap(err, "create aws prod config")
	}

	prodEC2SDK := awsEC2SDK.NewFromConfig(prodConfig)
	intEC2SDK := awsEC2SDK.NewFromConfig(intConfig)

	// ==============================================
	// Run EC2 Scheduler
	sched := scheduler.NewScheduler(intEC2SDK, db, logger.With("module", "scheduler"))
	err = sched.InitializeEC2Stop(gConf.DevEnvs.EC2.SchedulerStopTime)
	if err != nil {
		return fmt.Errorf("fail to start ec2 stop scheduler: %w", err)
	}
	err = sched.InitializeIdleEC2Handler(gConf.DevEnvs.Readiness.ReadinessTimeout)
	if err != nil {
		return fmt.Errorf("fail to start failed ec2 handler: %w", err)
	}
	sched.StartAsync()

	// ==============================================
	// Run GRPC Server
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(gConf.Port))
	if err != nil {
		return errors.Wrap(err, "fail to start tcp listener")
	}
	server := grpc.NewServer(grpc.UnaryInterceptor(grpc_middleware.ChainUnaryServer(
		otelgrpc.UnaryServerInterceptor(),
	)))
	controllerServer := rpc.NewController(db, logger.With("module", "controller"), shutdown, prodEC2SDK, intEC2SDK,
		prodConfig, gConf.DevEnvs, gConf.GithubRunners)
	controller.RegisterControllerServer(server, controllerServer)
	// Channel to listen for errors coming from the listener.
	serverErrors := make(chan error, 1)
	go func() {
		logger.Infof("GRPC server has been initialized on %s", listener.Addr())
		serverErrors <- server.Serve(listener)
	}()

	// =========================================================================
	// Shutdown
	select {
	case err := <-serverErrors:
		closeErr := listener.Close()
		if closeErr != nil {
			logger.Error("fail to close grpc listener: ", closeErr)
		}
		return errors.Wrap(err, "grpc server listen error")
	case sig := <-shutdown:
		logger.Infof("Starting graceful shutdown, received signal: %v", sig)
		server.GracefulStop()
		ctx, cancel := context.WithTimeout(rootCtx, 5000*time.Millisecond)
		defer cancel()
		err := controllerServer.GracefulShutdown(ctx)
		server.Stop()
		if err != nil {
			return errors.Wrap(err, "graceful shutdown fail")
		}
		return nil
	}
}
