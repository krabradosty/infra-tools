package cmd

import (
	"context"
	"crypto/tls"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/rpc/controller"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"os"
	"time"
)

type CommandHandler func(context.Context, controller.ControllerClient, string, chan string, chan error)

var (
	// Used for flags.
	cfgFile string

	rootCmd = &cobra.Command{
		Use:   "devenv-cli",
		Short: "A CLI for DynEnv Controller",
		Long:  `devenv is a tool to control dynamic development environments`,
	}
)

// Execute executes the root command.
func Execute() error {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.devenv-cli.yaml)")
	rootCmd.CompletionOptions.DisableDefaultCmd = true

	rootCmd.AddCommand(initLaunch())
	rootCmd.AddCommand(initList())
	rootCmd.AddCommand(initTerminate())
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
		viper.SetConfigName(".devenv-cli")
	}
	// TODO ?
	viper.AutomaticEnv()
	cobra.CheckErr(viper.ReadInConfig())
}

func run(h CommandHandler, arg string) {
	out, err := execute(h, arg)
	if err != nil {
		fmt.Printf("\rfail: %s\n", err.Error())
		os.Exit(1)
	}
	fmt.Printf("\r%s\n", out)
}

func execute(h CommandHandler, arg string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	var creds grpc.DialOption
	if viper.GetBool("ssl") {
		creds = grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
		}))
	} else {
		creds = grpc.WithInsecure()
	}
	conn, err := grpc.DialContext(ctx, viper.GetString("devenv_address"), creds /*, grpc.WithBlock()*/)
	if err != nil {
		return "nil", errors.Wrap(err, "can not connect to server")
	}
	defer conn.Close()

	ctrlClient := controller.NewControllerClient(conn)
	ctx, cancel = context.WithTimeout(context.Background(), time.Duration(viper.GetInt("req_timeout"))*time.Second)
	defer cancel()

	errDone := make(chan error)
	done := make(chan string)
	go h(ctx, ctrlClient, arg, done, errDone)

	spinnerStop := make(chan struct{})
	go func() {
		spinner := [8]string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}
		j := 0
		ticker := time.NewTicker(250 * time.Millisecond)
	outer:
		for i := 0; i < 100; i++ {
			if j > 7 {
				j = 0
			}
			select {
			case <-spinnerStop:
				break outer
			case <-ticker.C:
				fmt.Printf("\r%s", spinner[j])
				j++
			}
		}
		ticker.Stop()
	}()

	select {
	case out := <-done:
		close(spinnerStop)
		return out, nil
	case e := <-errDone:
		close(spinnerStop)
		return "", e
	}
}
