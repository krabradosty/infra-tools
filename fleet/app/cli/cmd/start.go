package cmd

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"infra-tools/proto/fleet/rpc/controller"
)

func initStart() *cobra.Command {
	var startCmd = &cobra.Command{
		Use:   "start [flags] id",
		Short: "Start development environment",
		Run: func(cmd *cobra.Command, args []string) {
			run(startHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}

	return startCmd
}

func startHandler(ctx context.Context, c controller.ControllerClient, id string, done chan string, errDone chan error) {
	_, err := c.ChangeInstanceState(ctx, &controller.ChangeInstanceStateRequest{Id: id, Identity: &controller.EngineerIdentity{
		Email:  viper.GetString("email"),
		Secret: viper.GetString("secret"),
	},
		Action: "start",
	})
	if err != nil {
		errDone <- errors.Wrap(err, "start instance")
		close(errDone)
	} else {
		done <- fmt.Sprintf("id: %s", id)
		close(done)
	}
}
