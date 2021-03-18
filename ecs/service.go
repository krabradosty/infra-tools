package ecs

import (
	"context"
	"errors"
	"github.com/Optherium/ecs-deployer/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ServiceContext struct {
	State     ServiceState
	Def       ServiceDefinition
	awsClient AwsEcsClient
	Status    ServiceDeploymentStatus
}

type ServiceDeploymentStatus string

const (
	ServiceDeploymentStatusPending    ServiceDeploymentStatus = "Pending"
	ServiceDeploymentStatusInProgress                         = "InProgress"
	ServiceDeploymentStatusSuccess                            = "Done"
	ServiceDeploymentStatusFailure                            = "Failure"
)

func NewServiceContext(serviceName string, clusterName string, awsClient *awsECS.Client) *ServiceContext {
	gConf := config.GetConfig()
	return &ServiceContext{
		State: &RegisterTaskDefinitionState{},
		Def: ServiceDefinition{
			FullName:    gConf.Infra.Clusters[clusterName].ServicesPrefix + serviceName,
			Cluster:     clusterName,
			GenericName: serviceName, // name without system prefix
		},
		awsClient: awsClient,
		Status:    ServiceDeploymentStatusPending,
	}
}

func (sc *ServiceContext) Execute(ctx context.Context, clusterWg *sync.WaitGroup) {
	log.Debugf("Started execution for service %s of cluster %s", sc.Def.FullName, sc.Def.Cluster)
	done := make(chan struct{})
	go sc.execute(ctx, done)

	select {
	case <-done:
		log.Debugf("Completed execution for service %s of cluster %s", sc.Def.FullName, sc.Def.Cluster)
		break
	case <-ctx.Done():
		log.Errorf("Timeout of execution for service %s of cluster %s", sc.Def.FullName, sc.Def.Cluster)
		sc.State = &FailureState{
			ReasonErr: ctx.Err(),
		}
		sc.Status = ServiceDeploymentStatusFailure
		break
	}
	clusterWg.Done()
	return
}

func (sc *ServiceContext) execute(ctx context.Context, done chan struct{}) {
	sc.Status = ServiceDeploymentStatusInProgress
UpdateStateLoop:
	for {
		switch sc.State.(type) {
		case *SuccessState:
			log.Debugf("Service in success state. Terminating.")
			sc.Status = ServiceDeploymentStatusSuccess
			break UpdateStateLoop
		case *FailureState:
			log.Debugf("Service in failure state. Terminating.")
			sc.Status = ServiceDeploymentStatusFailure
			break UpdateStateLoop
		default:
			sc.State.UpdateState(ctx, sc)
			break
		}

	}
	close(done)
}

type ServiceState interface {
	UpdateState(context.Context, *ServiceContext)
}

type ServiceDefinition struct {
	FullName    string
	GenericName string
	Cluster     string
}

type RegisterTaskDefinitionState struct {
}

func (s *RegisterTaskDefinitionState) UpdateState(ctx context.Context, c *ServiceContext) {
	log.Debugf("Started update state for RegisterTaskDefinitionState of service: %s", c.Def.FullName)
	globalConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(globalConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	outputDescribe, err := c.awsClient.DescribeTaskDefinition(rCtx, &awsECS.DescribeTaskDefinitionInput{
		TaskDefinition: &c.Def.FullName,
		Include:        []awsECSTypes.TaskDefinitionField{awsECSTypes.TaskDefinitionFieldTags},
	})
	if err != nil {
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", c.Def.FullName, err)
		c.State = &FailureState{
			ReasonErr: err,
		}
		return
	}

	toUpdate := globalConf.Infra.Services[c.Def.GenericName].ContainerName
	containers := make([]awsECSTypes.ContainerDefinition, len(outputDescribe.TaskDefinition.ContainerDefinitions))
	for i, cont := range outputDescribe.TaskDefinition.ContainerDefinitions {
		if *cont.Name == toUpdate {
			split := strings.Split(*cont.Image, ":")
			newImage := split[0] + ":" + globalConf.Clusters[c.Def.Cluster].Services[c.Def.GenericName].ImageTag
			cont.Image = &newImage
		}
		containers[i] = cont
	}

	registerTaskDefInput := &awsECS.RegisterTaskDefinitionInput{
		ContainerDefinitions:    containers,
		Family:                  &c.Def.FullName,
		Cpu:                     outputDescribe.TaskDefinition.Cpu,
		ExecutionRoleArn:        outputDescribe.TaskDefinition.ExecutionRoleArn,
		InferenceAccelerators:   outputDescribe.TaskDefinition.InferenceAccelerators,
		IpcMode:                 outputDescribe.TaskDefinition.IpcMode,
		Memory:                  outputDescribe.TaskDefinition.Memory,
		NetworkMode:             outputDescribe.TaskDefinition.NetworkMode,
		PidMode:                 outputDescribe.TaskDefinition.PidMode,
		PlacementConstraints:    outputDescribe.TaskDefinition.PlacementConstraints,
		ProxyConfiguration:      outputDescribe.TaskDefinition.ProxyConfiguration,
		RequiresCompatibilities: outputDescribe.TaskDefinition.RequiresCompatibilities,
		Tags:                    outputDescribe.Tags,
		TaskRoleArn:             outputDescribe.TaskDefinition.TaskRoleArn,
		Volumes:                 outputDescribe.TaskDefinition.Volumes,
	}
	rCtx, cancel2 := context.WithTimeout(ctx, time.Duration(globalConf.HttpRequestTimeout)*time.Second)
	defer cancel2()
	outputReg, err := c.awsClient.RegisterTaskDefinition(rCtx, registerTaskDefInput)
	if err != nil {
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", c.Def.FullName, err)
		c.State = &FailureState{
			ReasonErr: err,
		}
		return
	}
	log.Debugf("Registed new revision for service: %s:%d", c.Def.FullName, outputReg.TaskDefinition.Revision)

	tdRevision := c.Def.FullName + ":" + strconv.FormatInt(int64(outputReg.TaskDefinition.Revision), 10)

	if globalConf.Infra.Services[c.Def.GenericName].Migrations {
		c.State = &RunDBMigrationsState{
			TaskDefRevision: tdRevision,
		}
		return
	}
	if globalConf.Infra.Services[c.Def.GenericName].Forever {
		c.State = &UpdateServiceState{
			TaskDefRevision: tdRevision,
		}
	} else {
		c.State = &SuccessState{}
	}

}

type RunDBMigrationsState struct {
	TaskDefRevision string
}

func (s *RunDBMigrationsState) UpdateState(ctx context.Context, c *ServiceContext) {
	gConf := config.GetConfig()
	startedBy := "ecs-deployer"
	containerName := gConf.Infra.Services[c.Def.GenericName].ContainerName
	count := int32(1)
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	output, err := c.awsClient.RunTask(rCtx, &awsECS.RunTaskInput{
		Cluster:              &c.Def.Cluster,
		TaskDefinition:       &c.Def.FullName,
		Count:                &count,
		EnableECSManagedTags: true,
		LaunchType:           awsECSTypes.LaunchTypeFargate,
		PropagateTags:        awsECSTypes.PropagateTagsTaskDefinition,
		StartedBy:            &startedBy,
		Overrides: &awsECSTypes.TaskOverride{
			ContainerOverrides: []awsECSTypes.ContainerOverride{
				{
					Command: []string{
						"migrate",
					},
					Name: &containerName,
				},
			},
		},
		NetworkConfiguration: &awsECSTypes.NetworkConfiguration{
			AwsvpcConfiguration: &awsECSTypes.AwsVpcConfiguration{
				Subnets:        gConf.Infra.Clusters[c.Def.Cluster].Subnets,
				SecurityGroups: gConf.Infra.Clusters[c.Def.Cluster].SecurityGroups,
			},
		},
	})

	if err != nil {
		log.Errorf("Errors occurred during running db migrations for service %s. Error: %s", c.Def.FullName, err)
		c.State = &FailureState{
			ReasonErr: err,
		}
		return
	}
	if len(output.Tasks) == 0 {
		log.Errorf("No data about created db migrations task for service %s", c.Def.FullName)
		c.State = &FailureState{
			ReasonErr: errors.New("ecs_task_no_data"),
		}
		return
	}
	log.Debugf("DB migration were run for service: %s. Task arn: %s", c.Def.FullName, *output.Tasks[0].TaskArn)

	c.State = &WaitTaskCompletedState{
		TaskDefRevision: s.TaskDefRevision,
		TaskArn:         *output.Tasks[0].TaskArn,
		WaitDelay:       gConf.ECSStates.Validation.InitialDelay,
	}
}

type WaitTaskCompletedState struct {
	TaskDefRevision string
	TaskArn         string
	WaitDelay       int
}

func (s *WaitTaskCompletedState) UpdateState(ctx context.Context, c *ServiceContext) {
	log.Debugf("Checking is db migrations task completed for service %s. First sleep for %v", c.Def.FullName, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	output, err := c.awsClient.DescribeTasks(rCtx, &awsECS.DescribeTasksInput{
		Cluster: &c.Def.Cluster,
		Tasks:   []string{s.TaskArn},
	})
	if err != nil {
		log.Debug("errors occurred: ", err)
		c.State = &FailureState{
			ReasonErr: err,
		}
		return
	}
	if len(output.Tasks) == 0 {
		log.Errorf("No data about created db migrations task for service %s", c.Def.FullName)
		c.State = &FailureState{
			ReasonErr: errors.New("ecs_task_no_data"),
		}
		return
	}
	if *output.Tasks[0].LastStatus != "STOPPED" {
		// retry current state
		delay := s.WaitDelay / 2
		if delay < gConf.ECSStates.Validation.MinDelay {
			delay = gConf.ECSStates.Validation.MinDelay
		}
		s.WaitDelay = delay
		return
	}
	var containerInfo *awsECSTypes.Container
	for _, container := range output.Tasks[0].Containers {
		if *container.Name == gConf.Infra.Services[c.Def.GenericName].ContainerName {
			containerInfo = &container
		}
	}
	if containerInfo == nil {
		log.Errorf("There is no required container in db migrations task for service %s", c.Def.FullName)
		c.State = &FailureState{
			ReasonErr: errors.New("ecs_task_no_container"),
		}
		return
	}
	// happens when task failed to start
	if containerInfo.ExitCode == nil {
		log.Errorf("db migrations task failed for service %s", c.Def.FullName)
		c.State = &FailureState{
			ReasonErr: errors.New("ecs_task_failed"),
		}
		return
	}
	if *containerInfo.ExitCode != 0 {
		log.Errorf("db migrations task failed for service %s", c.Def.FullName)
		c.State = &FailureState{
			ReasonErr: errors.New("ecs_task_failed"),
		}
		return
	}

	log.Debugf("db migrations task completed for service %s", c.Def.FullName)
	if gConf.Infra.Services[c.Def.GenericName].Forever {
		c.State = &UpdateServiceState{
			TaskDefRevision: s.TaskDefRevision,
		}
	} else {
		c.State = &SuccessState{}
	}
}

type UpdateServiceState struct {
	TaskDefRevision string
}

func (s *UpdateServiceState) UpdateState(ctx context.Context, c *ServiceContext) {
	log.Debugf("Here is the task definition revision: %s", s.TaskDefRevision)
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	_, err := c.awsClient.UpdateService(rCtx, &awsECS.UpdateServiceInput{
		Cluster:        &c.Def.Cluster,
		Service:        &c.Def.FullName,
		TaskDefinition: &s.TaskDefRevision,
	})
	if err != nil {
		log.Errorf("Errors occurred during updating service %s. Error: %s", c.Def.FullName, err)
		c.State = &FailureState{
			ReasonErr: err,
		}
		return
	}
	log.Debugf("Update of service has been initialized: %s", c.Def.FullName)

	c.State = &SuccessState{}
}

type FailureState struct {
	ReasonErr error
}

func (s *FailureState) UpdateState(ctx context.Context, c *ServiceContext) {
	log.Debugf("Invoked UpdateState for FailureState. Nothing to do")
}

type SuccessState struct {
}

func (s *SuccessState) UpdateState(ctx context.Context, c *ServiceContext) {
	log.Debugf("Invoked UpdateState for SuccessState. Nothing to do")
}

type AwsEcsClient interface {
	RegisterTaskDefinition(context.Context, *awsECS.RegisterTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.RegisterTaskDefinitionOutput, error)
	DescribeTaskDefinition(context.Context, *awsECS.DescribeTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.DescribeTaskDefinitionOutput, error)
	UpdateService(context.Context, *awsECS.UpdateServiceInput, ...func(*awsECS.Options)) (*awsECS.UpdateServiceOutput, error)
	RunTask(context.Context, *awsECS.RunTaskInput, ...func(*awsECS.Options)) (*awsECS.RunTaskOutput, error)
	DescribeTasks(context.Context, *awsECS.DescribeTasksInput, ...func(*awsECS.Options)) (*awsECS.DescribeTasksOutput, error)
}
