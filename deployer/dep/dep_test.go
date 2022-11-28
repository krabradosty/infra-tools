package dep

import (
	"context"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/stretchr/testify/assert"
	"infra-tools/deployer/config"
	"sync"
	"testing"
	"time"
)

func TestExecutionSuccess(t *testing.T) {
	ctx := context.Background()
	_, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}
	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionSuccess).
		SetDescribeTasks(MockBuilderSetOptionSuccess).SetRegisterTaskDefinition(MockBuilderSetOptionSuccess).
		SetRunTask(MockBuilderSetOptionSuccess).SetUpdateService(MockBuilderSetOptionSuccess).
		SetDescribeServices(MockBuilderSetOptionSuccess).SetDescribeClusters(MockBuilderSetOptionSuccess).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		srvCtx.Execute(context.TODO(), limiter)
		wg.Done()
	}()
	wg.Wait()
	_, ok := srvCtx.State.(*ServiceSuccessState)
	if !ok {
		t.Error("Service Context completed in the wrong state")
	}
}

func TestExecutionSuccessSkipMigrations(t *testing.T) {
	ctx := context.Background()
	_, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}
	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionSuccess).
		SetDescribeTasks(MockBuilderSetOptionSuccess).SetRegisterTaskDefinition(MockBuilderSetOptionSuccess).
		SetRunTask(MockBuilderSetOptionSuccess).SetUpdateService(MockBuilderSetOptionSuccess).
		SetDescribeServices(MockBuilderSetOptionSuccess).SetDescribeClusters(MockBuilderSetOptionSkip).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		srvCtx.Execute(context.TODO(), limiter)
		wg.Done()
	}()
	wg.Wait()
	assert.Equal(t, true, sc.details.MigrationSkipped)
	_, ok := srvCtx.State.(*ServiceSuccessState)
	if !ok {
		t.Error("Service Context completed in the wrong state")
	}
}

func TestExecutionSkipMissing(t *testing.T) {
	ctx := context.Background()
	_, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}
	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionSkip).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		srvCtx.Execute(context.TODO(), limiter)
		wg.Done()
	}()
	wg.Wait()
	_, ok := srvCtx.State.(*ServiceSkippedState)
	if !ok {
		t.Error("Service Context completed in the wrong state")
	}
}

func TestExecutionError(t *testing.T) {
	ctx := context.Background()
	_, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}
	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionError).
		SetDescribeTasks(MockBuilderSetOptionSuccess).SetRegisterTaskDefinition(MockBuilderSetOptionSuccess).
		SetRunTask(MockBuilderSetOptionSuccess).SetUpdateService(MockBuilderSetOptionSuccess).
		SetDescribeServices(MockBuilderSetOptionSuccess).SetDescribeClusters(MockBuilderSetOptionSuccess).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		srvCtx.Execute(context.TODO(), limiter)
		wg.Done()
	}()
	wg.Wait()
	_, ok := srvCtx.State.(*ServiceFailureState)
	if !ok {
		t.Error("Service Context completed in the wrong state")
	}
}

func TestExecutionFailureInMigrationRun(t *testing.T) {
	ctx := context.Background()
	gConf, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}

	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionSuccess).
		SetDescribeTasks(MockBuilderSetOptionFailure).SetRegisterTaskDefinition(MockBuilderSetOptionSuccess).
		SetRunTask(MockBuilderSetOptionSuccess).SetUpdateService(MockBuilderSetOptionSuccess).
		SetDescribeServices(MockBuilderSetOptionSuccess).SetDescribeClusters(MockBuilderSetOptionSuccess).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	ctx, cancel := context.WithTimeout(context.TODO(), time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
	defer cancel()
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		srvCtx.Execute(ctx, limiter)
		wg.Done()
	}()
	wg.Wait()
	if srvCtx.Status != DeployStatusFailure {
		t.Error("Service Context completed with the wrong status")
	}
}

func TestExecutionFailureInSkippingMigrationRun(t *testing.T) {
	ctx := context.Background()
	gConf, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}

	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionSuccess).
		SetDescribeTasks(MockBuilderSetOptionSuccess).SetRegisterTaskDefinition(MockBuilderSetOptionSuccess).
		SetRunTask(MockBuilderSetOptionSuccess).SetUpdateService(MockBuilderSetOptionSuccess).
		SetDescribeServices(MockBuilderSetOptionSuccess).SetDescribeClusters(MockBuilderSetOptionFailure).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	ctx, cancel := context.WithTimeout(context.TODO(), time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
	defer cancel()
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		srvCtx.Execute(ctx, limiter)
		wg.Done()
	}()
	wg.Wait()
	if srvCtx.Status != DeployStatusFailure {
		t.Error("Service Context completed with the wrong status")
	}
}

func TestExecutionErrorInSkippingMigrationRun(t *testing.T) {
	ctx := context.Background()
	gConf, err := config.LoadDeployerConfig(ctx, "./assets_test/config.yaml")
	if err != nil {
		panic(err)
	}

	t.Log("Initializing")
	awsEcsClient := NewMockBuilder().SetDescribeTaskDefinition(MockBuilderSetOptionSuccess).
		SetDescribeTasks(MockBuilderSetOptionSuccess).SetRegisterTaskDefinition(MockBuilderSetOptionSuccess).
		SetRunTask(MockBuilderSetOptionSuccess).SetUpdateService(MockBuilderSetOptionSuccess).
		SetDescribeServices(MockBuilderSetOptionSuccess).SetDescribeClusters(MockBuilderSetOptionError).GetMock()
	sc := &ServiceStateContext{ECSClient: awsEcsClient, ServiceKey: "fake-service-1", ServiceName: "fakeService",
		Cluster: "fake-cluster-1", ServiceConf: &config.ServiceConfig{ImageTag: "tag1"}}
	state := &RegisterTaskDefinitionState{}
	state.
		SetNext(&RunDBMigrationsState{}).
		SetNext(&WaitDBMigrationState{}).
		SetNext(&UpdateServiceState{}).
		SetNext(&ServiceSuccessState{})
	state.SetContext(sc)
	srvCtx := &DeployContext{
		State:   state,
		Cluster: "fake-cluster-1",
		Name:    "fake-service-1",
	}
	ctx, cancel := context.WithTimeout(context.TODO(), time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
	defer cancel()
	limiter := NewECSConcurrencyLimiter()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		srvCtx.Execute(ctx, limiter)
		wg.Done()
	}()
	wg.Wait()
	if srvCtx.Status != DeployStatusFailure {
		t.Error("Service Context completed with the wrong status")
	}
}

type AWSECSMockBuilder struct {
	mock *AwsEcsClientMock
}

func NewMockBuilder() *AWSECSMockBuilder {
	return &AWSECSMockBuilder{mock: &AwsEcsClientMock{}}
}

type MockBuilderSetOption int

const (
	MockBuilderSetOptionSuccess MockBuilderSetOption = iota
	MockBuilderSetOptionSkip
	MockBuilderSetOptionError
	MockBuilderSetOptionFailure
)

func (b *AWSECSMockBuilder) GetMock() *AwsEcsClientMock {
	return b.mock
}

func (b *AWSECSMockBuilder) SetRegisterTaskDefinition(o MockBuilderSetOption) *AWSECSMockBuilder {
	defaultError := errors.New("err_register_task_definition")
	successOutput := &awsECS.RegisterTaskDefinitionOutput{
		TaskDefinition: &awsECSTypes.TaskDefinition{
			Revision: 10,
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.registerTaskDefinitionResponse.err = nil
		b.mock.registerTaskDefinitionResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.registerTaskDefinitionResponse.err = defaultError
		b.mock.registerTaskDefinitionResponse.output = nil
	default:
	}

	return b
}

func (b *AWSECSMockBuilder) SetDescribeTaskDefinition(o MockBuilderSetOption) *AWSECSMockBuilder {
	fakeImage := "fake-service-1:tag2"
	fakeContainerName := "fake-container-name"
	defaultError := errors.New("err_describe_task_definition")
	skippedError := &smithy.OperationError{Err: &http.ResponseError{ResponseError: &smithyhttp.ResponseError{Err: &awsECSTypes.ClientException{}}}}
	successOutput := &awsECS.DescribeTaskDefinitionOutput{
		TaskDefinition: &awsECSTypes.TaskDefinition{
			ContainerDefinitions: []awsECSTypes.ContainerDefinition{
				{
					Image: &fakeImage,
					Name:  &fakeContainerName,
				},
			},
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.describeTaskDefinitionResponse.err = nil
		b.mock.describeTaskDefinitionResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.describeTaskDefinitionResponse.err = defaultError
		b.mock.describeTaskDefinitionResponse.output = nil
	case MockBuilderSetOptionSkip:
		b.mock.describeTaskDefinitionResponse.err = skippedError
		b.mock.describeTaskDefinitionResponse.output = nil
	default:
	}

	return b
}

func (b *AWSECSMockBuilder) SetUpdateService(o MockBuilderSetOption) *AWSECSMockBuilder {
	defaultError := errors.New("err_update_service")
	futureDeploymentTime := time.Now().Add(time.Hour)
	oldDeploymentTime := time.Now().Add(-1 * time.Hour)
	futureDeploymentID := "fakeNewDeployment"
	oldDeploymentID := "fakeOldDeployment"
	futureDeploymentStatus := "PRIMARY"
	oldDeploymentStatus := "ACTIVE"
	oldDeploymentRolloutStateReason := "deployment completed"
	successOutput := &awsECS.UpdateServiceOutput{
		Service: &awsECSTypes.Service{
			Deployments: []awsECSTypes.Deployment{
				{
					CreatedAt:          &futureDeploymentTime,
					Id:                 &futureDeploymentID,
					Status:             &futureDeploymentStatus,
					RolloutState:       awsECSTypes.DeploymentRolloutStateInProgress,
					RolloutStateReason: nil,
				},
				{
					CreatedAt:          &oldDeploymentTime,
					Id:                 &oldDeploymentID,
					Status:             &oldDeploymentStatus,
					RolloutState:       awsECSTypes.DeploymentRolloutStateCompleted,
					RolloutStateReason: &oldDeploymentRolloutStateReason,
				},
			},
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.updateServiceResponse.err = nil
		b.mock.updateServiceResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.updateServiceResponse.err = defaultError
		b.mock.updateServiceResponse.output = nil
	default:
	}

	return b
}

func (b *AWSECSMockBuilder) SetDescribeServices(o MockBuilderSetOption) *AWSECSMockBuilder {
	defaultError := errors.New("err_describe_services")
	currentDeploymentTime := time.Now().Add(time.Hour)
	currentDeploymentID := "fakeNewDeployment"
	currentDeploymentStatus := "PRIMARY"
	currentDeploymentRolloutStateReason := "deployment completed"
	successOutput := &awsECS.DescribeServicesOutput{
		Services: []awsECSTypes.Service{
			{
				Deployments: []awsECSTypes.Deployment{
					{
						CreatedAt:          &currentDeploymentTime,
						Id:                 &currentDeploymentID,
						Status:             &currentDeploymentStatus,
						RolloutState:       awsECSTypes.DeploymentRolloutStateCompleted,
						RolloutStateReason: &currentDeploymentRolloutStateReason,
					},
				},
			},
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.describeServicesResponse.err = nil
		b.mock.describeServicesResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.describeServicesResponse.err = defaultError
		b.mock.describeServicesResponse.output = nil
	default:
	}

	return b
}

func (b *AWSECSMockBuilder) SetDescribeClusters(o MockBuilderSetOption) *AWSECSMockBuilder {
	defaultError := errors.New("err_describe_clusters")
	enabledTagKey := "enabled"
	enabledTagValue := "true"
	disabledTagValue := "false"

	successOutput := &awsECS.DescribeClustersOutput{
		Clusters: []awsECSTypes.Cluster{
			{
				Tags: []awsECSTypes.Tag{
					{
						Key:   &enabledTagKey,
						Value: &enabledTagValue,
					},
				},
			},
		},
	}

	failureOutput := &awsECS.DescribeClustersOutput{
		Clusters: []awsECSTypes.Cluster{
			{
				Tags: []awsECSTypes.Tag{
					{
						Key:   &enabledTagKey,
						Value: &enabledTagValue,
					},
				},
			},
			{
				Tags: []awsECSTypes.Tag{
					{
						Key:   &enabledTagKey,
						Value: &enabledTagValue,
					},
				},
			},
		},
	}

	skippedOutput := &awsECS.DescribeClustersOutput{
		Clusters: []awsECSTypes.Cluster{
			{
				Tags: []awsECSTypes.Tag{
					{
						Key:   &enabledTagKey,
						Value: &disabledTagValue,
					},
				},
			},
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.describeClustersResponse.err = nil
		b.mock.describeClustersResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.describeClustersResponse.err = defaultError
		b.mock.describeClustersResponse.output = nil
	case MockBuilderSetOptionFailure:
		b.mock.describeClustersResponse.err = nil
		b.mock.describeClustersResponse.output = failureOutput
	case MockBuilderSetOptionSkip:
		b.mock.describeClustersResponse.err = nil
		b.mock.describeClustersResponse.output = skippedOutput
	default:
	}

	return b
}

func (b *AWSECSMockBuilder) SetRunTask(o MockBuilderSetOption) *AWSECSMockBuilder {
	fakeTaskArn := "fake.task.arn"
	defaultError := errors.New("err_run_task")
	successOutput := &awsECS.RunTaskOutput{
		Tasks: []awsECSTypes.Task{
			{TaskArn: &fakeTaskArn},
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.runTaskResponse.err = nil
		b.mock.runTaskResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.runTaskResponse.err = defaultError
		b.mock.runTaskResponse.output = nil
	default:
	}

	return b
}

func (b *AWSECSMockBuilder) SetDescribeTasks(o MockBuilderSetOption) *AWSECSMockBuilder {
	defaultError := errors.New("err_describe_task")
	stoppedStatus := "STOPPED"
	runningStatus := "RUNNING"
	containerName := "fake-container-name"
	exitCode := int32(0)
	successOutput := &awsECS.DescribeTasksOutput{
		Tasks: []awsECSTypes.Task{
			{
				LastStatus: &stoppedStatus,
				Containers: []awsECSTypes.Container{
					{Name: &containerName, ExitCode: &exitCode},
				},
			},
		},
	}
	failureOutput := &awsECS.DescribeTasksOutput{
		Tasks: []awsECSTypes.Task{
			{
				LastStatus: &runningStatus,
				Containers: []awsECSTypes.Container{
					{Name: &containerName, ExitCode: &exitCode},
				},
			},
		},
	}

	switch o {
	case MockBuilderSetOptionSuccess:
		b.mock.describeTasksResponse.err = nil
		b.mock.describeTasksResponse.output = successOutput
	case MockBuilderSetOptionError:
		b.mock.describeTasksResponse.err = defaultError
		b.mock.describeTasksResponse.output = nil
	case MockBuilderSetOptionFailure:
		b.mock.describeTasksResponse.err = nil
		b.mock.describeTasksResponse.output = failureOutput
	default:
	}

	return b
}

type AwsEcsClientMock struct {
	registerTaskDefinitionResponse struct {
		output *awsECS.RegisterTaskDefinitionOutput
		err    error
	}
	describeTaskDefinitionResponse struct {
		output *awsECS.DescribeTaskDefinitionOutput
		err    error
	}
	updateServiceResponse struct {
		output *awsECS.UpdateServiceOutput
		err    error
	}
	describeServicesResponse struct {
		output *awsECS.DescribeServicesOutput
		err    error
	}
	runTaskResponse struct {
		output *awsECS.RunTaskOutput
		err    error
	}
	describeTasksResponse struct {
		output *awsECS.DescribeTasksOutput
		err    error
	}
	describeClustersResponse struct {
		output *awsECS.DescribeClustersOutput
		err    error
	}
}

func (c *AwsEcsClientMock) RegisterTaskDefinition(context.Context, *awsECS.RegisterTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.RegisterTaskDefinitionOutput, error) {
	return c.registerTaskDefinitionResponse.output, c.registerTaskDefinitionResponse.err
}

func (c *AwsEcsClientMock) DescribeTaskDefinition(context.Context, *awsECS.DescribeTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.DescribeTaskDefinitionOutput, error) {
	return c.describeTaskDefinitionResponse.output, c.describeTaskDefinitionResponse.err
}

func (c *AwsEcsClientMock) UpdateService(context.Context, *awsECS.UpdateServiceInput, ...func(*awsECS.Options)) (*awsECS.UpdateServiceOutput, error) {
	return c.updateServiceResponse.output, c.updateServiceResponse.err
}
func (c *AwsEcsClientMock) RunTask(context.Context, *awsECS.RunTaskInput, ...func(*awsECS.Options)) (*awsECS.RunTaskOutput, error) {
	return c.runTaskResponse.output, c.runTaskResponse.err
}
func (c *AwsEcsClientMock) DescribeTasks(context.Context, *awsECS.DescribeTasksInput, ...func(*awsECS.Options)) (*awsECS.DescribeTasksOutput, error) {
	return c.describeTasksResponse.output, c.describeTasksResponse.err
}

func (c *AwsEcsClientMock) DescribeServices(context.Context, *awsECS.DescribeServicesInput, ...func(*awsECS.Options)) (*awsECS.DescribeServicesOutput, error) {
	return c.describeServicesResponse.output, c.describeServicesResponse.err
}

func (c *AwsEcsClientMock) DescribeClusters(context.Context, *awsECS.DescribeClustersInput, ...func(*awsECS.Options)) (*awsECS.DescribeClustersOutput, error) {
	return c.describeClustersResponse.output, c.describeClustersResponse.err
}
