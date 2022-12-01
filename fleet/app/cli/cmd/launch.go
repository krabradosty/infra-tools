package cmd

import (
	"bytes"
	"context"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"google.golang.org/grpc/status"
	"infra-tools/fleet/config"
	"infra-tools/fleet/state"
	"infra-tools/proto/fleet/rpc/controller"
	"infra-tools/proto/fleet/rpc/errdetails"
	"text/template"
	"time"
)

func initLaunch() *cobra.Command {
	var launchCmd = &cobra.Command{
		Use:   "launch [flags] name",
		Short: "Launch new fleet instance",
		Run: func(cmd *cobra.Command, args []string) {
			run(launchHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}
	launchCmd.Flags().StringP("type", "t", "", "type of EC2 instance, has to be t2 or t3 up to 2xlarge")
	if err := viper.BindPFlag("type", launchCmd.LocalFlags().Lookup("type")); err != nil {
		panic(err)
	}
	launchCmd.Flags().BoolP("wait", "w", false, "wait for instance to get to running state")
	if err := viper.BindPFlag("wait", launchCmd.LocalFlags().Lookup("wait")); err != nil {
		panic(err)
	}
	launchCmd.Flags().StringP("query", "q", "\rid: {{.Id}}\t ip: {{.Ip}}\n", "query string for response value, in text/template format")
	if err := viper.BindPFlag("launch_query", launchCmd.LocalFlags().Lookup("query")); err != nil {
		panic(err)
	}
	return launchCmd
}

func launchHandler(ctx context.Context, c controller.ControllerClient, conf *config.FleetCliConfig, done chan string, errDone chan error, name string) {
	// create it here to not have to do extra work later in case it fails
	t, err := template.New("response").Option("missingkey=error").Parse(conf.LaunchQuery)
	if err != nil {
		errDone <- errors.Wrap(err, "create template from query string")
		close(errDone)
		return
	}
	r, err := c.LaunchInstance(ctx, &controller.LaunchRequest{
		Name:          name,
		Identity:      &conf.Identity,
		Microservices: &conf.Microservices,
		Type:          conf.InstanceType,
		WebApp:        conf.WebAppVersion,
	})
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
		return
	}
	var instanceState state.InstanceState
	ticker := time.NewTicker(time.Second * 10)
	defer ticker.Stop()
	// if wait flag is specified, check instance state every 10 seconds
	for conf.Wait {
		<-ticker.C
		instanceDetails, err := c.GetInstance(ctx, &controller.GetInstanceRequest{
			Identity: &conf.Identity,
			Id:       r.GetId(),
		})
		if err != nil {
			errDone <- errors.Wrap(err, "wait for instance launch")
			close(errDone)
			return
		}
		instanceState = state.InstanceState(instanceDetails.GetInstance().GetState())
		if instanceState == state.InstanceStateRunning {
			break
		} else if instanceState == state.InstanceStateFailed {
			errDone <- errors.New("got failed instance state while waiting for it to run")
			close(errDone)
			return
		}
	}
	var rendered bytes.Buffer
	err = t.Execute(&rendered, r)
	if err != nil {
		errDone <- errors.Wrap(err, "execute template")
		close(errDone)
		return
	}
	done <- rendered.String()
	close(done)
}
