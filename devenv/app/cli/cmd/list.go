package cmd

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/controller"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func initList() *cobra.Command {
	var listCmd = &cobra.Command{
		Use:   "list [flags]",
		Short: "List development environments",
		Run: func(cmd *cobra.Command, args []string) {
			run(listHandler, "")
		},
		//Args: cobra.ExactArgs(0),
	}
	listCmd.Flags().Bool("all", false, "list all development environments")
	if err := viper.BindPFlag("list_all", listCmd.LocalFlags().Lookup("all")); err != nil {
		panic(err)
	}
	return listCmd
}

func listHandler(ctx context.Context, c controller.ControllerClient, id string, done chan string, errDone chan error) {
	res, err := c.ListInstances(ctx, &controller.ListRequest{Identity: &controller.EngineerIdentity{
		Email:  viper.GetString("email"),
		Secret: viper.GetString("secret"),
	}})
	if err != nil {
		errDone <- errors.Wrap(err, "list instances")
		close(errDone)
	} else {
		out := ""
		for _, v := range res.Instances {
			out += fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\n", v.Id, v.Name, v.AwsID, v.Ip, v.Owner, v.State)
		}
		done <- out
		close(done)
	}
}
