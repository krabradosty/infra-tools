package rpc_test

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/config"
	"github.com/Optherium/ecs-deployer/devenv/rpc"
	"github.com/Optherium/ecs-deployer/devenv/rpc/controller"
	"github.com/Optherium/ecs-deployer/devenv/tests"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	"github.com/Optherium/ecs-deployer/foundation/log"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
	"math/rand"
	"net"
	"os"
	"sync"
	"testing"
	"time"
)

var dbc = &docker.Container{
	Image:        "postgres:13-alpine",
	InternalPort: "5432",
	Args:         []string{"-e", "POSTGRES_PASSWORD=postgres"},
	Host:         "", // will be filled during startup, see TestMain
	ID:           "", //
}

var lis *bufconn.Listener

func TestMain(t *testing.M) {
	rand.Seed(time.Now().UnixNano())
	var err error
	err = docker.StartContainer(dbc)
	if err != nil {
		panic(err)
	}
	fmt.Println("Wait 2 seconds container to start")
	time.Sleep(2 * time.Second)
	db, err := tests.InitDB(dbc, "../state/schema/")
	if err != nil {
		panic(err)
	}
	err = tests.SeedRPCDB(dbc)
	if err != nil {
		panic(err)
	}
	_ = db.Close()
	code := t.Run()
	err = docker.StopContainer(dbc.ID)
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}

func TestServer(t *testing.T) {
	// prepare
	logger, err := log.Init(false)
	if err != nil {
		t.Fatal()
	}
	var wg sync.WaitGroup
	wg.Add(1)
	ctrlClient := prepareServerTest(t, &wg, logger, tests.NewAwsEC2Mock(false, false))
	// test cases
	id := &controller.EngineerIdentity{Email: "rpc@test.com", Secret: "test"}
	lOut, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-1", Identity: id})
	fmt.Println(err)
	require.Nil(t, err, "LaunchInstance should not fail")
	listOut, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: id})
	require.Nil(t, err, "ListInstance should not fail")
	require.Equal(t, 1, len(listOut.Instances))
	_, err = ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: lOut.Id, Identity: id})
	require.Nil(t, err, "TerminateInstance should not fail")
	// terminate rpc server and wait
	lis.Close()
	wg.Wait()
}

func bufDialer(ctx context.Context, address string) (net.Conn, error) {
	return lis.Dial()
}

func prepareServerTest(t *testing.T, wg *sync.WaitGroup, logger *zap.SugaredLogger, ec2Mock rpc.EC2Runner) controller.ControllerClient {
	// server setup
	shutdown := make(chan os.Signal, 1)
	db := tests.NewDBConn(t, dbc)
	lis = bufconn.Listen(1024)
	s := grpc.NewServer()
	controllerServer := rpc.NewController(db, logger.With("module", "controller"), shutdown, ec2Mock, config.EC2Config{
		Region:  "string",
		Type:    "string",
		AMI:     "string",
		Subnets: []string{"string"},
		SG:      []string{"string"},
		IAM:     "string",
		KeyName: "string",
		Tags:    map[string]string{"tag": "tag"},
	}, config.EngineerConfig{
		InstanceLimit: 5,
	})
	controller.RegisterControllerServer(s, controllerServer)
	go func() {
		err := s.Serve(lis)
		if err != nil {
			t.Log("GRPC server terminated: ", err)
		}
		wg.Done()
	}()
	// client set up
	conn, err := grpc.DialContext(context.TODO(), "", grpc.WithContextDialer(bufDialer), grpc.WithInsecure())
	if err != nil {
		t.Fatal(err)
	}
	ctrlClient := controller.NewControllerClient(conn)

	return ctrlClient
}
