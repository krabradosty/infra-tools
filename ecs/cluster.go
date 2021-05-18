package ecs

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
	Name     string
	Services map[string]*ServiceContext
	Status   ClusterDeploymentStatus
	awsConf  *aws.Config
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
	deployment.awsConf = &awsConf

	ecsClient := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = conf.Region
		// Note: standard retry is configured by default
	})
	clusterData, ok := conf.Clusters[name]
	if !ok {
		return nil, errors.New("no_cluster")
	}
	for srvName := range clusterData.Services {
		deployment.Services[srvName] = NewServiceContext(srvName, name, ecsClient)
	}
	return deployment, nil
}

func (c *ClusterDeployment) Deploy(ctx context.Context, controlWg *sync.WaitGroup) {
	var clusterWg sync.WaitGroup
	gConf := config.GetConfig()
	for _, srv := range c.Services {
		clusterWg.Add(1)
		go func(s *ServiceContext) {
			c, cancel := context.WithTimeout(ctx, time.Duration(gConf.ECSStates.UpdateTimeout)*time.Second)
			defer cancel()
			s.Execute(c)
			clusterWg.Done()
		}(srv)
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
	controlWg.Done()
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

	for _, srv := range c.Services {
		if srv.Status == ServiceDeploymentStatusSuccess {
			imageName := globalConfig.Infra.Services[srv.Def.GenericName].ImageName
			newVersion := globalConfig.Clusters[c.Name].Services[srv.Def.GenericName].ImageTag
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
		Name:  &globalConfig.Infra.Clusters[c.Name].SrvVersionsKey,
		Value: &updatedVersions,
		//Type: out.Parameter.Type,
		//DataType: out.Parameter.DataType,
		Overwrite: true,
	})
	if err != nil {
		return err
	}

	return nil
}

type ClusterDeploymentStatus string

const (
	ClusterDeploymentStatusPending    ClusterDeploymentStatus = "Pending"
	ClusterDeploymentStatusInProgress                         = "InProgress"
	ClusterDeploymentStatusSuccess                            = "Done"
	ClusterDeploymentStatusFailure                            = "Failure"
)
