package ecs

import (
	"context"
	log "github.com/sirupsen/logrus"
	"sync"
)

type DeployControl struct {
	Clusters map[string]*ClusterDeployment
}

func NewDeployControl() *DeployControl {
	return &DeployControl{
		Clusters: make(map[string]*ClusterDeployment),
	}
}

func (control *DeployControl) Start(ctx context.Context, clusterNames []string) string {

	var wg sync.WaitGroup
	for _, v := range clusterNames {
		deployment, err := NewClusterDeployment(ctx, v)
		if err != nil {
			log.Errorf("Errors occurred during initialization deployment for cluster %s. Error: %s", v, err)
			deployment.Status = ClusterDeploymentStatusFailure
			continue
		}
		wg.Add(1)
		go deployment.Deploy(ctx, &wg)
		control.Clusters[v] = deployment
	}
	wg.Wait()
	return control.BuildReport()
}

func (control *DeployControl) BuildReport() string {
	var report string
	for cName, cluster := range control.Clusters {
		report += "\t\tCluster: " + cName + "\n"
		for _, service := range cluster.Services {
			report += service.Def.FullName + ": " + string(service.Status) + "\n"
		}
	}
	return report
}
