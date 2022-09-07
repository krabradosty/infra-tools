package cmd

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"infra-tools/proto/fleet/rpc/controller"
)

func initStop() *cobra.Command {
	var stopCmd = &cobra.Command{
		Use:   "stop [flags] id",
		Short: "Stop development environment",
		Run: func(cmd *cobra.Command, args []string) {
			run(stopHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}

	return stopCmd
}

func stopHandler(ctx context.Context, c controller.ControllerClient, id string, done chan string, errDone chan error) {
	_, err := c.ChangeInstanceState(ctx, &controller.ChangeInstanceStateRequest{Id: id, Identity: &controller.EngineerIdentity{
		Email:  viper.GetString("email"),
		Secret: viper.GetString("secret"),
	},
		Action: "stop",
	})
	if err != nil {
		errDone <- errors.Wrap(err, "stop instance")
		close(errDone)
	} else {
		done <- fmt.Sprintf("id: %s", id)
		close(done)
	}
}
