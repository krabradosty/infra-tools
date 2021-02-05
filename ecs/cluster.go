package ecs

import (
	"context"
	"errors"
	"github.com/Optherium/ecs-deployer/config"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	"sync"
	"time"
)

type ClusterDeployment struct {
	Name     string
	Services map[string]*ServiceContext
	Status   ClusterDeploymentStatus
}

func NewClusterDeployment(ctx context.Context, name string) (*ClusterDeployment, error) {
	deployment := &ClusterDeployment{
		Name:     name,
		Services: make(map[string]*ServiceContext),
		Status:   ClusterDeploymentStatusPending,
	}
	conf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(conf.HttpRequestTimeout)*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, err
	}
	client := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = conf.Region
		// Note: standard retry is configured by default
	})
	clusterData, ok := conf.Clusters[name]
	if !ok {
		return nil, errors.New("no_cluster")
	}
	for srvName := range clusterData.Services {
		deployment.Services[srvName] = NewServiceContext(srvName, name, client)
	}
	return deployment, nil
}

func (c *ClusterDeployment) Deploy(ctx context.Context, controlWg *sync.WaitGroup) {
	var clusterWg sync.WaitGroup
	gConf := config.GetConfig()
	for _, srv := range c.Services {
		clusterWg.Add(1)
		c, cancel := context.WithTimeout(ctx, time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
		defer cancel()
		go srv.Execute(c, &clusterWg)
	}
	c.Status = ClusterDeploymentStatusInProgress
	clusterWg.Wait()
	c.Status = ClusterDeploymentStatusSuccess
	controlWg.Done()
}

type ClusterDeploymentStatus string

const (
	ClusterDeploymentStatusPending    ClusterDeploymentStatus = "Pending"
	ClusterDeploymentStatusInProgress                         = "InProgress"
	ClusterDeploymentStatusSuccess                            = "Done"
	ClusterDeploymentStatusFailure                            = "Failure"
)
