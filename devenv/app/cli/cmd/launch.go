package cmd

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/controller"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"os"
	"time"
)

func initLaunch() *cobra.Command {
	var launchCmd = &cobra.Command{
		Use:   "launch [flags] name",
		Short: "Launch new development environment",
		Run: func(cmd *cobra.Command, args []string) {
			out, err := launch(args[0])
			if err != nil {
				fmt.Printf("\rfail: %s\n", err.Error())
				os.Exit(1)
			}
			fmt.Printf("\r%s\n", out)
		},
		Args: cobra.ExactArgs(1),
	}
	launchCmd.Flags().StringP("type", "t", "t3.large", "type of EC2 instance")
	if err := viper.BindPFlag("type", launchCmd.LocalFlags().Lookup("type")); err != nil {
		panic(err)
	}
	return launchCmd
}

func launch(name string) (string, error) {
	conn, err := setupConnection(viper.GetString("devenv_address"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	c := controller.NewControllerClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(viper.GetInt("req_timeout"))*time.Second)
	defer cancel()

	errDone := make(chan error)
	done := make(chan string)
	go func() {
		r, err := c.LaunchInstance(ctx, &controller.LaunchRequest{Name: name, Identity: &controller.EngineerIdentity{
			Email:  viper.GetString("email"),
			Secret: viper.GetString("secret"),
		}})
		if err != nil {
			errDone <- errors.Wrap(err, "launch instance")
			close(errDone)
		} else {
			done <- fmt.Sprintf("id: %s\t ip:%s", r.Id, r.Ip)
			close(done)
		}
	}()

	spinnerStop := make(chan struct{})
	go func() {
		spinner := [8]string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}
		j := 0
		ticker := time.NewTicker(250 * time.Millisecond)
	outer:
		for i := 0; i < 100; i++ {
			if j > 7 {
				j = 0
			}
			select {
			case <-spinnerStop:
				break outer
			case <-ticker.C:
				fmt.Printf("\r%s", spinner[j])
				j++
			}
		}
		ticker.Stop()

	}()

	select {
	case out := <-done:
		close(spinnerStop)
		return out, nil
	case e := <-errDone:
		close(spinnerStop)
		return "", e
	}
}
