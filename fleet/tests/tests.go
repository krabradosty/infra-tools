package tests

import (
	"context"
	_ "embed" // Calls init function.
	"encoding/hex"
	"fmt"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // required by migrations
	_ "github.com/golang-migrate/migrate/v4/source/file"       // required by migrations
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"math/rand"
	"testing"
	"time"
)

var (
	//go:embed queries/wipeout.sql
	wipeoutQuery string
	//go:embed queries/rpc_seed.sql
	rpcSeedQuery string
	//go:embed queries/clean_instances.sql
	cleanInstancesQuery string
)

var defaultDBConf = database.Config{
	User:     "postgres",
	Password: "postgres",
	Host:     "",
	DB:       "postgres",
	Ssl:      false,
}

// InitDB creates a test database connection and runs migrations
func InitDB(cDef docker.ContainerDef, schemaPath string) (docker.Container, func(), error) {
	container, err := docker.StartContainer(cDef)
	if err != nil {
		return container, nil, err
	}
	teardown := func() {
		err = docker.StopContainer(container.ID)
		if err != nil {
			panic(err)
		}
	}
	fmt.Println("Wait 2 seconds container to start")
	time.Sleep(2 * time.Second)
	conf := defaultDBConf
	conf.Host = container.Host
	done, err := database.Migrate(conf, fmt.Sprintf("file://%s", schemaPath))
	if err != nil {
		return container, nil, errors.Wrap(err, "fail to run database migrations")
	}
	if !done {
		fmt.Println("No new migrations to run")
	} else {
		fmt.Println("Migrations completed")
	}
	return container, teardown, nil
}

func NewDBConn(t *testing.T, host string) *sqlx.DB {
	conf := defaultDBConf
	conf.Host = host
	db, err := database.Open(conf)
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err != nil {
		t.Fatal("fail to open database connection", err)
	}
	return db
}

func WipeOutDB(host string) error {
	return executeDBQuery(host, wipeoutQuery)
}

func CleanInstances(host string) error {
	return executeDBQuery(host, cleanInstancesQuery)
}

func SeedRPCDB(host string) error {
	return executeDBQuery(host, rpcSeedQuery)
}

func executeDBQuery(host string, query string) error {
	conf := defaultDBConf
	conf.Host = host
	db, err := database.Open(conf)
	defer func() {
		err := db.Close()
		if err != nil {
			fmt.Println("Fail to close db connection: ", err)
		}
	}()
	if err != nil {
		return errors.Wrap(err, "fail to open database connection")
	}
	_, err = db.Exec(query)
	if err != nil {
		return errors.Wrap(err, "fail to execute query")
	}
	return nil
}

func NewAwsEC2Mock(runInstancesError, terminateInstancesError bool) *AwsEC2ClientMock {
	return &AwsEC2ClientMock{
		runInstancesAlwaysError:       runInstancesError,
		terminateInstancesAlwaysError: terminateInstancesError,
		instances:                     make(map[string]string),
	}
}

type AwsEC2ClientMock struct {
	runInstancesAlwaysError       bool
	terminateInstancesAlwaysError bool
	instances                     map[string]string
}

func (m *AwsEC2ClientMock) RunInstances(context.Context, *awsEC2SDK.RunInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.RunInstancesOutput, error) {
	if m.runInstancesAlwaysError {
		return nil, errors.New("fake transient error")
	}
	token := make([]byte, 8)
	_, err := rand.Read(token) // nolint:gosec
	if err != nil {
		return nil, err
	}
	privIP := hex.EncodeToString(token)
	awsID := privIP
	m.instances[awsID] = privIP
	return &awsEC2SDK.RunInstancesOutput{
		Instances: []awsEC2SDKTypes.Instance{
			{InstanceId: &awsID, PrivateIpAddress: &privIP},
		},
	}, nil
}

func (m *AwsEC2ClientMock) TerminateInstances(ctx context.Context, in *awsEC2SDK.TerminateInstancesInput, o ...func(*awsEC2SDK.Options)) (*awsEC2SDK.TerminateInstancesOutput, error) {
	if m.terminateInstancesAlwaysError {
		return nil, errors.New("fake transient error")
	}
	awsID := in.InstanceIds[0]
	_, ok := m.instances[awsID]
	if !ok {
		return nil, errors.New("fake instance doesn't exist")
	}
	return &awsEC2SDK.TerminateInstancesOutput{
		TerminatingInstances: []awsEC2SDKTypes.InstanceStateChange{
			{InstanceId: &awsID},
		},
	}, nil
}
