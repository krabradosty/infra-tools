package cmd

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/controller"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"os"
	"time"
)

const (
	address = "localhost:50051"
)



func initLaunch() *cobra.Command {
	var launchCmd = &cobra.Command{
		Use:   "launch [flags] name",
		Short: "launch new development environment",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintln(os.Stdout, "Prepare to launch ...")
			err := launch(args[0])
			if err != nil {
				fmt.Printf("\nFail\n")
				os.Exit(1)
			}
			fmt.Println("\nDone\n")
		},
		Args: cobra.ExactArgs(1),
	}
	launchCmd.LocalFlags().StringP("type", "t", "t3.large", "type of EC2 instance")
	if err := viper.BindPFlag("type", launchCmd.LocalFlags().Lookup("type")); err != nil {
		panic(err)
	}
	return launchCmd
}

func launch(name string) error {
	// Set up a connection to the server.
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(ctx, address, grpc.WithInsecure() /*, grpc.WithBlock()*/)
	if err != nil {
		fmt.Printf("did not connect: %v", err)
		return err
	}
	fmt.Println("Dial done: ", conn.GetState())
	defer conn.Close()

	done := make(chan error)
	go func() {
		c := controller.NewControllerClient(conn)
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var header metadata.MD
		r, err := c.LaunchInstance(ctx, &controller.LaunchRequest{Name: name}, grpc.Header(&header))
		if err != nil {
			st := status.Convert(err)
			fmt.Printf("could not launch. Status code: %s %v \n", st.Code(), err)
			done <- err
		} else {
			fmt.Fprintf(os.Stdout, "launch success: %v \n", r)
		}
		close(done)
	}()
	go func() {
		spinner := [8]string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}
		j := 0
		for i := 0; i < 100; i++ {
			if j > 7 {
				j = 0
			}
			time.Sleep(250 * time.Millisecond)
			//fmt.Println(spinner[j])
			fmt.Printf("\r%s", spinner[j])
			j++
		}

	}()
	finalErr := <-done
	time.Sleep(3 * time.Second)
	return finalErr
}
