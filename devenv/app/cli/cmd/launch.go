package cmd

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/rpc/controller"
	"github.com/Optherium/ecs-deployer/devenv/rpc/errdetails"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"google.golang.org/grpc/status"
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
		Email:     viper.GetString("email"),
		Secret:    viper.GetString("secret"),
		Publickey: viper.GetString("publickey"),
	}})
	if err != nil {
		st := status.Convert(err)
		info := "launch instance"
		for _, detail := range st.Details() {
			switch t := detail.(type) {
			case *errdetails.QuotaFailure:
				for _, violation := range t.GetViolations() {
					info += ": " + violation.GetDescription()
				}
			}
		}
		errDone <- errors.Wrap(err, info)
		close(errDone)
	} else {
		done <- fmt.Sprintf("id: %s\t ip: %s", r.Id, r.Ip)
		close(done)
	}
}
