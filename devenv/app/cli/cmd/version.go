package cmd

import (
	"fmt"
	"github.com/spf13/cobra"
	"os"
)

func initVersion() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version number of devenv CLI",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintln(os.Stdout, "devenv CLI v1.0.0")
		},
	}
}
