package cmd

import (
	"bytes"
	"context"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"infra-tools/fleet/config"
	"infra-tools/fleet/state"
	"infra-tools/proto/fleet/rpc/controller"
	"text/template"
	"time"
)

func initWait() *cobra.Command {
	var waitCmd = &cobra.Command{
		Use:   "wait [flags] id",
		Short: "Wait for fleet instance availability",
		Run: func(cmd *cobra.Command, args []string) {
			run(waitHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}

	waitCmd.Flags().StringP("query", "q", "\rid: {{.Id}}\t ip: {{.Ip}}\n", "query string for response value, in text/template format")
	if err := viper.BindPFlag("launch_query", waitCmd.LocalFlags().Lookup("query")); err != nil {
		panic(err)
	}

	return waitCmd
}

func waitHandler(ctx context.Context, c controller.ControllerClient, conf *config.FleetCliConfig, done chan string, errDone chan error, id string) { // create it here to not have to do extra work later in case it fails
	t, err := template.New("response").Option("missingkey=error").Parse(conf.LaunchQuery)
	if err != nil {
		errDone <- errors.Wrap(err, "create template from query string")
		close(errDone)
		return
	}

	ticker := time.NewTicker(time.Second * 10)
	defer ticker.Stop()

	var instanceDetails *controller.GetInstanceReply

	for {
		instanceDetails, err = c.GetInstance(ctx, &controller.GetInstanceRequest{
			Identity: &conf.Identity,
			Id:       id,
		})
		if err != nil {
			errDone <- errors.Wrap(err, "wait for instance launch")
			close(errDone)
			return
		}

		instanceState := state.InstanceState(instanceDetails.GetInstance().GetState())
		if instanceState == state.InstanceStateRunning {
			break
		} else if instanceState == state.InstanceStateFailed {
			errDone <- errors.New("got failed instance state while waiting for it to run")
			close(errDone)
			return
		}

		<-ticker.C
	}

	var rendered bytes.Buffer
	err = t.Execute(&rendered, struct {
		Name string
		Id   string //nolint:revive,stylecheck // will break too many things if changed
		Ip   string //nolint:revive,stylecheck
	}{
		instanceDetails.GetInstance().GetName(),
		instanceDetails.GetInstance().GetId(),
		instanceDetails.GetInstance().GetIp(),
	})
	if err != nil {
		errDone <- errors.Wrap(err, "execute template")
		close(errDone)
		return
	}
	done <- rendered.String()
	close(done)
}
