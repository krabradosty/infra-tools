package cmd

import (
	"context"
	"crypto/tls"
	"fmt"
	"github.com/mitchellh/mapstructure"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"infra-tools/fleet/config"
	"infra-tools/foundation/telemetry"
	"infra-tools/proto/fleet/rpc/controller"
	"math"
	"os"
	"time"
)

type CommandHandler func(context.Context, controller.ControllerClient, *config.FleetCliConfig, chan string, chan error, string)

var (
	// Used for flags.
	cfgFile string

	rootCmd = &cobra.Command{
		Use:   "fleet-cli",
		Short: "A CLI for Fleet Controller",
		Long:  `fleet is a tool to control dynamic development environments`,
	}
)

// Execute executes the root command.
func Execute() error {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.fleet-cli.yaml)")
	rootCmd.CompletionOptions.DisableDefaultCmd = true

	rootCmd.AddCommand(initLaunch())
	rootCmd.AddCommand(initList())
	rootCmd.AddCommand(initGet())
	rootCmd.AddCommand(initStart())
	rootCmd.AddCommand(initStop())
	rootCmd.AddCommand(initTerminate())
	rootCmd.AddCommand(initWait())
	rootCmd.AddCommand(initVersion())
	return rootCmd.Execute()
}

func init() {

}

func initConfig() {
	if cfgFile != "" {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
	} else {
		home, err := os.UserHomeDir()
		cobra.CheckErr(err)
		viper.AddConfigPath(home)
		viper.SetConfigType("yaml")
		viper.SetConfigName(".fleet-cli")
	}
	// TODO ?
	viper.AutomaticEnv()
	cobra.CheckErr(viper.ReadInConfig())
}

func run(h CommandHandler, arg string) {
	out, err := execute(h, arg)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "\rfail: %s\n", err.Error())
		os.Exit(1)
	}
	fmt.Print(out)
}

func execute(h CommandHandler, arg string) (string, error) {
	var cliConfig config.FleetCliConfig
	err := viper.Unmarshal(&cliConfig, func(decoderConfig *mapstructure.DecoderConfig) {
		decoderConfig.ErrorUnused = true
	})
	if err != nil {
		return "", errors.Wrap(err, "fail to load fleet cli config")
	}
	reqTimeout := time.Duration(cliConfig.RequestTimeout) * time.Second
	rootCtx, rootCancel := context.WithTimeout(context.Background(), reqTimeout)
	defer rootCancel()
	// ================================================================
	// Set up Telemetry
	traceProviderStop := func() {}
	if cliConfig.Tracing.Enabled {
		tp, err := telemetry.SetupTraceProvider(rootCtx, "fleet-cli", viper.GetString("version"), cliConfig.Tracing.URL, cliConfig.Tracing.TLS)
		if err != nil {
			return "", errors.Wrap(err, "setup trace provider")
		}
		traceProviderStop = func() {
			ctx, c := context.WithTimeout(rootCtx, 1*time.Second)
			defer c()
			if err := tp.Shutdown(ctx); err != nil {
				fmt.Println(err)
			}
		}
	}

	// =====================================================================
	// prepare grpc request
	ctx, cancel := context.WithTimeout(rootCtx, 1*time.Second)
	defer cancel()
	var creds credentials.TransportCredentials
	if viper.GetBool("ssl") {
		creds = credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
		})
	} else {
		creds = insecure.NewCredentials()
	}
	conn, err := grpc.DialContext(ctx, viper.GetString("fleet_address"),
		grpc.WithTransportCredentials(creds),
		grpc.WithUnaryInterceptor(otelgrpc.UnaryClientInterceptor()))
	if err != nil {
		return "", errors.Wrap(err, "cannot connect to server")
	}
	defer func(conn *grpc.ClientConn) {
		err := conn.Close()
		if err != nil {
			_, _ = fmt.Fprint(os.Stderr, "Fail to close grpc connection: ", err)
		}
	}(conn)

	// =========================================================================
	// invoke command handler
	ctrlClient := controller.NewControllerClient(conn)
	errDone := make(chan error)
	done := make(chan string)
	go h(rootCtx, ctrlClient, &cliConfig, done, errDone, arg)
	spinnerStop := make(chan struct{})
	go func() {
		spinner := [8]string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}
		j := 0
		ticker := time.NewTicker(250 * time.Millisecond)
	outer:
		for i := 0; i < int(math.Ceil(reqTimeout.Seconds()*4)); i++ {
			if j > 7 {
				j = 0
			}
			select {
			case <-spinnerStop:
				break outer
			case <-ticker.C:
				_, _ = fmt.Fprintf(os.Stderr, "\r%s", spinner[j])
				j++
			}
		}
		ticker.Stop()
	}()

	var output string
	var e error
	select {
	case output = <-done:
		break
	case e = <-errDone:
		break
	}
	traceProviderStop()
	close(spinnerStop)
	return output, e
}
