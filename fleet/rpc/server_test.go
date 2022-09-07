package rpc_test

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"infra-tools/fleet/config"
	"infra-tools/fleet/rpc"
	"infra-tools/fleet/state"
	"infra-tools/fleet/tests"
	"infra-tools/foundation/docker"
	"infra-tools/foundation/log"
	"infra-tools/proto/fleet/rpc/controller"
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
	pgc              docker.Container
	engineerID       *controller.EngineerIdentity
	secondEngineerID *controller.EngineerIdentity
	msConfig         *controller.MicroservicesConfig
	lis              *bufconn.Listener
	logger           *zap.SugaredLogger
}{
	engineerID:       &controller.EngineerIdentity{Email: "rpc@test.com", Secret: "test"},
	secondEngineerID: &controller.EngineerIdentity{Email: "rpc2@test.com", Secret: "test2"},
	msConfig:         &controller.MicroservicesConfig{Mode: "kyc_banking"},
}

const NotifyToken = "secret"

func TestMain(t *testing.M) {
	//set up
	rand.Seed(time.Now().UnixNano())
	var err error
	l, err := log.Init()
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
	t.Run("Can launch, start, stop and terminate", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, &tests.EC2MockRunnerSettings{})
		// test cases
		l1Out, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-1", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")

		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list1Out.Instances))

		l2Out, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-1", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")

		list2Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 2, len(list2Out.Instances))
		for _, v := range list2Out.Instances {
			require.Equal(t, "provisioned", v.State)
		}

		_, err = ctrlClient.NotifyReadiness(context.TODO(), &controller.ReadinessRequest{InstanceId: l1Out.Id, NotifyToken: NotifyToken})
		require.Nil(t, err, "NotifyReadiness should not fail")
		_, err = ctrlClient.NotifyReadiness(context.TODO(), &controller.ReadinessRequest{InstanceId: l2Out.Id, NotifyToken: NotifyToken})
		require.Nil(t, err, "NotifyReadiness should not fail")

		list2Out, err = ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 2, len(list2Out.Instances))
		for _, v := range list2Out.Instances {
			require.Equal(t, "running", v.State)
		}

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: l1Out.Id, Identity: testState.engineerID, Action: "stop"})
		require.Nil(t, err, "ChangeInstanceState stop should not fail")
		_, err = ctrlClient.NotifyReadiness(context.TODO(), &controller.ReadinessRequest{InstanceId: l1Out.Id, NotifyToken: NotifyToken})
		require.NotNil(t, err, "NotifyReadiness should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: l2Out.Id, Identity: testState.engineerID, Action: "stop"})
		require.Nil(t, err, "ChangeInstanceState stop should not fail")

		list3Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 2, len(list3Out.Instances))
		for _, v := range list3Out.Instances {
			require.Equal(t, "stopped", v.State)
		}

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: l1Out.Id, Identity: testState.engineerID, Action: "start"})
		require.Nil(t, err, "ChangeInstanceState start should not fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: l2Out.Id, Identity: testState.engineerID, Action: "terminate"})
		require.Nil(t, err, "ChangeInstanceState terminate should not fail")

		list4Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list4Out.Instances))
		require.Equal(t, "running", list4Out.Instances[0].State)

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: l1Out.Id, Identity: testState.engineerID, Action: "terminate"})
		require.Nil(t, err, "ChangeInstanceState terminate should not fail")

		list5Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID, All: true})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 2, len(list5Out.Instances))
		for _, v := range list5Out.Instances {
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

	t.Run("Can launch but fail to change state", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, &tests.EC2MockRunnerSettings{ChangeInstanceStateError: true})
		// test cases
		lOut, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-2", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")

		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list1Out.Instances))
		require.Equal(t, "provisioned", list1Out.Instances[0].State)

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: lOut.Id, Identity: testState.engineerID, Action: "terminate"})
		require.NotNil(t, err, "ChangeInstanceState terminate should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: lOut.Id, Identity: testState.engineerID, Action: "stop"})
		require.NotNil(t, err, "ChangeInstanceState stop should fail")

		list2Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 0, len(list2Out.Instances))

		list3Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID, All: true})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list3Out.Instances))
		require.Equal(t, "failed", list3Out.Instances[0].State)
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
		ctrlClient := prepareServerTest(t, &wg, testState.logger, &tests.EC2MockRunnerSettings{RunInstancesError: true})
		// test cases
		_, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-3", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.NotNil(t, err, "LaunchInstance should fail")

		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 0, len(list1Out.Instances))

		list2Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID, All: true})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list2Out.Instances))
		require.Equal(t, "failed", list2Out.Instances[0].State)

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: "100001", Identity: testState.engineerID, Action: "terminate"})
		require.NotNil(t, err, "ChangeInstanceState terminate should fail")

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
		ctrlClient := prepareServerTest(t, &wg, testState.logger, &tests.EC2MockRunnerSettings{})
		// test cases
		_, err := ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: "fake", Identity: testState.engineerID, Action: "terminate"})
		require.NotNil(t, err, "ChangeInstanceState terminate should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: "99999999", Identity: testState.engineerID, Action: "stop"})
		require.NotNil(t, err, "ChangeInstanceState stop should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: "123456789", Identity: testState.engineerID, Action: "start"})
		require.NotNil(t, err, "ChangeInstanceState start should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: "1", Identity: testState.engineerID, Action: "something"})
		require.NotNil(t, err, "ChangeInstanceState something should fail")

		_, err = ctrlClient.NotifyReadiness(context.TODO(), &controller.ReadinessRequest{InstanceId: "fake", NotifyToken: NotifyToken})
		require.NotNil(t, err, "NotifyReadiness should fail")

		launch1Out, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name-4", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")

		_, err = ctrlClient.NotifyReadiness(context.TODO(), &controller.ReadinessRequest{InstanceId: launch1Out.Id, NotifyToken: "fake"})
		require.NotNil(t, err, "NotifyReadiness should fail")

		for i := 0; i < 4; i++ {
			_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name", Identity: testState.engineerID, Microservices: testState.msConfig})
			require.Nil(t, err, "LaunchInstance should not fail")
		}

		_, err = ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.NotNil(t, err, "LaunchInstance should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: launch1Out.Id, Identity: testState.secondEngineerID, Action: "terminate"})
		require.NotNil(t, err, "ChangeInstanceState terminate should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: launch1Out.Id, Identity: testState.secondEngineerID, Action: "stop"})
		require.NotNil(t, err, "ChangeInstanceState stop should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: launch1Out.Id, Identity: testState.secondEngineerID, Action: "start"})
		require.NotNil(t, err, "ChangeInstanceState start should fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: launch1Out.Id, Identity: testState.engineerID, Action: "terminate"})
		require.Nil(t, err, "ChangeInstanceState terminate should not fail")

		launch2Out, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "fake-name", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")

		_, err = ctrlClient.ChangeInstanceState(context.TODO(), &controller.ChangeInstanceStateRequest{Id: launch2Out.Id, Identity: testState.engineerID, Action: "terminate"})
		require.Nil(t, err, "ChangeInstanceState terminate should not fail")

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

	t.Run("Instance should fail after readiness timeout", func(t *testing.T) {
		var wg sync.WaitGroup
		wg.Add(1)
		ctrlClient := prepareServerTest(t, &wg, testState.logger, &tests.EC2MockRunnerSettings{}, WithReadinessTimeout(100))
		// test cases
		_, err := ctrlClient.LaunchInstance(context.TODO(), &controller.LaunchRequest{Name: "name-1", Identity: testState.engineerID, Microservices: testState.msConfig})
		require.Nil(t, err, "LaunchInstance should not fail")
		list1Out, err := ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 1, len(list1Out.Instances))
		time.Sleep(100 * time.Millisecond)
		list1Out, err = ctrlClient.ListInstances(context.TODO(), &controller.ListRequest{Identity: testState.engineerID})
		require.Nil(t, err, "ListInstance should not fail")
		require.Equal(t, 0, len(list1Out.Instances), "Instance should be in failed state and hidden")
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

type TestOption func(*config.DevEnvsConfig)

func WithReadinessTimeout(timeout int) TestOption {
	return func(c *config.DevEnvsConfig) {
		c.Readiness.ReadinessTimeout = timeout
	}
}

func prepareServerTest(t *testing.T, wg *sync.WaitGroup, logger *zap.SugaredLogger, ec2MockSettings *tests.EC2MockRunnerSettings, options ...TestOption) controller.ControllerClient {
	// server setup
	shutdown := make(chan os.Signal, 1)
	db := tests.NewDBConn(t, testState.pgc.Host)
	devEnvInst := state.NewDevEnvInstances(logger, db)
	ec2MockSettings.Instances = devEnvInst
	testState.lis = bufconn.Listen(1024)
	s := grpc.NewServer()
	devEnvConf := config.DevEnvsConfig{
		EC2: config.EC2Config{
			Type:    "string",
			AMI:     "string",
			Subnets: []string{"string"},
			SG:      []string{"string"},
			IAM:     "string",
			KeyName: "string",
			Tags:    map[string]string{"tag": "tag"},
		},
		Engineer: config.EngineerConfig{
			InstanceLimit: 5,
		},
		Github: config.GithubConnectionConfig{},
		Readiness: config.ReadinessConfig{
			ReadinessToken:   NotifyToken,
			ReadinessTimeout: 1200000,
		},
		Microservices: []config.Microservice{},
		Chaincodes:    []config.Chaincode{},
		WebAppBuckets: map[string]config.WebAppBuckets{
			"qa": {
				Bank:  "stub",
				Admin: "stub",
			},
		},
	}
	for _, opt := range options {
		opt(&devEnvConf)
	}
	ec2SDKMock := tests.NewAwsEC2Mock(ec2MockSettings)
	controllerServer := rpc.NewController(db, logger.With("module", "controller"), shutdown, ec2SDKMock, ec2SDKMock, aws.Config{}, devEnvConf, config.GithubRunnersConfig{})
	controller.RegisterControllerServer(s, controllerServer)
	go func() {
		err := s.Serve(testState.lis)
		if err != nil {
			t.Log("GRPC server terminated: ", err)
		}
		wg.Done()
	}()
	// client set up
	conn, err := grpc.DialContext(context.TODO(), "", grpc.WithContextDialer(bufDialer), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	ctrlClient := controller.NewControllerClient(conn)
	return ctrlClient
}
