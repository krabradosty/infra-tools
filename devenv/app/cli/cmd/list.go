package cmd

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"os"
)

func initList() *cobra.Command {
	var listCmd = &cobra.Command{
		Use:   "list [flags]",
		Short: "List development environments",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintln(os.Stdout, "Prepare to list ...")
			err := list()
			if err != nil {
				fmt.Printf("\nFail")
				os.Exit(1)
			}
			fmt.Println("\nDone")
		},
		//Args: cobra.ExactArgs(0),
	}
	listCmd.Flags().Bool("all", false, "list all development environments")
	if err := viper.BindPFlag("list_all", listCmd.LocalFlags().Lookup("all")); err != nil {
		panic(err)
	}
	return listCmd
}

func list() error {
	return nil
}
