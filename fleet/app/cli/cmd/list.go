package cmd

import (
	"context"
	"fmt"
	"github.com/olekukonko/tablewriter"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"infra-tools/proto/fleet/rpc/controller"
	"strings"
)

func initList() *cobra.Command {
	var listCmd = &cobra.Command{
		Use:   "list [flags]",
		Short: "List fleet instances",
		Run: func(cmd *cobra.Command, args []string) {
			run(listHandler, "")
		},
		//Args: cobra.ExactArgs(0),
	}
	listCmd.Flags().Bool("all", false, "list all development environments, not only running")
	if err := viper.BindPFlag("list_all", listCmd.LocalFlags().Lookup("all")); err != nil {
		panic(err)
	}
	return listCmd
}

func listHandler(ctx context.Context, c controller.ControllerClient, id string, done chan string, errDone chan error) {
	res, err := c.ListInstances(ctx, &controller.ListRequest{
		Identity: &controller.EngineerIdentity{
			Email:  viper.GetString("email"),
			Secret: viper.GetString("secret"),
		},
		All: viper.GetBool("list_all"),
	})
	if err != nil {
		errDone <- errors.Wrap(err, "list instances")
		close(errDone)
	} else {
		tableString := &strings.Builder{}
		table := tablewriter.NewWriter(tableString)
		table.SetHeader([]string{"ID", "Name", "AWS ID", "IP", "State", "Owner"})
		table.SetCenterSeparator("")
		table.SetColumnSeparator("")
		table.SetRowSeparator("")
		table.SetAlignment(tablewriter.ALIGN_RIGHT)
		for _, v := range res.Instances {
			table.Append([]string{v.Id, v.Name, v.AwsID, v.Ip, v.State, v.Owner})
		}
		table.Render()
		done <- fmt.Sprintf("\r%s\n", tableString.String())
		close(done)
	}
}
