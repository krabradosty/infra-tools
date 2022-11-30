package dep

import (
	"context"
	"errors"
	awsCodeBuild "github.com/aws/aws-sdk-go-v2/service/codebuild"
	awsCodeBuildTypes "github.com/aws/aws-sdk-go-v2/service/codebuild/types"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"infra-tools/foundation/aws"
	"time"
)

// Deployment data of chaincode
type ChainStateContext struct {
	ChainKey        string
	ChainName       string
	ChainConf       *config.ChainConfig
	Cluster         string
	CodeBuildClient *awsCodeBuild.Client
	ECSClient       aws.EcsClient
	details         ChainStateDetails
}

type ChainStateDetails struct {
	buildID          string
	taskArn          string
	migrationSkipped bool
}

type ChainState interface {
	DeployState
	SetContext(*ChainStateContext)
	SetNext(ChainState) ChainState
}

type ChainContextConstructor func(string, *config.ChainConfig, string, aws.EcsClient, *awsCodeBuild.Client) *DeployContext

// NewChainContext builds a chain of states required to be executed for chaincode deployment
func NewChainContext(chainKey string, chainConf *config.ChainConfig, clusterName string, ecsClient aws.EcsClient, cbClient *awsCodeBuild.Client) *DeployContext {
	gConf := config.GetConfig()
	state := &RunBuildState{}
	state.
		SetNext(&WaitBuildState{WaitDelay: gConf.ChainStates.Validation.InitialDelay}).
		SetNext(&RunCCMigrationState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}).
		SetNext(&WaitCCMigrationState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}).
		SetNext(&ChainSuccessState{})
	state.SetContext(&ChainStateContext{
		ChainKey:        chainKey,
		ChainName:       gConf.Infra.Chaincodes[chainKey].Name,
		ChainConf:       chainConf,
		Cluster:         clusterName,
		CodeBuildClient: cbClient,
		ECSClient:       ecsClient,
	})
	return &DeployContext{
		Cluster:   clusterName,
		Name:      gConf.Infra.Chaincodes[chainKey].Name,
		ConfigKey: chainKey,
		State:     state,
		Status:    DeployStatusPending,
	}
}

// NewChainMigrationContext builds a chain of states required to be executed for chaincode migration
func NewChainMigrationContext(chainKey string, chainConf *config.ChainConfig, clusterName string, ecsClient aws.EcsClient, cbClient *awsCodeBuild.Client) *DeployContext {
	gConf := config.GetConfig()
	state := &RunCCMigrationState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}
	state.
		SetNext(&WaitCCMigrationState{WaitDelay: gConf.ECSStates.Validation.InitialDelay}).
		SetNext(&ChainSuccessState{})
	state.SetContext(&ChainStateContext{
		ChainKey:        chainKey,
		ChainName:       gConf.Infra.Chaincodes[chainKey].Name,
		ChainConf:       chainConf,
		Cluster:         clusterName,
		CodeBuildClient: cbClient,
		ECSClient:       ecsClient,
	})
	return &DeployContext{
		Cluster:   clusterName,
		Name:      gConf.Infra.Chaincodes[chainKey].Name,
		ConfigKey: chainKey,
		State:     state,
		Status:    DeployStatusPending,
	}
}

type GenericChainState struct {
	context *ChainStateContext
	next    ChainState
}

func (s *GenericChainState) SetContext(c *ChainStateContext) {
	s.context = c
}

func (s *GenericChainState) ReturnNext() ChainState {
	n := s.next
	n.SetContext(s.context)
	return n
}

func (s *GenericChainState) SetNext(n ChainState) ChainState {
	s.next = n
	return s.next
}

func (s *GenericChainState) ReturnFailure(e error) ChainState {
	fs := &ChainFailureState{ReasonErr: e}
	fs.SetContext(s.context)
	return fs
}

// Represents chaincode state
type RunBuildState struct {
	GenericChainState
}

func (s *RunBuildState) UpdateState(ctx context.Context) DeployState {
	log.Debugf("Execution of RunBuildState for chaincode %s of cluster %s", s.context.ChainKey, s.context.Cluster)
	gConf := config.GetConfig()

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()

	ccConfigKey := "CHAINCODE_CONFIG_KEY"
	ccName := "CHAINCODE_NAME"
	ccFabricID := "CHAINCODE_FABRIC_ID"
	ccVersion := "CHAINCODE_VERSION"
	ccTag := "CHAINCODE_FABRIC_TAG"

	ccTagValue := s.context.ChainConf.Version
	if s.context.ChainConf.DeployTag != "" {
		ccTagValue = s.context.ChainConf.DeployTag
	}
	ccFullName := gConf.Infra.Clusters[s.context.Cluster].ChainPrefix + s.context.ChainName
	envVars := []awsCodeBuildTypes.EnvironmentVariable{
		{Type: "PLAINTEXT", Name: &ccConfigKey, Value: &gConf.Infra.Clusters[s.context.Cluster].ChainConfigName},
		{Type: "PLAINTEXT", Name: &ccName, Value: &gConf.Infra.Chaincodes[s.context.ChainKey].RepoName},
		{Type: "PLAINTEXT", Name: &ccFabricID, Value: &ccFullName},
		{Type: "PLAINTEXT", Name: &ccVersion, Value: &s.context.ChainConf.Version},
		{Type: "PLAINTEXT", Name: &ccTag, Value: &ccTagValue},
	}
	out, err := s.context.CodeBuildClient.StartBuild(rCtx, &awsCodeBuild.StartBuildInput{
		ProjectName:                  &gConf.Infra.Clusters[s.context.Cluster].ChainCodebuildName,
		EnvironmentVariablesOverride: envVars,
	})
	if err != nil {
		log.Errorf("Errors occurred during starting codebuild for chaincode %s of cluster %s. Error: %v", s.context.ChainName, s.context.Cluster, err)
		return s.ReturnFailure(err)
	}
	s.context.details.buildID = *out.Build.Id
	log.Debugf("Codebuild for chaincode %s of cluster %s has been started", s.context.ChainName, s.context.Cluster)
	return s.ReturnNext()
}

type WaitBuildState struct {
	GenericChainState
	WaitDelay int
}

func (s *WaitBuildState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	log.Debugf("Checking build for chaincode %s of cluster %s. First sleep for %v", s.context.ChainName, s.context.Cluster, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()

	out, err := s.context.CodeBuildClient.BatchGetBuilds(rCtx, &awsCodeBuild.BatchGetBuildsInput{Ids: []string{s.context.details.buildID}})
	if err != nil {
		log.Errorf("Errors occurred during getting codebuild status for chaincode %s of cluster %s. Error: %v", s.context.ChainName, s.context.Cluster, err)
		return s.ReturnFailure(err)
	}
	if out.Builds == nil || len(out.Builds) != 1 {
		log.Errorf("Fail to get codebuild status for chaincode %s of cluster %s", s.context.ChainName, s.context.Cluster)
		return s.ReturnFailure(errors.New("fail get codebuild status"))
	}

	if !out.Builds[0].BuildComplete {
		s.WaitDelay = calcDelay(s.WaitDelay, gConf.ChainStates.Validation.MinDelay)
		return s
	}

	if out.Builds[0].BuildStatus != awsCodeBuildTypes.StatusTypeSucceeded {
		log.Errorf("Execution of codebuild for chaincode %s of cluster %s finished with status: %s", s.context.ChainName, s.context.Cluster, string(out.Builds[0].BuildStatus))
		return s.ReturnFailure(errors.New("failed codebuild"))
	}

	log.Debugf("Execution of codebuild for chaincode %s of cluster %s succeeded", s.context.ChainName, s.context.Cluster)
	return s.ReturnNext()
}

type RunCCMigrationState struct {
	GenericChainState
	WaitDelay int
}

func (s *RunCCMigrationState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	service := "task"
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + service

	enabled, err := IsECSClusterEnabled(ctx, s.context.ECSClient, s.context.Cluster)
	if err != nil {
		log.Errorf("Errors occurred when getting status for cluster %s. Error: %s", s.context.Cluster, err)
		return s.ReturnFailure(err)
	}
	if !enabled {
		log.Debugf("Cluster %s is disabled, skipping migration step for chaincode %s", s.context.Cluster, s.context.ChainName)
		// set flag to skip migrations wait
		s.context.details.migrationSkipped = true
		return s.ReturnNext()
	}

	envN := "JOB_TASK_ID"
	envV := "MIGRATION"
	envs := []awsECSTypes.KeyValuePair{{Name: &envN, Value: &envV}}
	taskArn, err := LaunchECSTask(ctx, s.context.ECSClient, LaunchECSTaskData{
		s.context.Cluster, service, service, nil, envs,
	})
	if err != nil {
		if errors.Is(err, ErrECSNoResources) {
			log.Debugf("Not enough resources to start chaincode migrations %s. Sleep for %v before retrying", fullName, s.WaitDelay)
			time.Sleep(time.Duration(s.WaitDelay) * time.Second)
			s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
			return s
		}
		log.Errorf("Errors occurred during starting chaincode migrations %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
	}
	log.Debugf("Chaincode migration has been started %s. Task arn: %s", fullName, taskArn)
	s.context.details.taskArn = taskArn
	return s.ReturnNext()
}

type WaitCCMigrationState struct {
	GenericChainState
	WaitDelay int
}

func (s *WaitCCMigrationState) UpdateState(ctx context.Context) DeployState {
	// if migrations were skipped because cluster is disabled, skip wait as well
	if s.context.details.migrationSkipped {
		return s.ReturnNext()
	}

	gConf := config.GetConfig()
	service := "task"
	fullName := gConf.Infra.Clusters[s.context.Cluster].ServicesPrefix + service
	log.Debugf("Checking is chaincode migrations completed %s. First sleep for %v", fullName, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	completed, err := CheckECSTask(ctx, s.context.ECSClient, CheckECSTaskData{s.context.Cluster, service, s.context.details.taskArn})
	if err != nil {
		log.Errorf("Errors occurred during waiting chaincode migrations %s. Error: %s", fullName, err)
		return s.ReturnFailure(err)
	}
	if !completed {
		// retry current state
		s.WaitDelay = calcDelay(s.WaitDelay, gConf.ECSStates.Validation.MinDelay)
		return s
	}
	log.Debugf("Chaincode migrations task completed %s", fullName)
	return s.ReturnNext()
}

type ChainFailureState struct {
	GenericChainState
	ReasonErr error
}

func (s *ChainFailureState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for FailureState. Nothing to do")
	return nil
}

type ChainSuccessState struct {
	GenericChainState
}

func (s *ChainSuccessState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for SuccessState. Nothing to do")
	return nil
}
