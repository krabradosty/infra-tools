package cmd

import (
	"fmt"
	"github.com/spf13/cobra"
	"os"
)

func initTerminate() *cobra.Command {
	var terminateCmd = &cobra.Command{
		Use:   "terminate [flags] id",
		Short: "Terminate development environment",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintln(os.Stdout, "Prepare to terminate ...")
			err := terminate(args[0])
			if err != nil {
				fmt.Printf("\nFail")
				os.Exit(1)
			}
			fmt.Println("\nDone")
		},
		Args: cobra.ExactArgs(1),
	}

	return terminateCmd
}

func terminate(id string) error {
	return nil
}
