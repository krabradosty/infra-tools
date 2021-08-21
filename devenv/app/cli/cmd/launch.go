package cmd

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/rpc/controller"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func initLaunch() *cobra.Command {
	var launchCmd = &cobra.Command{
		Use:   "launch [flags] name",
		Short: "Launch new development environment",
		Run: func(cmd *cobra.Command, args []string) {
			run(launchHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}
	launchCmd.Flags().StringP("type", "t", "t3.large", "type of EC2 instance")
	if err := viper.BindPFlag("type", launchCmd.LocalFlags().Lookup("type")); err != nil {
		panic(err)
	}
	return launchCmd
}

func launchHandler(ctx context.Context, c controller.ControllerClient, name string, done chan string, errDone chan error) {
	r, err := c.LaunchInstance(ctx, &controller.LaunchRequest{Name: name, Identity: &controller.EngineerIdentity{
		Email:  viper.GetString("email"),
		Secret: viper.GetString("secret"),
	}})
	if err != nil {
		errDone <- errors.Wrap(err, "launch instance")
		close(errDone)
	} else {
		done <- fmt.Sprintf("id: %s\t ip: %s", r.Id, r.Ip)
		close(done)
	}
}
