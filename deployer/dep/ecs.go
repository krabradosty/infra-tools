package dep

import (
	"context"
	"errors"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/smithy-go"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"strconv"
	"strings"
	"time"
)

// Deployment data of microservice
type ServiceStateContext struct {
	Details     ServiceStateDetails
	ECSClient   AwsEcsClient
	ServiceKey  string
	ServiceName string
	ServiceConf *config.ServiceConfig
	Cluster     string
}

type ServiceStateDetails struct {
	TaskDefRevision      string
	TaskArn              string
	InitialServiceUpdate time.Time
}

// Required for tests
type AwsEcsClient interface {
	RegisterTaskDefinition(context.Context, *awsECS.RegisterTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.RegisterTaskDefinitionOutput, error)
	DescribeTaskDefinition(context.Context, *awsECS.DescribeTaskDefinitionInput, ...func(*awsECS.Options)) (*awsECS.DescribeTaskDefinitionOutput, error)
	UpdateService(context.Context, *awsECS.UpdateServiceInput, ...func(*awsECS.Options)) (*awsECS.UpdateServiceOutput, error)
	RunTask(context.Context, *awsECS.RunTaskInput, ...func(*awsECS.Options)) (*awsECS.RunTaskOutput, error)
	DescribeTasks(context.Context, *awsECS.DescribeTasksInput, ...func(*awsECS.Options)) (*awsECS.DescribeTasksOutput, error)
	DescribeServices(context.Context, *awsECS.DescribeServicesInput, ...func(*awsECS.Options)) (*awsECS.DescribeServicesOutput, error)
}

// Represents microservice state
type ServiceState interface {
	DeployState
	SetContext(*ServiceStateContext)
}

// Builds a chain of states required to be executed for ms deployment
func NewECSContext(serviceKey string, serviceConf *config.ServiceConfig, clusterName string, awsClient AwsEcsClient) *DeployContext {
	gConf := config.GetConfig()
	var state ServiceState = &ServiceSuccessState{}
	if gConf.Infra.Services[serviceKey].Forever {
		delay := gConf.ECSStates.Validation.InitialDelay
		if gConf.Infra.Services[serviceKey].Lb {
			delay = gConf.ECSStates.Validation.InitialDelayLb
		}
		state = &UpdateServiceState{Next: &ValidateServiceState{Next: state, WaitDelay: delay}}
	}

	if gConf.Infra.Services[serviceKey].Migrations {
		state = &RunDBMigrationsState{
			Next: &WaitTaskCompletedState{
				Next: state, WaitDelay: gConf.ECSStates.Validation.InitialDelay,
			},
			WaitDelay: gConf.ECSStates.Validation.InitialDelay,
		}
	}
	state = &RegisterTaskDefinitionState{Next: state}

	state.SetContext(&ServiceStateContext{
		Cluster:     clusterName,
		ServiceKey:  serviceKey,
		ServiceName: gConf.Infra.Services[serviceKey].Name,
		ServiceConf: serviceConf,
		ECSClient:   awsClient,
	})
	return &DeployContext{
		Cluster:   clusterName,
		Name:      gConf.Infra.Services[serviceKey].Name,
		ConfigKey: serviceKey,
		State:     state,
		Status:    DeployStatusPending,
	}
}

type RegisterTaskDefinitionState struct {
	context *ServiceStateContext
	Next    ServiceState
}

func (s *RegisterTaskDefinitionState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *RegisterTaskDefinitionState) UpdateState(ctx context.Context) DeployState {
	globalConf := config.GetConfig()
	fullName := globalConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName
	log.Debugf("Started update state for RegisterTaskDefinitionState of service: %s", fullName)

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(globalConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	outputDescribe, err := s.context.ECSClient.DescribeTaskDefinition(rCtx, &awsECS.DescribeTaskDefinitionInput{
		TaskDefinition: &fullName,
		Include:        []awsECSTypes.TaskDefinitionField{awsECSTypes.TaskDefinitionFieldTags},
	})
	if err != nil {
		// pretty sure that's the best we can do with detecting that the task definition was missing
		// there aren't many errors when describing task definition either way
		if smithyErr, ok := err.(*smithy.OperationError); globalConf.Ecs.SkipMissingServices && ok {
			if httpErr, ok := smithyErr.Err.(*http.ResponseError); ok {
				if _, ok = httpErr.Err.(*awsECSTypes.ClientException); ok {
					log.Debugf("Task definition for service %s does not exist, skipping", fullName)
					return &ServiceSkippedState{
						context: s.context,
					}
				}
			}
		}
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", fullName, err)
		return &ServiceFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}

	toUpdate := globalConf.Infra.Services[s.context.ServiceKey].ContainerName
	containers := make([]awsECSTypes.ContainerDefinition, len(outputDescribe.TaskDefinition.ContainerDefinitions))
	for i, cont := range outputDescribe.TaskDefinition.ContainerDefinitions {
		if *cont.Name == toUpdate {
			split := strings.Split(*cont.Image, ":")
			newImage := split[0] + ":" + s.context.ServiceConf.ImageTag
			cont.Image = &newImage
		}
		containers[i] = cont
	}

	registerTaskDefInput := &awsECS.RegisterTaskDefinitionInput{
		ContainerDefinitions:    containers,
		Family:                  &fullName,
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
	rCtx, cancel2 := context.WithTimeout(ctx, time.Duration(globalConf.HTTPRequestTimeout)*time.Second)
	defer cancel2()
	outputReg, err := s.context.ECSClient.RegisterTaskDefinition(rCtx, registerTaskDefInput)
	if err != nil {
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", fullName, err)
		return &ServiceFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	log.Debugf("Registered new revision for service: %s:%d", fullName, outputReg.TaskDefinition.Revision)

	tdRevision := fullName + ":" + strconv.FormatInt(int64(outputReg.TaskDefinition.Revision), 10)
	s.context.Details.TaskDefRevision = tdRevision

	n := s.Next
	n.SetContext(s.context)
	return n
}

type RunDBMigrationsState struct {
	WaitDelay int
	context   *ServiceStateContext
	Next      ServiceState
}

func (s *RunDBMigrationsState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *RunDBMigrationsState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName
	startedBy := "ecs-deployer"
	containerName := gConf.Infra.Services[s.context.ServiceKey].ContainerName
	count := int32(1)
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()

	var networkConfiguration *awsECSTypes.NetworkConfiguration
	if gConf.Infra.Clusters[s.context.Cluster].Mode == awsECSTypes.LaunchTypeFargate {
		networkConfiguration = &awsECSTypes.NetworkConfiguration{
			AwsvpcConfiguration: &awsECSTypes.AwsVpcConfiguration{
				Subnets:        gConf.Infra.Clusters[s.context.Cluster].Subnets,
				SecurityGroups: gConf.Infra.Clusters[s.context.Cluster].SecurityGroups,
			},
		}
	}
	migrateCmd := []string{"migrate"}
	if len(gConf.Infra.Services[s.context.ServiceKey].MigrateCmd) > 0 {
		migrateCmd = strings.Split(gConf.Infra.Services[s.context.ServiceKey].MigrateCmd, " ")
	}
	output, err := s.context.ECSClient.RunTask(rCtx, &awsECS.RunTaskInput{
		Cluster:              &s.context.Cluster,
		TaskDefinition:       &fullName,
		Count:                &count,
		EnableECSManagedTags: true,
		LaunchType:           gConf.Infra.Clusters[s.context.Cluster].Mode,
		PropagateTags:        awsECSTypes.PropagateTagsTaskDefinition,
		StartedBy:            &startedBy,
		Overrides: &awsECSTypes.TaskOverride{
			ContainerOverrides: []awsECSTypes.ContainerOverride{
				{
					Command: migrateCmd,
					Name:    &containerName,
				},
			},
		},
		NetworkConfiguration: networkConfiguration,
	})

	if err != nil {
		log.Errorf("Errors occurred during running db migrations for service %s. Error: %s", fullName, err)
		return &ServiceFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	for _, failure := range output.Failures {
		// if at least one failure was because of lack of resources then retry after a delay
		if strings.HasPrefix(*failure.Reason, "RESOURCE:") {
			log.Debugf("Not enough resources to run migrations task for service %s. Sleep for %v before retrying", fullName, s.WaitDelay)
			time.Sleep(time.Duration(s.WaitDelay) * time.Second)
			s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
			return s
		}
	}
	if len(output.Tasks) == 0 {
		log.Errorf("No data about created db migrations task for service %s", fullName)
		return &ServiceFailureState{
			ReasonErr: errors.New("ecs_task_no_data"),
			context:   s.context,
		}
	}
	log.Debugf("DB migration were run for service: %s. Task arn: %s", fullName, *output.Tasks[0].TaskArn)
	s.context.Details.TaskArn = *output.Tasks[0].TaskArn

	n := s.Next
	n.SetContext(s.context)
	return n
}

type WaitTaskCompletedState struct {
	WaitDelay int
	context   *ServiceStateContext
	Next      ServiceState
}

func (s *WaitTaskCompletedState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *WaitTaskCompletedState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName
	log.Debugf("Checking is db migrations task completed for service %s. First sleep for %v", fullName, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	output, err := s.context.ECSClient.DescribeTasks(rCtx, &awsECS.DescribeTasksInput{
		Cluster: &s.context.Cluster,
		Tasks:   []string{s.context.Details.TaskArn},
	})
	if err != nil {
		log.Debug("errors occurred: ", err)
		return &ServiceFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	if len(output.Tasks) == 0 {
		log.Errorf("No data about created db migrations task for service %s", fullName)
		return &ServiceFailureState{
			ReasonErr: errors.New("ecs_task_no_data"),
			context:   s.context,
		}
	}
	if *output.Tasks[0].LastStatus != "STOPPED" {
		// retry current state
		s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
		return s
	}
	var containerInfo awsECSTypes.Container
	for _, container := range output.Tasks[0].Containers {
		if *container.Name == gConf.Infra.Services[s.context.ServiceKey].ContainerName {
			containerInfo = container
			break
		}
	}
	// it happens when no container was found
	if containerInfo.Name == nil {
		log.Errorf("There is no required container in db migrations task for service %s", fullName)
		return &ServiceFailureState{
			ReasonErr: errors.New("ecs_task_no_container"),
			context:   s.context,
		}
	}
	// happens when task failed to start
	if containerInfo.ExitCode == nil {
		log.Errorf("db migrations task failed for service %s, exit code: nil", fullName)
		return &ServiceFailureState{
			ReasonErr: errors.New("ecs_task_failed"),
			context:   s.context,
		}
	}
	if *containerInfo.ExitCode != 0 {
		log.Errorf("db migrations task failed for service %s, exit code: %d", fullName, *containerInfo.ExitCode)
		return &ServiceFailureState{
			ReasonErr: errors.New("ecs_task_failed"),
			context:   s.context,
		}
	}

	log.Debugf("db migrations task completed for service %s", fullName)
	n := s.Next
	n.SetContext(s.context)
	return n
}

type UpdateServiceState struct {
	context *ServiceStateContext
	Next    ServiceState
}

func (s *UpdateServiceState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *UpdateServiceState) UpdateState(ctx context.Context) DeployState {
	log.Debugf("Updating service to use new task definition revision: %s", s.context.Details.TaskDefRevision)
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	s.context.Details.InitialServiceUpdate = time.Now()
	_, err := s.context.ECSClient.UpdateService(rCtx, &awsECS.UpdateServiceInput{
		Cluster:        &s.context.Cluster,
		Service:        &fullName,
		TaskDefinition: &s.context.Details.TaskDefRevision,
	})
	if err != nil {
		log.Errorf("Errors occurred during updating service %s. Error: %s", fullName, err)
		return &ServiceFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	log.Debugf("Update of service has been initialized: %s", fullName)

	n := s.Next
	n.SetContext(s.context)
	return n
}

type ValidateServiceState struct {
	context   *ServiceStateContext
	WaitDelay int

	Next ServiceState
}

func (s *ValidateServiceState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *ValidateServiceState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName
	log.Debugf("Validating service %s state. First wait for %v", fullName, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	output, err := s.context.ECSClient.DescribeServices(rCtx, &awsECS.DescribeServicesInput{
		Cluster:  &s.context.Cluster,
		Services: []string{fullName},
	})
	if err != nil {
		log.Errorf("Errors occurred during describing service %s. Error: %s", fullName, err)
		return &ServiceFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	if len(output.Services) != 1 {
		msg := fmt.Sprintf("Fail to describe service %s. No data", fullName)
		log.Errorf(msg)
		return &ServiceFailureState{
			ReasonErr: errors.New(msg),
			context:   s.context,
		}
	}
	if *output.Services[0].ServiceName != fullName {
		msg := fmt.Sprintf("Get data for wrong service %s, not for %s", *output.Services[0].ServiceName, fullName)
		log.Errorf(msg)
		return &ServiceFailureState{
			ReasonErr: errors.New(msg),
			context:   s.context,
		}
	}

	srvEvents := output.Services[0].Events
	for i, event := range srvEvents {
		if s.context.Details.InitialServiceUpdate.After(*event.CreatedAt) {
			log.Debugf("There is no \"reached a steady state\" among last %d events for current update", i+1)
			// retry current state
			s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
			return s
		}

		if strings.Contains(*event.Message, "has reached a steady state") {
			log.Debugf("Received \"reached a steady state\" event for %s service", fullName)
			break
		}
	}

	n := s.Next
	n.SetContext(s.context)
	return n
}

type ServiceFailureState struct {
	context   *ServiceStateContext
	ReasonErr error
}

func (s *ServiceFailureState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *ServiceFailureState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for ServiceFailureState. Nothing to do")
	return nil
}

type ServiceSuccessState struct {
	context *ServiceStateContext
}

func (s *ServiceSuccessState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *ServiceSuccessState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for ServiceSuccessState. Nothing to do")
	return nil
}

type ServiceSkippedState struct {
	context *ServiceStateContext
}

func (s *ServiceSkippedState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *ServiceSkippedState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for ServiceSkippedState. Nothing to do")
	return nil
}

func calcDelay(currentDelay, minDelay int) int {
	delay := currentDelay / 2
	if delay < minDelay {
		delay = minDelay
	}
	return delay
}
