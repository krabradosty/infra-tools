package cmd

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"infra-tools/fleet/config"
	"infra-tools/proto/fleet/rpc/controller"
)

func initTerminate() *cobra.Command {
	var terminateCmd = &cobra.Command{
		Use:   "terminate [flags] id",
		Short: "Terminate fleet instance",
		Run: func(cmd *cobra.Command, args []string) {
			run(terminateHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}

	return terminateCmd
}

func terminateHandler(ctx context.Context, c controller.ControllerClient, conf *config.FleetCliConfig, done chan string, errDone chan error, id string) {
	_, err := c.ChangeInstanceState(ctx, &controller.ChangeInstanceStateRequest{
		Id:       id,
		Identity: &conf.Identity,
		Action:   "terminate",
	})
	if err != nil {
		errDone <- errors.Wrap(err, "terminate instance")
		close(errDone)
	} else {
		done <- fmt.Sprintf("\rid: %s\n", id)
		close(done)
	}
}
