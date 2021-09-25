package control

import (
	"context"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/dep"
	log "github.com/sirupsen/logrus"
	"sync"
	"time"
)

type ClusterControl struct {
	Clusters map[string]*dep.ClusterDeploy
}

func NewClusterControl() *ClusterControl {
	return &ClusterControl{
		Clusters: make(map[string]*dep.ClusterDeploy),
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
		deployment, err := dep.NewClusterDeploy(ctx, v, gConf.Clusters[v].Services, gConf.Clusters[v].Chaincodes)
		if err != nil {
			log.Errorf("Errors occurred during initialization deployment for cluster %s. Error: %s", v, err)
			deployment.Status = dep.ClusterDeployStatusFailure
			continue
		}
		wg.Add(1)
		go func() {
			deployment.Deploy(ctx)
			wg.Done()
		}()
		control.Clusters[v] = deployment
	}

	reportDone := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Duration(gConf.ReportInterval) * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				log.Infoln("Intermediate report:\n", control.BuildReport())
				break
			case <-reportDone:
				return
			}
		}
	}()

	wg.Wait()
	close(reportDone)

	return control.BuildReport()
}

func (control *ClusterControl) BuildReport() string {
	var report string
	for cName, cluster := range control.Clusters {
		report += "\n\t\tCluster: " + cName + ": " + string(cluster.Status) + "\n"
		for _, service := range cluster.ServiceDeploys {
			report += "\t" + service.GetName() + ": " + string(service.GetStatus()) + "\n"
		}
		for _, chain := range cluster.ChainDeploys {
			report += "\t" + chain.GetName() + ": " + string(chain.GetStatus()) + "\n"
		}
	}
	return report
}
