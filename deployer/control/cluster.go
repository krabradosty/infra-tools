package control

import (
	"context"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/dep"
	"github.com/Optherium/ecs-deployer/foundation/telegram"
	log "github.com/sirupsen/logrus"
	"sync"
	"time"
)

// Allows to start a deployment of microservices and chaincodes for clusters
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
	var wg sync.WaitGroup
	for _, clusterName := range gConf.Ecs.Targets {
		deployment, err := dep.NewClusterDeploy(ctx, clusterName, gConf.Ecs.Services, gConf.Ecs.Chaincodes)
		if err != nil {
			log.Errorf("Errors occurred during initialization deployment for cluster %s. Error: %s", clusterName, err)
			deployment.Status = dep.ClusterDeployStatusFailure
			continue
		}
		wg.Add(1)
		go func() {
			deployment.Deploy(ctx)
			wg.Done()
		}()
		control.Clusters[clusterName] = deployment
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
	telegram.Report(control)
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
