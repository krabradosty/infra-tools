package dep

import (
	"context"
	"errors"
	"github.com/Optherium/ecs-deployer/deployer/config"
	awsCodeBuild "github.com/aws/aws-sdk-go-v2/service/codebuild"
	awsCodeBuildTypes "github.com/aws/aws-sdk-go-v2/service/codebuild/types"

	log "github.com/sirupsen/logrus"
	"time"
)

// Deployment data of chaincode
type ChainStateContext struct {
	ChainKey        string
	ChainName       string
	ChainConf       *config.ChainConfig
	Cluster         string
	CodeBuildClient *awsCodeBuild.Client
	buildID         string
}

type ChainState interface {
	DeployState
	SetContext(*ChainStateContext)
}

// Builds a chain of states required to be executed for chaincode deployment
func NewChainContext(chainKey string, chainConf *config.ChainConfig, clusterName string, cbClient *awsCodeBuild.Client) *DeployContext {
	gConf := config.GetConfig()
	state := &RunBuildState{Next: &WaitBuildState{Next: &ChainSuccessState{}, WaitDelay: gConf.ChainStates.Validation.InitialDelay}}
	state.SetContext(&ChainStateContext{
		ChainKey:        chainKey,
		ChainName:       gConf.Infra.Chaincodes[chainKey].Name,
		ChainConf:       chainConf,
		Cluster:         clusterName,
		CodeBuildClient: cbClient,
	})
	return &DeployContext{
		Cluster:   clusterName,
		Name:      gConf.Infra.Chaincodes[chainKey].Name,
		ConfigKey: chainKey,
		State:     state,
		Status:    DeployStatusPending,
	}
}

// Represents chaincode state
type RunBuildState struct {
	context *ChainStateContext
	Next    ChainState
}

func (s *RunBuildState) SetContext(c *ChainStateContext) {
	s.context = c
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
		return &ChainFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	s.context.buildID = *out.Build.Id
	log.Debugf("Codebuild for chaincode %s of cluster %s has been started", s.context.ChainName, s.context.Cluster)

	n := s.Next
	n.SetContext(s.context)
	return n
}

type WaitBuildState struct {
	WaitDelay int
	context   *ChainStateContext
	Next      ChainState
}

func (s *WaitBuildState) SetContext(c *ChainStateContext) {
	s.context = c
}

func (s *WaitBuildState) UpdateState(ctx context.Context) DeployState {
	gConf := config.GetConfig()
	log.Debugf("Checking build for chaincode %s of cluster %s. First sleep for %v", s.context.ChainName, s.context.Cluster, s.WaitDelay)
	time.Sleep(time.Duration(s.WaitDelay) * time.Second)

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()

	out, err := s.context.CodeBuildClient.BatchGetBuilds(rCtx, &awsCodeBuild.BatchGetBuildsInput{Ids: []string{s.context.buildID}})
	if err != nil {
		log.Errorf("Errors occurred during getting codebuild status for chaincode %s of cluster %s. Error: %v", s.context.ChainName, s.context.Cluster, err)
		return &ChainFailureState{
			ReasonErr: err,
			context:   s.context,
		}
	}
	if out.Builds == nil || len(out.Builds) != 1 {
		log.Errorf("Fail to get codebuild status for chaincode %s of cluster %s", s.context.ChainName, s.context.Cluster)
		return &ChainFailureState{
			ReasonErr: errors.New("fail_get_codebuild_status"),
			context:   s.context,
		}
	}

	if !out.Builds[0].BuildComplete {
		delay := s.WaitDelay / 2
		if delay < gConf.ChainStates.Validation.MinDelay {
			delay = gConf.ECSStates.Validation.MinDelay
		}
		s.WaitDelay = delay
		return s
	}

	if out.Builds[0].BuildStatus != awsCodeBuildTypes.StatusTypeSucceeded {
		log.Errorf("Execution of codebuild for chaincode %s of cluster %s finished with status: %s", s.context.ChainName, s.context.Cluster, string(out.Builds[0].BuildStatus))
		return &ChainFailureState{
			ReasonErr: errors.New("failed_codebuild"),
			context:   s.context,
		}
	}

	log.Debugf("Execution of codebuild for chaincode %s of cluster %s succeeded", s.context.ChainName, s.context.Cluster)
	n := s.Next
	n.SetContext(s.context)
	return n
}

type ChainFailureState struct {
	context   *ChainStateContext
	ReasonErr error
}

func (s *ChainFailureState) SetContext(c *ChainStateContext) {
	s.context = c
}

func (s *ChainFailureState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for FailureState. Nothing to do")
	return nil
}

type ChainSuccessState struct {
	context *ChainStateContext
}

func (s *ChainSuccessState) SetContext(c *ChainStateContext) {
	s.context = c
}

func (s *ChainSuccessState) UpdateState(context.Context) DeployState {
	log.Debugf("Invoked UpdateState for SuccessState. Nothing to do")
	return nil
}
