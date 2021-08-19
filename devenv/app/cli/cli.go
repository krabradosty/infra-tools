package main

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/app/cli/cmd"
	"google.golang.org/grpc"
	"os"
	"time"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func SetupConnection(address string) (*grpc.ClientConn, error) { //nolint
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(ctx, address, grpc.WithInsecure() /*, grpc.WithBlock()*/)
	if err != nil {
		fmt.Printf("did not connect: %v", err)
		return nil, err
	}
	fmt.Println("Dial done: ", conn.GetState())
	return conn, nil
}
