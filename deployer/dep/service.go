package dep

import (
	"context"
	"errors"
	"fmt"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"infra-tools/foundation/aws"
	"strconv"
	"strings"
	"time"
)

const (
	AWSDeploymentStatusPrimary = "PRIMARY"
)

// ServiceStateContext represents deployment data of microservice
type ServiceStateContext struct {
	details     ServiceStateDetails
	ECSClient   aws.EcsClient
	ServiceKey  string
	ServiceName string
	ServiceConf *config.ServiceConfig
	Cluster     string
}

type ServiceStateDetails struct {
	TaskDefRevision      string
	TaskArn              string
	InitialServiceUpdate time.Time
	DeploymentID         string
	MigrationSkipped     bool
}

// ServiceState represents microservice state
type ServiceState interface {
	DeployState
	GetContext() *ServiceStateContext
	SetContext(*ServiceStateContext)
	SetNext(ServiceState) ServiceState
}

type ServiceContextConstructor func(string, *config.ServiceConfig, string, aws.EcsClient) *DeployContext

// NewServiceContext builds a chain of states required to be executed for ms deployment
func NewServiceContext(serviceKey string, serviceConf *config.ServiceConfig, clusterName string, awsClient aws.EcsClient) *DeployContext {
	gConf := config.GetConfig()
	firstState := &RegisterTaskDefinitionState{}
	state := ServiceState(firstState)
	if gConf.Infra.Services[serviceKey].Migrations {
		state = state.
			SetNext(&RunDBMigrationsState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}).
			SetNext(&WaitDBMigrationState{WaitDelay: gConf.ECSStates.Validation.InitialDelay})
	}
	if gConf.Infra.Services[serviceKey].Forever {
		delay := gConf.ECSStates.Validation.InitialDelay
		if gConf.Infra.Services[serviceKey].Lb {
			delay = gConf.ECSStates.Validation.InitialDelayLb
		}
		state.
			SetNext(&UpdateServiceState{}).
			SetNext(&ValidateServiceState{WaitDelay: delay}).
			SetNext(&ServiceSuccessState{})
	}
	firstState.SetContext(&ServiceStateContext{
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
		State:     firstState,
		Status:    DeployStatusPending,
	}
}

// NewServiceMigrationContext builds a chain of states required to be executed for ms migration
func NewServiceMigrationContext(serviceKey string, serviceConf *config.ServiceConfig, clusterName string, awsClient aws.EcsClient) *DeployContext {
	gConf := config.GetConfig()
	state := &RunDBMigrationsState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}
	state.
		SetNext(&WaitDBMigrationState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}).
		SetNext(&ServiceSuccessState{})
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

type GenericServiceState struct {
	context *ServiceStateContext
	next    ServiceState
}

func (s *GenericServiceState) GetContext() *ServiceStateContext {
	return s.context
}

func (s *GenericServiceState) SetContext(c *ServiceStateContext) {
	s.context = c
}

func (s *GenericServiceState) ReturnNext() ServiceState {
	n := s.next
	n.SetContext(s.context)
	return n
}

func (s *GenericServiceState) SetNext(n ServiceState) ServiceState {
	s.next = n
	return s.next
}

func (s *GenericServiceState) ReturnFailure(e error) ServiceState {
	fs := &ServiceFailureState{ReasonErr: e}
	fs.SetContext(s.context)
	return fs
}

// ReturnDeviation function returns a state that then returns the original caller
// useful to deviate from the main execution route and then return back to it
/*
   ┌─────────┐            ┌─────────┐            ┌─────────┐
   │         │ ReturnNext │         │ ReturnNext │         │
   │ State A ├────────────► State B ├────────────► State C │
   │         │            │         │            │         │
   └─────────┘            └─┬────▲──┘            └─────────┘
                            │    │
             ReturnDeviation│    │ ReturnNext
                            │    │
                          ┌─▼────┴──┐
                          │         │
                          │ State X │
                          │         │
                          └─────────┘
*/
func ReturnDeviation(current, deviation ServiceState) ServiceState {
	deviation.SetContext(current.GetContext())
	deviation.SetNext(current)
	return deviation
}

type RegisterTaskDefinitionState struct {
	GenericServiceState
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
		var ecsClientErr *awsECSTypes.ClientException
		if errors.As(err, &ecsClientErr) && globalConf.Ecs.SkipMissingServices {
			log.Debugf("Task definition for service %s does not exist, skipping", fullName)
			ss := &ServiceSkippedState{}
			ss.SetContext(s.context)
			return ss
		}
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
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
		log.Errorf("Errors occurred during registering task definition for service %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
	}
	log.Debugf("Registered new revision for service: %s:%d", fullName, outputReg.TaskDefinition.Revision)

	tdRevision := fullName + ":" + strconv.FormatInt(int64(outputReg.TaskDefinition.Revision), 10)
	s.context.details.TaskDefRevision = tdRevision

	return s.ReturnNext()
}

type RunDBMigrationsState struct {
	GenericServiceState
	WaitDelay int
}

func (s *RunDBMigrationsState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName

	enabled, err := IsECSClusterEnabled(ctx, s.context.ECSClient, s.context.Cluster)
	if err != nil {
		log.Errorf("Errors occurred when getting status for cluster %s. Error: %s", s.context.Cluster, err)
		return s.ReturnFailure(err)
	}
	if !enabled {
		log.Debugf("Cluster %s is disabled, skipping migration step for service %s", s.context.Cluster, fullName)
		// set flag to skip migrations wait
		s.context.details.MigrationSkipped = true
		return s.ReturnNext()
	}

	migrateCmd := []string{"migrate"}
	if len(gConf.Infra.Services[s.context.ServiceKey].MigrateCmd) > 0 {
		migrateCmd = strings.Split(gConf.Infra.Services[s.context.ServiceKey].MigrateCmd, " ")
	}
	taskArn, err := LaunchECSTask(ctx, s.context.ECSClient, LaunchECSTaskData{
		s.context.Cluster, s.context.ServiceName, s.context.ServiceKey, migrateCmd, nil,
	})
	if err != nil {
		if errors.Is(err, ErrECSNoResources) {
			log.Debugf("Not enough resources to start migrations task for service %s. Sleep for %v before retrying", fullName, s.WaitDelay)
			time.Sleep(time.Duration(s.WaitDelay) * time.Second)
			s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
			return s
		}
		log.Errorf("Errors occurred during starting db migrations for service %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
	}
	log.Debugf("DB migration has been started %s. Task arn: %s", fullName, taskArn)
	s.context.details.TaskArn = taskArn
	return s.ReturnNext()
}

type WaitDBMigrationState struct {
	GenericServiceState
	WaitDelay int
}

func (s *WaitDBMigrationState) UpdateState(ctx context.Context) DeployState {
	// if migrations were skipped because cluster is disabled, skip wait as well
	if s.context.details.MigrationSkipped {
		return s.ReturnNext()
	}

	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName
	log.Debugf("Checking is db migrations task completed for service %s. First sleep for %v", fullName, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	completed, err := CheckECSTask(ctx, s.context.ECSClient, CheckECSTaskData{s.context.Cluster, s.context.ServiceKey, s.context.details.TaskArn})
	if err != nil {
		log.Errorf("Errors occurred during waiting db migrations for service %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
	}
	if !completed {
		// retry current state
		s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
		return s
	}
	log.Debugf("db migrations task completed for service %s", fullName)
	return s.ReturnNext()
}

type UpdateServiceState struct {
	GenericServiceState
}

func (s *UpdateServiceState) UpdateState(ctx context.Context) DeployState {
	log.Debugf("Updating service to use new task definition revision: %s", s.context.details.TaskDefRevision)
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + s.context.ServiceName

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	s.context.details.InitialServiceUpdate = time.Now()
	out, err := s.context.ECSClient.UpdateService(rCtx, &awsECS.UpdateServiceInput{
		Cluster:            &s.context.Cluster,
		Service:            &fullName,
		TaskDefinition:     &s.context.details.TaskDefRevision,
		ForceNewDeployment: true,
	})
	if err != nil {
		log.Errorf("Errors occurred during updating service %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
	}
	newDeployment, err := findNewDeployment(s.context.details.InitialServiceUpdate, out.Service.Deployments)
	if err != nil {
		return s.ReturnFailure(err)
	}
	s.context.details.DeploymentID = *newDeployment.Id
	log.Debugf("Update of service has been initialized: %s", fullName)
	return s.ReturnNext()
}

type ValidateServiceState struct {
	GenericServiceState
	WaitDelay int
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
		return s.ReturnFailure(err)
	}
	if len(output.Services) != 1 {
		msg := fmt.Sprintf("Fail to describe service %s. No data", fullName)
		log.Errorf(msg)
		return s.ReturnFailure(errors.New(msg))
	}
	if *output.Services[0].ServiceName != fullName {
		msg := fmt.Sprintf("Get data for wrong service %s, not for %s", *output.Services[0].ServiceName, fullName)
		log.Errorf(msg)
		return s.ReturnFailure(errors.New(msg))
	}

	foundDeployment := false
	srvDeployments := output.Services[0].Deployments
	for _, dep := range srvDeployments {
		if *dep.Id == s.context.details.DeploymentID {
			switch dep.RolloutState {
			case awsECSTypes.DeploymentRolloutStateCompleted:
				// success exit condition, returns next state (should be ServiceSuccessState)
				// if saved deployment exists and is in "completed" state
				log.Debugf("Deployment completed with reason \"%s\"", *dep.RolloutStateReason)
				return s.ReturnNext()
			case awsECSTypes.DeploymentRolloutStateFailed:
				// if deployment exists but is in failed state then we exit with failure
				log.Errorf("Deployment failed with reason \"%s\"", *dep.RolloutStateReason)
				return s.ReturnFailure(errors.New(*dep.RolloutStateReason))
			default:
				log.Debugf("Deployment rollout in %s state", dep.RolloutState)
			}
			foundDeployment = true
			break
		}
	}
	if !foundDeployment {
		log.Errorf("Didn't find deployment with ID %s, assuming failed", s.context.details.DeploymentID)
		return s.ReturnFailure(errors.New("didn't find deployment in list of deployments"))
	}

	srvEvents := output.Services[0].Events
	for i, event := range srvEvents {
		// if latest deployment produced 0 events then we want to also check the latest event because AWS ECS does not
		// repeat events
		// https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-event-messages.html
		if s.context.details.InitialServiceUpdate.After(*event.CreatedAt) && i != 0 {
			break
		}

		if strings.Contains(*event.Message, "was unable to place a task because no container instance met all of its requirements") {
			// retry exit condition, retries deployment by deviating to UpdateServiceState
			// triggers if deployment exists and is in progress, but there are not enough resources
			// on container instances
			log.Debugf("Service %s was unable to place a task, restarting deployment", fullName)
			return ReturnDeviation(s, &UpdateServiceState{})
		}
	}

	// wait exit condition, if success/failure was not determined yet, then we need to wait longer
	// means that deployments exists but is in progress and there are enough resources on container instances
	// `return s` in this context means that this method will just be called again with the same state
	s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
	return s
}

type ServiceFailureState struct {
	GenericServiceState
	ReasonErr error
}

func (s *ServiceFailureState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for ServiceFailureState. Nothing to do")
	return nil
}

type ServiceSuccessState struct {
	GenericServiceState
}

func (s *ServiceSuccessState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for ServiceSuccessState. Nothing to do")
	return nil
}

type ServiceSkippedState struct {
	GenericServiceState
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

func findNewDeployment(updatedAt time.Time, deployments []awsECSTypes.Deployment) (*awsECSTypes.Deployment, error) {
	for _, deployment := range deployments {
		// deployment that was just created should be Primary and
		// created after timestamp that was taken right before the api call
		if *deployment.Status == AWSDeploymentStatusPrimary && deployment.CreatedAt.After(updatedAt) {
			return &deployment, nil
		}
	}
	log.Errorf("Failed to find newly created deployment")
	return nil, errors.New("failed to find newly created deployment")
}
