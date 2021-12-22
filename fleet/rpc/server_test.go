package rpc_test

import (
	"context"
	"github.com/Optherium/ecs-deployer/fleet/config"
	"github.com/Optherium/ecs-deployer/fleet/rpc"
	"github.com/Optherium/ecs-deployer/fleet/rpc/controller"
	"github.com/Optherium/ecs-deployer/fleet/tests"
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

var postgres = docker.ContainerDef{
	Image:        "postgres:13-alpine",
	InternalPort: "5432",
	Args:         []string{"-e", "POSTGRES_PASSWORD=postgres"},
}

var testState = struct {
	pgc        docker.Container
	engineerID *controller.EngineerIdentity
	msConfig   *controller.MicroservicesConfig
	lis        *bufconn.Listener
	logger     *zap.SugaredLogger
}{
	engineerID: &controller.EngineerIdentity{Email: "rpc@test.com", Secret: "test"},
	msConfig:   &controller.MicroservicesConfig{Mode: "kyc_banking"},
}

func TestMain(t *testing.M) {
	//set up
	rand.Seed(time.Now().UnixNano())
	var err error
	l, err := log.Init(false)
	if err != nil {
		panic(err)
	}
	testState.logger = l
	c, dbTeardown, err := tests.InitDB(postgres, "../state/schema/")
	if err != nil {
		panic(err)
	}
	testState.pgc = c
	err = tests.SeedRPCDB(testState.pgc.Host)
	if err != nil {
		panic(err)
	}
	// run tests
	code := t.Run()
	// clean up
	dbTeardown()
	os.Exit(code)
}

func TestServer(t *testing.T) {
	t.Run("Can launch and terminate", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, tests.NewAwsEC2Mock(false, false))
		// test cases
		l1Out, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-1", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")
		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list1Out.Instances))
		l2Out, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-11", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")
		list2Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 2, len(list2Out.Instances))
		for _, v := range list2Out.Instances {
			require.Equal(t, "running", v.State)
		}
		_, err = ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: l1Out.Id, Identity: testState.engineerID})
		require.Nil(t, err, "TerminateInstance should not fail")
		_, err = ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: l2Out.Id, Identity: testState.engineerID})
		require.Nil(t, err, "TerminateInstance should not fail")
		list3Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 2, len(list3Out.Instances))
		for _, v := range list3Out.Instances {
			require.Equal(t, "terminated", v.State)
		}
		// terminate rpc server and wait
		testState.lis.Close()
		wg.Wait()
		err = tests.CleanInstances(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to clean instances: ", err)
		}
	})

	t.Run("Can launch and fail to terminate", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, tests.NewAwsEC2Mock(false, true))
		// test cases
		lOut, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-2", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")
		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list1Out.Instances))
		require.Equal(t, "running", list1Out.Instances[0].State)
		_, err = ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: lOut.Id, Identity: testState.engineerID})
		require.NotNil(t, err, "TerminateInstance should fail")
		list2Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list2Out.Instances))
		require.Equal(t, "failed", list2Out.Instances[0].State)
		// terminate rpc server and wait
		testState.lis.Close()
		wg.Wait()
		err = tests.CleanInstances(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to clean instances: ", err)
		}
	})

	t.Run("Can't launch", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, tests.NewAwsEC2Mock(true, false))
		// test cases
		_, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-3", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.NotNil(t, err, "LaunchInstance should fail")
		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list1Out.Instances))
		require.Equal(t, "failed", list1Out.Instances[0].State)
		_, err = ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: "100001", Identity: testState.engineerID})
		require.NotNil(t, err, "TerminateInstance should fail")
		// terminate rpc server and wait
		testState.lis.Close()
		wg.Wait()
		err = tests.CleanInstances(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to clean instances: ", err)
		}
	})

	t.Run("Fails due to client mistake", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, tests.NewAwsEC2Mock(false, false))
		// test cases
		_, err := ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: "fake", Identity: testState.engineerID})
		require.NotNil(t, err, "TerminateInstance should fail")
		_, err = ctrlClient.TerminateInstance(context.TODO(), &controller.TerminateRequest{Id: "99999999", Identity: testState.engineerID})
		require.NotNil(t, err, "TerminateInstance should fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-4", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-4", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.NotNil(t, err, "LaunchInstance should fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-5",
			Identity: &controller.EngineerIdentity{Email: "fake", Secret: "fake"}, Microservices: testState.msConfig})
		require.NotNil(t, err, "LaunchInstance should fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-6", Identity: testState.engineerID})
		require.NotNil(t, err, "LaunchInstance should fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-7", Identity: testState.engineerID,
			Microservices: &controller.MicroservicesConfig{Mode: "abc"}})
		require.NotNil(t, err, "LaunchInstance should fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-8", Identity: testState.engineerID,
			Microservices: &controller.MicroservicesConfig{Mode: "kyc", Preset: "cccd"}})
		require.NotNil(t, err, "LaunchInstance should fail")
		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-9", Identity: testState.engineerID,
			Microservices: &controller.MicroservicesConfig{Mode: "kyc",
				Preset: "qa", ChaincodeVersions: map[string]*controller.ChaincodeVersion{"kyc": {Tag: "HEAD", Type: "branch"}}}})
		require.Nil(t, err, "LaunchInstance should not fail")
		_, err = ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{
			Identity: &controller.EngineerIdentity{Email: "fake", Secret: "fake"}})
		require.NotNil(t, err, "ListInstance should fail")
		// terminate rpc server and wait
		testState.lis.Close()
		wg.Wait()
		err = tests.CleanInstances(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to clean instances: ", err)
		}
	})
}

func bufDialer(ctx context.Context, address string) (net.Conn, error) {
	return testState.lis.Dial()
}

func prepareServerTest(t *testing.T, wg *sync.WaitGroup, logger *zap.SugaredLogger, ec2Mock rpc.EC2Runner) controller.ControllerClient {
	// server setup
	shutdown := make(chan os.Signal, 1)
	db := tests.NewDBConn(t, testState.pgc.Host)
	testState.lis = bufconn.Listen(1024)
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
	}, "stub", []config.Microservice{}, []config.Chaincode{})
	controller.RegisterControllerServer(s, controllerServer)
	go func() {
		err := s.Serve(testState.lis)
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
