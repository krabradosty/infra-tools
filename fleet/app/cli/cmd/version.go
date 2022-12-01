package cmd

import (
	"fmt"
	"github.com/spf13/cobra"
)

func initVersion() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version number of fleet CLI",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("fleet CLI v2.2.0")
		},
	}
}
