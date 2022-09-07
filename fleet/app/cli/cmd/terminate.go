package cmd

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"infra-tools/proto/fleet/rpc/controller"
)

func initTerminate() *cobra.Command {
	var terminateCmd = &cobra.Command{
		Use:   "terminate [flags] id",
		Short: "Terminate development environment",
		Run: func(cmd *cobra.Command, args []string) {
			run(terminateHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}

	return terminateCmd
}

func terminateHandler(ctx context.Context, c controller.ControllerClient, id string, done chan string, errDone chan error) {
	_, err := c.ChangeInstanceState(ctx, &controller.ChangeInstanceStateRequest{Id: id, Identity: &controller.EngineerIdentity{
		Email:  viper.GetString("email"),
		Secret: viper.GetString("secret"),
	},
		Action: "terminate",
	})
	if err != nil {
		errDone <- errors.Wrap(err, "terminate instance")
		close(errDone)
	} else {
		done <- fmt.Sprintf("id: %s", id)
		close(done)
	}
}
