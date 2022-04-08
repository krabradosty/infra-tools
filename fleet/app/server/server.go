package main

import (
	"context"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/pkg/errors"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"infra-tools/fleet/config"
	"infra-tools/fleet/rpc"
	"infra-tools/fleet/rpc/controller"
	"infra-tools/foundation/database"
	"infra-tools/foundation/log"
	"infra-tools/foundation/telemetry"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func main() {
	level := os.Getenv("LOG_LEVEL")
	structured := false
	if os.Getenv("LOG_STRUCTURED") == "true" {
		structured = true
	}
	logger, err := log.Init(structured, level)
	if err != nil {
		panic(err)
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

	// =========================================================================
	// AWS SDK
	ctx, cancel = context.WithTimeout(rootCtx, 3*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(ctx)
	if err != nil {
		return errors.Wrap(err, "load aws config")
	}
	awsEC2 := awsEC2SDK.NewFromConfig(awsConf, func(options *awsEC2SDK.Options) {
		options.Region = gConf.EC2.Region
	})

	// ==============================================
	// Run GRPC Server
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(gConf.Port))
	if err != nil {
		return errors.Wrap(err, "fail to start tcp listener")
	}
	server := grpc.NewServer(grpc.UnaryInterceptor(otelgrpc.UnaryServerInterceptor()))
	controllerServer := rpc.NewController(db, logger.With("module", "controller"), shutdown, awsEC2, gConf.EC2,
		gConf.Engineer, gConf.Github.Token, gConf.Microservices, gConf.Chaincodes)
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
		listener.Close()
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
