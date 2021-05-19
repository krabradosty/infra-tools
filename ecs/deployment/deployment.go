package deployment

import (
	"context"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
)

type Deployment interface {
	Execute(context.Context)
	GetName() string
	GetStatus() DeploymentStatus
}

type DeploymentStatus string

const (
	DeploymentStatusPending    DeploymentStatus = "Pending"
	DeploymentStatusInProgress                  = "InProgress"
	DeploymentStatusSuccess                     = "Done"
	DeploymentStatusFailure                     = "Failure"
)

type AwsEcsClient interface {
	RegisterTaskDefinition(context.Context, *awsECS.RegisterTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.RegisterTaskDefinitionOutput, error)
	DescribeTaskDefinition(context.Context, *awsECS.DescribeTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.DescribeTaskDefinitionOutput, error)
	UpdateService(context.Context, *awsECS.UpdateServiceInput, ...func(*awsECS.Options)) (*awsECS.UpdateServiceOutput, error)
	RunTask(context.Context, *awsECS.RunTaskInput, ...func(*awsECS.Options)) (*awsECS.RunTaskOutput, error)
	DescribeTasks(context.Context, *awsECS.DescribeTasksInput, ...func(*awsECS.Options)) (*awsECS.DescribeTasksOutput, error)
}
