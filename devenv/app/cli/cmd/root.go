package cmd

import (
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"os"
)

var (
	// Used for flags.
	cfgFile string

	rootCmd = &cobra.Command{
		Use:   "devenv-cli",
		Short: "A CLI for DynEnv Controller",
		Long:  `devenv is a tool to control dynamic development environments`,
	}
)

// Execute executes the root command.
func Execute() error {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.devenv-conf.yaml)")
	rootCmd.CompletionOptions.DisableDefaultCmd = true

	rootCmd.AddCommand(initLaunch())
	rootCmd.AddCommand(initList())
	rootCmd.AddCommand(initTerminate())
	rootCmd.AddCommand(initVersion())
	return rootCmd.Execute()
}

func init() {

}

func initConfig() {
	if cfgFile != "" {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
	} else {
		home, err := os.UserHomeDir()
		cobra.CheckErr(err)
		viper.AddConfigPath(home)
		viper.SetConfigType("yaml")
		viper.SetConfigName(".devenv-conf")
	}
	// TODO ?
	viper.AutomaticEnv()
	cobra.CheckErr(viper.ReadInConfig())
}
