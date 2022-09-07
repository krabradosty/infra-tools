package cmd

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"google.golang.org/grpc/status"
	"infra-tools/proto/fleet/rpc/controller"
	"infra-tools/proto/fleet/rpc/errdetails"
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
	launchCmd.Flags().StringP("type", "t", "t3.medium", "type of EC2 instance, has to be t2 or t3 up to 2xlarge")
	if err := viper.BindPFlag("type", launchCmd.LocalFlags().Lookup("type")); err != nil {
		panic(err)
	}
	return launchCmd
}

func launchHandler(ctx context.Context, c controller.ControllerClient, name string, done chan string, errDone chan error) {
	microservicesConfig := viper.GetStringMap("microservices")
	var ccVersions = make(map[string]*controller.ChaincodeVersion)
	if clientCcVersions, ok := microservicesConfig["chaincodeversions"]; ok {
		for k, v := range clientCcVersions.(map[string]interface{}) {
			vm := v.(map[string]interface{})
			ccVersions[k] = &controller.ChaincodeVersion{
				Tag:  vm["tag"].(string),
				Type: vm["type"].(string),
			}
		}
	}
	var msTags = make(map[string]string)
	if clientMsTags, ok := microservicesConfig["microservicetags"]; ok {
		for k, v := range clientMsTags.(map[string]interface{}) {
			msTags[k] = v.(string)
		}
	}
	var preset string
	if clientPreset, ok := microservicesConfig["preset"]; ok {
		preset = clientPreset.(string)
	}
	if _, ok := microservicesConfig["mode"]; !ok {
		errDone <- errors.New("microservices config has to have \"mode\" in it (either kyc or kyc_banking)")
		close(errDone)
		return
	}
	r, err := c.LaunchInstance(ctx, &controller.LaunchRequest{Name: name,
		Identity: &controller.EngineerIdentity{
			Email:     viper.GetString("email"),
			Secret:    viper.GetString("secret"),
			Publickey: viper.GetString("publickey"),
		},
		Microservices: &controller.MicroservicesConfig{
			Mode:              microservicesConfig["mode"].(string),
			Preset:            preset,
			MicroserviceTags:  msTags,
			ChaincodeVersions: ccVersions,
		},
		Type:   viper.GetString("type"),
		WebApp: viper.GetString("web_app_version"),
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
	} else {
		done <- fmt.Sprintf("id: %s\t ip: %s", r.Id, r.Ip)
		close(done)
	}
}
