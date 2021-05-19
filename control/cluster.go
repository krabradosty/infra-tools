package control

import (
	"context"
	"github.com/Optherium/ecs-deployer/config"
	"github.com/Optherium/ecs-deployer/ecs"
	log "github.com/sirupsen/logrus"
	"sync"
)

type ClusterControl struct {
	Clusters map[string]*ecs.ClusterDeployment
}

func NewClusterControl() *ClusterControl {
	return &ClusterControl{
		Clusters: make(map[string]*ecs.ClusterDeployment),
	}
}

func (control *ClusterControl) Start(ctx context.Context) string {
	gConf := config.GetConfig()
	clusterNames := make([]string, 0, len(gConf.Clusters))
	for k := range gConf.Clusters {
		clusterNames = append(clusterNames, k)
	}

	var wg sync.WaitGroup
	for _, v := range clusterNames {
		deployment, err := ecs.NewClusterDeployment(ctx, v)
		if err != nil {
			log.Errorf("Errors occurred during initialization deployment for cluster %s. Error: %s", v, err)
			deployment.Status = ecs.ClusterDeploymentStatusFailure
			continue
		}
		wg.Add(1)
		go func() {
			deployment.Deploy(ctx)
			wg.Done()
		}()
		control.Clusters[v] = deployment
	}
	wg.Wait()

	return control.BuildReport()
}

func (control *ClusterControl) BuildReport() string {
	var report string
	for cName, cluster := range control.Clusters {
		report += "\t\tCluster: " + cName + ": " + string(cluster.Status) + "\n"
		for _, service := range cluster.Deployments {
			report += "\t" + service.GetName() + ": " + string(service.GetStatus()) + "\n"
		}
	}
	return report
}
