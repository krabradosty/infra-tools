package ecs

import (
	"context"
	"errors"
	"github.com/Optherium/ecs-deployer/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"sync"
	"testing"
)

func TestRegisterTaskDefinitionState(t *testing.T) {
	config.InitConfig("../")
	t.Log("Initializing")
	srvCtx := &ServiceContext{
		State: &RegisterTaskDefinitionState{},
		Def: ServiceDefinition{
			FullName: "fake",
			Cluster:  "fake",
		},
		awsClient: &AwsEcsCliMock{},
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go srvCtx.Execute(context.TODO(), &wg)
	wg.Wait()
	_, ok := srvCtx.State.(*SuccessState)
	if !ok {
		t.Error("Service Context completed in the wrong state")
	}
}

type AwsEcsCliMock struct {
}

func (cli *AwsEcsCliMock) RegisterTaskDefinition(context.Context, *awsECS.RegisterTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.RegisterTaskDefinitionOutput, error) {
	return &awsECS.RegisterTaskDefinitionOutput{
		TaskDefinition: &awsECSTypes.TaskDefinition{
			Revision: 10,
		},
	}, nil
}

func (cli *AwsEcsCliMock) DescribeTaskDefinition(context.Context, *awsECS.DescribeTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.DescribeTaskDefinitionOutput, error) {
	fakeImage := "fake:12"
	return &awsECS.DescribeTaskDefinitionOutput{
		TaskDefinition: &awsECSTypes.TaskDefinition{
			ContainerDefinitions: []awsECSTypes.ContainerDefinition{
				{
					Image: &fakeImage,
				},
			},
		},
	}, nil
}

func (cli *AwsEcsCliMock) UpdateService(context.Context, *awsECS.UpdateServiceInput, ...func(*awsECS.Options)) (*awsECS.UpdateServiceOutput, error) {
	return nil, errors.New("not_implemented")
}
func (cli *AwsEcsCliMock) RunTask(context.Context, *awsECS.RunTaskInput, ...func(*awsECS.Options)) (*awsECS.RunTaskOutput, error) {
	return nil, errors.New("not_implemented")
}
func (cli *AwsEcsCliMock) DescribeTasks(context.Context, *awsECS.DescribeTasksInput, ...func(*awsECS.Options)) (*awsECS.DescribeTasksOutput, error) {
	return nil, errors.New("not_implemented")
}
