package cmd

import (
	"bytes"
	"context"
	"fmt"
	"github.com/olekukonko/tablewriter"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"infra-tools/proto/fleet/rpc/controller"
	"strings"
	"text/template"
)

func initGet() *cobra.Command {
	var getCmd = &cobra.Command{
		Use:   "get [flags] id",
		Short: "Get fleet instance",
		Run: func(cmd *cobra.Command, args []string) {
			run(getHandler, args[0])
		},
		Args: cobra.ExactArgs(1),
	}
	getCmd.Flags().StringP("query", "q", "", "query string for response value, in text/template format")
	if err := viper.BindPFlag("get_query", getCmd.LocalFlags().Lookup("query")); err != nil {
		panic(err)
	}
	return getCmd
}

func getHandler(ctx context.Context, c controller.ControllerClient, id string, done chan string, errDone chan error) {
	res, err := c.GetInstance(ctx, &controller.GetInstanceRequest{
		Identity: &controller.EngineerIdentity{
			Email:  viper.GetString("email"),
			Secret: viper.GetString("secret"),
		},
		Id: id,
	})
	if err != nil {
		errDone <- errors.Wrap(err, "get instance")
		close(errDone)
		return
	}
	if query := viper.GetString("get_query"); query != "" {
		t, err := template.New("response").Option("missingkey=error").Parse(query)
		if err != nil {
			errDone <- errors.Wrap(err, "create query template")
			close(errDone)
			return
		}
		var rendered bytes.Buffer
		err = t.Execute(&rendered, res.GetInstance())
		if err != nil {
			errDone <- errors.Wrap(err, "render query template")
		}
		done <- rendered.String()
		close(done)
	} else {
		tableString := &strings.Builder{}
		table := tablewriter.NewWriter(tableString)
		table.SetHeader([]string{"ID", "Name", "AWS ID", "IP", "State", "Owner"})
		table.SetCenterSeparator("")
		table.SetColumnSeparator("")
		table.SetRowSeparator("")
		table.SetAlignment(tablewriter.ALIGN_RIGHT)
		table.Append([]string{res.GetInstance().GetId(), res.GetInstance().GetName(), res.GetInstance().GetAwsID(),
			res.GetInstance().GetIp(), res.GetInstance().GetState(), res.GetInstance().GetOwner()})
		table.Render()
		done <- fmt.Sprintf("\r%s\n", tableString.String())
		close(done)
	}
}
