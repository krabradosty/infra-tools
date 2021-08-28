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
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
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
	ctrlClient := prepareServerTest(t, &wg, logger)

	// test cases
	_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{})
	assert.NotNil(t, err, "LaunchInstance should fail")

	// terminate rpc server and wait
	lis.Close()
	wg.Wait()
}

func bufDialer(ctx context.Context, address string) (net.Conn, error) {
	return lis.Dial()
}

func prepareServerTest(t *testing.T, wg *sync.WaitGroup, logger *zap.SugaredLogger) controller.ControllerClient {
	// server setup
	shutdown := make(chan os.Signal, 1)
	db := tests.NewDBConn(t, dbc)
	lis = bufconn.Listen(1024)
	s := grpc.NewServer()
	controllerServer := rpc.NewController(db, logger.With("module", "controller"), shutdown, nil, config.EC2Config{}, config.EngineerConfig{})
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
