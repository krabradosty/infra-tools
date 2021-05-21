package dep

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Optherium/ecs-deployer/config"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsSSM "github.com/aws/aws-sdk-go-v2/service/ssm"
	log "github.com/sirupsen/logrus"
	"sync"
	"time"
)

type ClusterDeployment struct {
	Name        string
	Deployments map[string]*DeploymentContext
	Status      ClusterDeploymentStatus
	awsConf     *aws.Config
}

type DeploymentContext struct {
	Name    string
	Cluster string
	State   DeploymentState
	Status  DeploymentStatus
}

type DeploymentState interface {
	UpdateState(context.Context) DeploymentState
}

type ClusterDeploymentStatus string

const (
	ClusterDeploymentStatusPending    ClusterDeploymentStatus = "Pending"
	ClusterDeploymentStatusInProgress                         = "InProgress"
	ClusterDeploymentStatusSuccess                            = "Done"
	ClusterDeploymentStatusFailure                            = "Failure"
)

type DeploymentStatus string

const (
	DeploymentStatusPending    DeploymentStatus = "Pending"
	DeploymentStatusInProgress                  = "InProgress"
	DeploymentStatusSuccess                     = "Done"
	DeploymentStatusFailure                     = "Failure"
)

func NewClusterDeployment(ctx context.Context, name string) (*ClusterDeployment, error) {
	clDepl := &ClusterDeployment{
		Name:        name,
		Deployments: make(map[string]*DeploymentContext),
		Status:      ClusterDeploymentStatusPending,
	}

	conf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(conf.HttpRequestTimeout)*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, err
	}
	clDepl.awsConf = &awsConf

	ecsClient := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = conf.Region
		// Note: standard retry is configured by default
	})
	clusterData, ok := conf.Clusters[name]
	if !ok {
		return nil, errors.New("no_cluster")
	}
	for srvName := range clusterData.Services {
		clDepl.Deployments[srvName] = NewECSContext(srvName, name, ecsClient)
	}
	//TODO chaincode Contextes go here to deployment
	return clDepl, nil
}

func (c *ClusterDeployment) Deploy(ctx context.Context) {
	var clusterWg sync.WaitGroup
	gConf := config.GetConfig()
	for _, dep := range c.Deployments {
		clusterWg.Add(1)
		go func(d *DeploymentContext) {
			c, cancel := context.WithTimeout(ctx, time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
			defer cancel()
			d.Execute(c)
			clusterWg.Done()
		}(dep)
	}
	c.Status = ClusterDeploymentStatusInProgress
	clusterWg.Wait()

	err := c.updateSrvVersionsConfig(ctx)
	if err != nil {
		log.Errorln("fail to update services versions config: ", err)
		c.Status = ClusterDeploymentStatusFailure
	} else {
		c.Status = ClusterDeploymentStatusSuccess
	}
}

func (c *ClusterDeployment) updateSrvVersionsConfig(ctx context.Context) error {
	globalConfig := config.GetConfig()
	ssmClient := awsSSM.NewFromConfig(*c.awsConf, func(options *awsSSM.Options) {
		options.Region = globalConfig.Region
		// Note: standard retry is configured by default
	})
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(globalConfig.HttpRequestTimeout)*time.Second)
	defer cancel()

	out, err := ssmClient.GetParameter(rCtx, &awsSSM.GetParameterInput{
		Name: &globalConfig.Infra.Clusters[c.Name].SrvVersionsKey,
	})
	if err != nil {
		return err
	}
	versions := make(map[string]string)
	err = json.Unmarshal([]byte(*out.Parameter.Value), &versions)
	if err != nil {
		return err
	}

	for _, dep := range c.Deployments {
		if dep.GetStatus() == DeploymentStatusSuccess {
			imageName := globalConfig.Infra.Services[dep.GetName()].ImageName
			newVersion := globalConfig.Clusters[c.Name].Services[dep.GetName()].ImageTag
			versions[imageName] = newVersion
		}
	}
	b, err := json.Marshal(versions)
	if err != nil {
		return err
	}
	updatedVersions := string(b)

	rCtx, cancel = context.WithTimeout(ctx, time.Duration(globalConfig.HttpRequestTimeout)*time.Second)
	defer cancel()
	_, err = ssmClient.PutParameter(rCtx, &awsSSM.PutParameterInput{
		Name:      &globalConfig.Infra.Clusters[c.Name].SrvVersionsKey,
		Value:     &updatedVersions,
		Overwrite: true,
	})
	if err != nil {
		return err
	}

	return nil
}

func (dc *DeploymentContext) GetName() string {
	return dc.Name
}

func (dc *DeploymentContext) GetStatus() DeploymentStatus {
	return dc.Status
}

func (dc *DeploymentContext) Execute(ctx context.Context) {
	log.Debugf("Started execution for deployment %s of cluster %s", dc.Name, dc.Cluster)
	done := make(chan struct{})
	go execute(ctx, dc, done)

	select {
	case <-done:
		log.Debugf("Completed execution for deployment %s of cluster %s", dc.Name, dc.Cluster)
		break
	case <-ctx.Done():
		log.Errorf("Timeout of execution for deploment %s of cluster %s: %v", dc.Name, dc.Cluster, ctx.Err())
		dc.Status = DeploymentStatusFailure
		break
	}
	return
}

func execute(ctx context.Context, sc *DeploymentContext, done chan struct{}) {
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
			sc.State = sc.State.UpdateState(ctx)
			break
		}

	}
	close(done)
}
