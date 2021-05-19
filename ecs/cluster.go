package ecs

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Optherium/ecs-deployer/config"
	"github.com/Optherium/ecs-deployer/ecs/deployment"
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
	Deployments map[string]deployment.Deployment
	Status      ClusterDeploymentStatus
	awsConf     *aws.Config
}

type ClusterDeploymentStatus string

const (
	ClusterDeploymentStatusPending    ClusterDeploymentStatus = "Pending"
	ClusterDeploymentStatusInProgress                         = "InProgress"
	ClusterDeploymentStatusSuccess                            = "Done"
	ClusterDeploymentStatusFailure                            = "Failure"
)

func NewClusterDeployment(ctx context.Context, name string) (*ClusterDeployment, error) {
	clDepl := &ClusterDeployment{
		Name:        name,
		Deployments: make(map[string]deployment.Deployment),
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
		clDepl.Deployments[srvName] = deployment.NewServiceContext(srvName, name, ecsClient)
	}
	return clDepl, nil
}

func (c *ClusterDeployment) Deploy(ctx context.Context) {
	var clusterWg sync.WaitGroup
	gConf := config.GetConfig()
	for _, dep := range c.Deployments {
		clusterWg.Add(1)
		go func(d deployment.Deployment) {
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
		if dep.GetStatus() == deployment.DeploymentStatusSuccess {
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
