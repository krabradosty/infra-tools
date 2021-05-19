package deployment

import (
	"context"
	"errors"
	"github.com/Optherium/ecs-deployer/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
	"strconv"
	"strings"
	"time"
)

type ServiceContext struct {
	State     ServiceState
	Def       ServiceDefinition
	AwsClient AwsEcsClient
	Status    DeploymentStatus
	Details   DeploymentDetails
}

type ServiceState interface {
	UpdateState(context.Context, *ServiceContext) ServiceState
}

type ServiceDefinition struct {
	FullName    string
	GenericName string
	Cluster     string
}

type DeploymentDetails struct {
	TaskDefRevision string
	TaskArn         string
}

func NewServiceContext(serviceName string, clusterName string, awsClient *awsECS.Client) *ServiceContext {
	gConf := config.GetConfig()
	var state ServiceState = &SuccessState{}

	if gConf.Infra.Services[serviceName].Forever {
		state = &UpdateServiceState{Next: &SuccessState{}}
	}
	if gConf.Infra.Services[serviceName].Migrations {
		state = &RunDBMigrationsState{Next: &WaitTaskCompletedState{Next: state}}
	}
	state = &RegisterTaskDefinitionState{Next: state}

	return &ServiceContext{
		State: state,
		Def: ServiceDefinition{
			FullName:    gConf.Infra.Clusters[clusterName].ServicesPrefix + serviceName,
			Cluster:     clusterName,
			GenericName: serviceName, // name without system prefix
		},
		AwsClient: awsClient,
		Status:    DeploymentStatusPending,
	}
}

func (sc *ServiceContext) GetName() string {
	return sc.Def.GenericName
}

func (sc *ServiceContext) GetStatus() DeploymentStatus {
	return sc.Status
}

func (sc *ServiceContext) Execute(ctx context.Context) {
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
		sc.Status = DeploymentStatusFailure
		break
	}
	return
}

func (sc *ServiceContext) execute(ctx context.Context, done chan struct{}) {
	sc.Status = DeploymentStatusInProgress
UpdateStateLoop:
	for {
		switch sc.State.(type) {
		case *SuccessState:
			log.Debugf("Service in success state. Terminating.")
			sc.Status = DeploymentStatusSuccess
			break UpdateStateLoop
		case *FailureState:
			log.Debugf("Service in failure state. Terminating.")
			sc.Status = DeploymentStatusFailure
			break UpdateStateLoop
		default:
			sc.State = sc.State.UpdateState(ctx, sc)
			break
		}

	}
	close(done)
}

type RegisterTaskDefinitionState struct {
	Next ServiceState
}

func (s *RegisterTaskDefinitionState) UpdateState(ctx context.Context, c *ServiceContext) ServiceState {
	log.Debugf("Started update state for RegisterTaskDefinitionState of service: %s", c.Def.FullName)
	globalConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(globalConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	outputDescribe, err := c.AwsClient.DescribeTaskDefinition(rCtx, &awsECS.DescribeTaskDefinitionInput{
		TaskDefinition: &c.Def.FullName,
		Include:        []awsECSTypes.TaskDefinitionField{awsECSTypes.TaskDefinitionFieldTags},
	})
	if err != nil {
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", c.Def.FullName, err)
		return &FailureState{
			ReasonErr: err,
		}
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
	outputReg, err := c.AwsClient.RegisterTaskDefinition(rCtx, registerTaskDefInput)
	if err != nil {
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", c.Def.FullName, err)
		return &FailureState{
			ReasonErr: err,
		}
	}
	log.Debugf("Registed new revision for service: %s:%d", c.Def.FullName, outputReg.TaskDefinition.Revision)

	tdRevision := c.Def.FullName + ":" + strconv.FormatInt(int64(outputReg.TaskDefinition.Revision), 10)
	c.Details.TaskDefRevision = tdRevision

	return s.Next
}

type RunDBMigrationsState struct {
	Next ServiceState
}

func (s *RunDBMigrationsState) UpdateState(ctx context.Context, c *ServiceContext) ServiceState {
	gConf := config.GetConfig()
	startedBy := "ecs-deployer"
	containerName := gConf.Infra.Services[c.Def.GenericName].ContainerName
	count := int32(1)
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	output, err := c.AwsClient.RunTask(rCtx, &awsECS.RunTaskInput{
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
		return &FailureState{
			ReasonErr: err,
		}
	}
	if len(output.Tasks) == 0 {
		log.Errorf("No data about created db migrations task for service %s", c.Def.FullName)
		return &FailureState{
			ReasonErr: errors.New("ecs_task_no_data"),
		}
	}
	log.Debugf("DB migration were run for service: %s. Task arn: %s", c.Def.FullName, *output.Tasks[0].TaskArn)
	c.Details.TaskArn = *output.Tasks[0].TaskArn

	return s.Next
}

type WaitTaskCompletedState struct {
	WaitDelay int
	Next      ServiceState
}

func (s *WaitTaskCompletedState) UpdateState(ctx context.Context, c *ServiceContext) ServiceState {
	log.Debugf("Checking is db migrations task completed for service %s. First sleep for %v", c.Def.FullName, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	output, err := c.AwsClient.DescribeTasks(rCtx, &awsECS.DescribeTasksInput{
		Cluster: &c.Def.Cluster,
		Tasks:   []string{c.Details.TaskArn},
	})
	if err != nil {
		log.Debug("errors occurred: ", err)
		return &FailureState{
			ReasonErr: err,
		}
	}
	if len(output.Tasks) == 0 {
		log.Errorf("No data about created db migrations task for service %s", c.Def.FullName)
		return &FailureState{
			ReasonErr: errors.New("ecs_task_no_data"),
		}
	}
	if *output.Tasks[0].LastStatus != "STOPPED" {
		// retry current state
		delay := s.WaitDelay / 2
		if delay < gConf.ECSStates.Validation.MinDelay {
			delay = gConf.ECSStates.Validation.MinDelay
		}
		s.WaitDelay = delay
		return s
	}
	var containerInfo *awsECSTypes.Container
	for _, container := range output.Tasks[0].Containers {
		if *container.Name == gConf.Infra.Services[c.Def.GenericName].ContainerName {
			containerInfo = &container
		}
	}
	if containerInfo == nil {
		log.Errorf("There is no required container in db migrations task for service %s", c.Def.FullName)
		return &FailureState{
			ReasonErr: errors.New("ecs_task_no_container"),
		}
	}
	// happens when task failed to start
	if containerInfo.ExitCode == nil {
		log.Errorf("db migrations task failed for service %s", c.Def.FullName)
		return &FailureState{
			ReasonErr: errors.New("ecs_task_failed"),
		}
	}
	if *containerInfo.ExitCode != 0 {
		log.Errorf("db migrations task failed for service %s", c.Def.FullName)
		return &FailureState{
			ReasonErr: errors.New("ecs_task_failed"),
		}
	}

	log.Debugf("db migrations task completed for service %s", c.Def.FullName)
	return s.Next
}

type UpdateServiceState struct {
	Next ServiceState
}

func (s *SuccessState) SetDetails(details DeploymentDetails) {}

func (s *UpdateServiceState) UpdateState(ctx context.Context, c *ServiceContext) ServiceState {
	log.Debugf("Here is the task definition revision: %s", c.Details.TaskDefRevision)
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HttpRequestTimeout)*time.Second)
	defer cancel()
	_, err := c.AwsClient.UpdateService(rCtx, &awsECS.UpdateServiceInput{
		Cluster:        &c.Def.Cluster,
		Service:        &c.Def.FullName,
		TaskDefinition: &c.Details.TaskDefRevision,
	})
	if err != nil {
		log.Errorf("Errors occurred during updating service %s. Error: %s", c.Def.FullName, err)
		return &FailureState{
			ReasonErr: err,
		}
	}
	log.Debugf("Update of service has been initialized: %s", c.Def.FullName)

	return s.Next
}

type FailureState struct {
	ReasonErr error
}

func (s *FailureState) UpdateState(ctx context.Context, c *ServiceContext) ServiceState {
	log.Debugf("Invoked UpdateState for FailureState. Nothing to do")
	return nil
}

type SuccessState struct{}

func (s *SuccessState) UpdateState(ctx context.Context, c *ServiceContext) ServiceState {
	log.Debugf("Invoked UpdateState for SuccessState. Nothing to do")
	return nil
}
