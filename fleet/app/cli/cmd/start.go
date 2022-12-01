package cmd

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"infra-tools/fleet/config"
	"infra-tools/proto/fleet/rpc/controller"
)

func initStart() *cobra.Command {
	var startCmd = &cobra.Command{
		Use:   "start [flags] id",
		Short: "Start fleet instance",
		Run: func(cmd *cobra.Command, args []string) {
			run(startHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}

	return startCmd
}

func startHandler(ctx context.Context, c controller.ControllerClient, conf *config.FleetCliConfig, done chan string, errDone chan error, id string) {
	_, err := c.ChangeInstanceState(ctx, &controller.ChangeInstanceStateRequest{
		Id:       id,
		Identity: &conf.Identity,
		Action:   "start",
	})
	if err != nil {
		errDone <- errors.Wrap(err, "start instance")
		close(errDone)
	} else {
		done <- fmt.Sprintf("\rid: %s\n", id)
		close(done)
	}
}
