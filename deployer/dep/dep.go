package dep

import (
	"context"
	"encoding/json"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsCodeBuild "github.com/aws/aws-sdk-go-v2/service/codebuild"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsSSM "github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"sync"
	"time"
)

// ClusterDeploy allows to perform microservice and chaincode deployments for one ECS cluster
type ClusterDeploy struct {
	Name           string
	Region         string
	ServiceDeploys map[string]*DeployContext
	ChainDeploys   map[string]*DeployContext
	Status         ClusterDeployStatus
	awsConf        *aws.Config
}

// DeployContext stores the current state of one deployment unit
type DeployContext struct {
	Name      string
	ConfigKey string
	Cluster   string
	State     DeployState
	Status    DeployStatus
}

// DeployState represents deployment state of one unit. It's used to move from one state to another in "state chain"
type DeployState interface {
	UpdateState(context.Context) DeployState
}

type ClusterDeployStatus string

const (
	ClusterDeployStatusPending    ClusterDeployStatus = "Pending"
	ClusterDeployStatusInProgress ClusterDeployStatus = "InProgress"
	ClusterDeployStatusSuccess    ClusterDeployStatus = "Done"
	ClusterDeployStatusFailure    ClusterDeployStatus = "Failure"
)

type DeployStatus string

const (
	DeployStatusPending    DeployStatus = "Pending"
	DeployStatusInProgress DeployStatus = "InProgress"
	DeployStatusSuccess    DeployStatus = "Done"
	DeployStatusSkipped    DeployStatus = "Skipped"
	DeployStatusFailure    DeployStatus = "Failure"
)

const MaxParallelServiceDeployments = 5
const ParallelServiceDeploymentsBackoff = 2 * time.Second

func newClusterDeploy(
	ctx context.Context, name, region string,
	services map[string]*config.ServiceConfig, chaincodes map[string]*config.ChainConfig,
	serviceContextFunc ServiceContextConstructor, chainContextFunc ChainContextConstructor,
) (*ClusterDeploy, error) {
	clDep := &ClusterDeploy{
		Name:           name,
		Region:         region,
		ServiceDeploys: make(map[string]*DeployContext),
		ChainDeploys:   make(map[string]*DeployContext),
		Status:         ClusterDeployStatusPending,
	}

	conf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(conf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx, awsConfig.WithRetryer(func() aws.Retryer {
		adaptive := retry.NewAdaptiveMode(func(ao *retry.AdaptiveModeOptions) {
			ao.StandardOptions = append(ao.StandardOptions, func(so *retry.StandardOptions) {
				so.MaxAttempts = 20
			})
		})
		return adaptive
	}))
	if err != nil {
		return nil, err
	}

	clDep.awsConf = &awsConf

	ecsClient := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = region
	})

	codeBuildClient := awsCodeBuild.NewFromConfig(awsConf, func(options *awsCodeBuild.Options) {
		options.Region = region
	})

	enabled, err := IsECSClusterEnabled(ctx, ecsClient, name)
	if err != nil {
		return nil, errors.Wrapf(err, "got error when getting status for cluster %s", name)
	} else if !enabled {
		log.Debugf("Cluster %s is disabled, will not run migrations there", name)
	}

	for srvName, srvConf := range services {
		clDep.ServiceDeploys[srvName] = serviceContextFunc(srvName, srvConf, name, ecsClient, enabled)
	}
	for chainName, ccConf := range chaincodes {
		clDep.ChainDeploys[chainName] = chainContextFunc(chainName, ccConf, name, ecsClient, codeBuildClient, enabled)
	}

	return clDep, nil
}

func NewClusterDeploy(
	ctx context.Context, name, region string,
	services map[string]*config.ServiceConfig, chaincodes map[string]*config.ChainConfig,
) (*ClusterDeploy, error) {
	return newClusterDeploy(ctx, name, region, services, chaincodes, NewServiceContext, NewChainContext)
}

func NewClusterMigrations(
	ctx context.Context, name, region string,
	services map[string]*config.ServiceConfig, chaincodes map[string]*config.ChainConfig,
) (*ClusterDeploy, error) {
	return newClusterDeploy(ctx, name, region, services, chaincodes, NewServiceMigrationContext, NewChainMigrationContext)
}

func (c *ClusterDeploy) Deploy(ctx context.Context, ecsLimiter *ECSConcurrencyLimiter) {
	var clusterWg sync.WaitGroup
	gConf := config.GetConfig()

	counter := 1
	for _, dep := range c.ServiceDeploys {
		clusterWg.Add(1)
		// Sleep between groups of parallel deployments to introduce delay between concurrent tasks.
		// Delay is another solution (others: ECSConcurrencyLimiter and AWS SDK retryer) to avoid throttling from ECS API
		if counter%MaxParallelServiceDeployments == 0 {
			time.Sleep(ParallelServiceDeploymentsBackoff)
		}
		go func(d *DeployContext) {
			c, cancel := context.WithTimeout(ctx, time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
			defer cancel()
			d.Execute(c, ecsLimiter)
			clusterWg.Done()
		}(dep)
		counter = counter + 1
	}

	for _, dep := range c.ChainDeploys {
		clusterWg.Add(1)
		go func(d *DeployContext) {
			c, cancel := context.WithTimeout(ctx, time.Duration(gConf.ChainStates.UpdateTimeout)*time.Second)
			defer cancel()
			d.Execute(c, ecsLimiter)
			clusterWg.Done()
		}(dep)
	}

	c.Status = ClusterDeployStatusInProgress
	clusterWg.Wait()

	err := c.updateDeploymentVersionsConfig(ctx)
	if err != nil {
		log.Errorln("fail to update deployment versions config: ", err)
		c.Status = ClusterDeployStatusFailure
	} else {
		c.Status = ClusterDeployStatusSuccess
	}
}

func (c *ClusterDeploy) updateDeploymentVersionsConfig(ctx context.Context) error {
	globalConfig := config.GetConfig()
	region := globalConfig.Region
	if globalConfig.Infra.Clusters[c.Name].Region != "" {
		region = globalConfig.Infra.Clusters[c.Name].Region
	}
	versionsKey := globalConfig.Infra.Clusters[c.Name].ClusterVersionsKey
	// if ClusterVersionsKey parameter is omitted than do nothing
	if len(versionsKey) == 0 {
		return nil
	}

	versions, err := GetClusterMsVersion(ctx, versionsKey, region, globalConfig.HTTPRequestTimeout)
	if err != nil {
		return err
	}

	for _, dep := range c.ServiceDeploys {
		if dep.GetStatus() == DeployStatusSuccess {
			newVersion := globalConfig.Ecs.Services[dep.GetConfigKey()].ImageTag // Name is in Upper Case here
			versions[dep.GetName()] = newVersion
		}
	}

	for _, dep := range c.ChainDeploys {
		if dep.GetStatus() == DeployStatusSuccess {
			newVersion := globalConfig.Ecs.Chaincodes[dep.GetConfigKey()].Version
			versions[dep.GetName()] = newVersion
		}
	}

	return storeClusterMsVersion(ctx, versions, versionsKey, region, globalConfig.HTTPRequestTimeout)
}

func (dc *DeployContext) GetName() string {
	return dc.Name
}

func (dc *DeployContext) GetConfigKey() string {
	return dc.ConfigKey
}

func (dc *DeployContext) GetStatus() DeployStatus {
	return dc.Status
}

func (dc *DeployContext) Execute(ctx context.Context, ecsLimiter *ECSConcurrencyLimiter) {
	log.Debugf("Started execution for deployment %s of cluster %s", dc.Name, dc.Cluster)
	done := make(chan struct{})
	go execute(ctx, dc, done, ecsLimiter)

	select {
	case <-done:
		log.Debugf("Completed execution for deployment %s of cluster %s", dc.Name, dc.Cluster)
	case <-ctx.Done():
		log.Errorf("Timeout of execution for deploment %s of cluster %s: %v", dc.Name, dc.Cluster, ctx.Err())
		dc.Status = DeployStatusFailure
	}
}

func execute(ctx context.Context, sc *DeployContext, done chan struct{}, ecsLimiter *ECSConcurrencyLimiter) {
	sc.Status = DeployStatusInProgress
UpdateStateLoop:
	for {
		switch scv := sc.State.(type) {
		case *ServiceSuccessState:
			log.Debug("Service in success state. Terminating.")
			sc.Status = DeployStatusSuccess
			break UpdateStateLoop
		case *ChainSuccessState:
			log.Debug("Chaincode in success state. Terminating.")
			sc.Status = DeployStatusSuccess
			break UpdateStateLoop
		case *ServiceSkippedState:
			log.Debug("Service in skipped state. Terminating.")
			sc.Status = DeployStatusSkipped
			break UpdateStateLoop
		case *ChainSkippedState:
			log.Debug("Chaincode in skipped state. Terminating.")
			sc.Status = DeployStatusSkipped
			break UpdateStateLoop
		case *ServiceFailureState:
			log.Debug("Service in failure state. Terminating. Reason: ", scv.ReasonErr)
			sc.Status = DeployStatusFailure
			break UpdateStateLoop
		case *ChainFailureState:
			log.Debug("Chaincode in failure state. Terminating. Reason: ", scv.ReasonErr)
			sc.Status = DeployStatusFailure
			break UpdateStateLoop
		case *RegisterTaskDefinitionState:
			ecsLimiter.Request()
			sc.State = sc.State.UpdateState(ctx)
			ecsLimiter.Done()
		default:
			sc.State = sc.State.UpdateState(ctx)
		}
	}
	close(done)
}

func GetClusterMsVersion(ctx context.Context, versionsKey, region string, httpTimeout int) (map[string]string, error) {
	ssmClient, err := initAwsSsmClient(ctx, region)
	if err != nil {
		return nil, err
	}
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(httpTimeout)*time.Second)
	defer cancel()

	out, err := ssmClient.GetParameter(rCtx, &awsSSM.GetParameterInput{
		Name: &versionsKey,
	})
	if err != nil {
		return nil, err
	}
	versions := make(map[string]string)
	err = json.Unmarshal([]byte(*out.Parameter.Value), &versions)
	if err != nil {
		return nil, err
	}
	return versions, nil
}

func storeClusterMsVersion(ctx context.Context, versions map[string]string, versionsKey, region string, httpTimeout int) error {
	b, err := json.MarshalIndent(versions, "", "\t")
	if err != nil {
		return err
	}
	updatedVersions := string(b)

	ssmClient, err := initAwsSsmClient(ctx, region)
	if err != nil {
		return err
	}
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(httpTimeout)*time.Second)
	defer cancel()
	overwrite := true
	_, err = ssmClient.PutParameter(rCtx, &awsSSM.PutParameterInput{
		Name:      &versionsKey,
		Value:     &updatedVersions,
		Overwrite: &overwrite,
	})
	if err != nil {
		return err
	}

	return nil
}

func initAwsSsmClient(ctx context.Context, region string) (*awsSSM.Client, error) {
	awsConf, err := awsConfig.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	return awsSSM.NewFromConfig(awsConf, func(options *awsSSM.Options) {
		options.Region = region
		// Note: standard retry is configured by default
	}), nil
}
