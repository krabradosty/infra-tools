package tests

import (
	"context"
	_ "embed" // Calls init function.
	"encoding/hex"
	"fmt"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // required by migrations
	_ "github.com/golang-migrate/migrate/v4/source/file"       // required by migrations
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"infra-tools/fleet/state"
	"infra-tools/foundation/aws"
	"infra-tools/foundation/database"
	"infra-tools/foundation/docker"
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
	//go:embed queries/scheduler_ec2stop_seed.sql
	schedulerEC2StopSeedQuery string
	//go:embed queries/scheduler_ec2idle_seed.sql
	schedulerEC2IdleSeedQuery string
)

var defaultDBConf = database.Config{
	User:     "postgres",
	Password: "postgres",
	Host:     "",
	DB:       "postgres",
	Ssl:      false,
}

var pgContDef = docker.ContainerDef{
	Image:        "postgres:13-alpine",
	InternalPort: "5432",
	Args:         []string{"-e", "POSTGRES_PASSWORD=postgres"},
}

// InitDB creates a test database connection and runs migrations
func InitDB(schemaPath string) (docker.Container, func(), error) {
	container, err := docker.StartContainer(pgContDef)
	if err != nil {
		return container, nil, err
	}
	teardown := func() {
		err = docker.StopContainer(container.ID)
		if err != nil {
			panic(err)
		}
	}
	fmt.Println("Wait 4 seconds for container to start")
	time.Sleep(4 * time.Second)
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

func SeedEC2StopScheduler(host string) error {
	return executeDBQuery(host, schedulerEC2StopSeedQuery)
}

func SeedEC2IdleScheduler(host string) error {
	return executeDBQuery(host, schedulerEC2IdleSeedQuery)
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

type AwsEC2ClientMock struct {
	runInstancesAlwaysError                bool
	changeInstanceStateAlwaysError         bool
	changeInstanceStateAlwaysNotFoundError bool
	instances                              *state.DevEnvInstances
}

type EC2MockRunnerSettings struct {
	RunInstancesError                bool
	ChangeInstanceStateError         bool
	ChangeInstanceStateNotFoundError bool
	Instances                        *state.DevEnvInstances
}

func NewAwsEC2Mock(settings *EC2MockRunnerSettings) aws.EC2Runner {
	return &AwsEC2ClientMock{
		runInstancesAlwaysError:                settings.RunInstancesError,
		changeInstanceStateAlwaysError:         settings.ChangeInstanceStateError,
		changeInstanceStateAlwaysNotFoundError: settings.ChangeInstanceStateNotFoundError,
		instances:                              settings.Instances,
	}
}

func (m *AwsEC2ClientMock) RunInstances(context.Context, *awsEC2SDK.RunInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.RunInstancesOutput, error) {
	if m.runInstancesAlwaysError {
		return nil, errors.New("fake transient error")
	}
	token := make([]byte, 8)
	_, err := rand.Read(token) //nolint:gosec
	if err != nil {
		return nil, err
	}
	privIP := hex.EncodeToString(token)
	awsID := privIP
	return &awsEC2SDK.RunInstancesOutput{
		Instances: []awsEC2SDKTypes.Instance{
			{InstanceId: &awsID, PrivateIpAddress: &privIP},
		},
	}, nil
}

func (m *AwsEC2ClientMock) TerminateInstances(ctx context.Context, in *awsEC2SDK.TerminateInstancesInput, _ ...func(*awsEC2SDK.Options)) (*awsEC2SDK.TerminateInstancesOutput, error) {
	if m.changeInstanceStateAlwaysError {
		return nil, errors.New("fake transient error")
	}
	awsID := in.InstanceIds[0]

	_, err := m.instances.GetByAWSID(ctx, awsID)
	if err != nil {
		return nil, errors.Wrap(err, "error when getting instance to terminate")
	}
	return &awsEC2SDK.TerminateInstancesOutput{
		TerminatingInstances: []awsEC2SDKTypes.InstanceStateChange{
			{InstanceId: &awsID},
		},
	}, nil
}

func (m *AwsEC2ClientMock) StopInstances(ctx context.Context, in *awsEC2SDK.StopInstancesInput, _ ...func(*awsEC2SDK.Options)) (*awsEC2SDK.StopInstancesOutput, error) {
	if m.changeInstanceStateAlwaysNotFoundError {
		return nil, &smithy.GenericAPIError{Code: "InvalidInstanceID.NotFound"}
	}
	if m.changeInstanceStateAlwaysError {
		return nil, errors.New("fake transient error")
	}
	awsID := in.InstanceIds[0]
	_, err := m.instances.GetByAWSID(ctx, awsID)
	if err != nil {
		return nil, errors.Wrap(err, "error when getting instance to stop")
	}
	return &awsEC2SDK.StopInstancesOutput{
		StoppingInstances: []awsEC2SDKTypes.InstanceStateChange{
			{InstanceId: &awsID},
		},
	}, nil
}

func (m *AwsEC2ClientMock) StartInstances(ctx context.Context, in *awsEC2SDK.StartInstancesInput, _ ...func(*awsEC2SDK.Options)) (*awsEC2SDK.StartInstancesOutput, error) {
	if m.changeInstanceStateAlwaysError {
		return nil, errors.New("fake transient error")
	}
	awsID := in.InstanceIds[0]
	_, err := m.instances.GetByAWSID(ctx, awsID)
	if err != nil {
		return nil, errors.Wrap(err, "error when getting instance to start")
	}
	return &awsEC2SDK.StartInstancesOutput{
		StartingInstances: []awsEC2SDKTypes.InstanceStateChange{
			{InstanceId: &awsID},
		},
	}, nil
}
