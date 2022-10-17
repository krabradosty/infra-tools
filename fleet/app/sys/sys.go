package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"infra-tools/proto/fleet/rpc/controller"
	"os"
	"time"
)

type InstanceReadyCommand struct {
	id       string
	token    string
	fleet    string
	ssl      bool
	exitcode int64
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("not enough arguments")
		os.Exit(1)
	}

	switch os.Args[1] {
	case "instance-ready":
		cmd, err := parseInstanceReady()
		if err != nil {
			fmt.Println("errors occurred during parsing parameters: ", err)
			os.Exit(1)
		}
		conn, err := connect(cmd.fleet, cmd.ssl)
		defer func(conn *grpc.ClientConn) {
			err := conn.Close()
			if err != nil {
				fmt.Print("errors occurred while closing connection to fleet: ", err)
			}
		}(conn)
		if err != nil {
			fmt.Println("errors occurred during connecting to server: ", err)
			os.Exit(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		_, err = controller.NewControllerClient(conn).NotifyReadiness(ctx, &controller.ReadinessRequest{
			InstanceId:  cmd.id,
			NotifyToken: cmd.token,
			ExitCode:    cmd.exitcode,
		})
		if err != nil {
			fmt.Println("notification about readiness has failed: ", err)
			os.Exit(1)
		}
		fmt.Println("notified")
	default:
		fmt.Println("unsupported command")
		os.Exit(1)
	}
}

func parseInstanceReady() (*InstanceReadyCommand, error) {
	flagSet := flag.NewFlagSet("instance-ready", flag.ExitOnError)
	id := flagSet.String("id", "", "")
	token := flagSet.String("token", "", "")
	fleet := flagSet.String("fleet", "", "")
	ssl := flagSet.Bool("ssl", false, "")
	exitcode := flagSet.Int64("exitcode", 0, "")

	err := flagSet.Parse(os.Args[2:])
	if err != nil {
		return nil, err
	}

	if len(*id) == 0 {
		return nil, errors.New("id is not defined")
	}
	if len(*token) == 0 {
		return nil, errors.New("token is not defined")
	}
	if len(*fleet) == 0 {
		return nil, errors.New("fleet is not defined")
	}
	return &InstanceReadyCommand{*id, *token, *fleet, *ssl, *exitcode}, nil
}

func connect(address string, ssl bool) (*grpc.ClientConn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var creds credentials.TransportCredentials
	if ssl {
		creds = credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
		})
	} else {
		creds = insecure.NewCredentials()
	}
	conn, err := grpc.DialContext(ctx, address, grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, fmt.Errorf("cannot connect to server: %w", err)
	}

	return conn, nil
}
