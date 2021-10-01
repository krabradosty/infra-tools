package control

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/dep"
	"github.com/Optherium/ecs-deployer/foundation/telegram"
	log "github.com/sirupsen/logrus"
	"strings"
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
	control.MakeTelegramReport()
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

func (control *ClusterControl) internalBuildTelegramReport() string {
	cnf := config.GetConfig()

	report := "Deployment report:\n" +
		"Clusters: " + strings.Join(cnf.Ecs.Targets, ", ") + "\n"

	if len(cnf.Ecs.Services) > 0 {
		serviceNames := make([]string, 0, len(cnf.Ecs.Services))
		for serviceName, service := range cnf.Ecs.Services {
			serviceNames = append(serviceNames, fmt.Sprintf("%s:%s", serviceName, service.ImageTag))
		}
		report += "Services: " + strings.Join(serviceNames, ", ") + "\n"
	}
	if len(cnf.Ecs.Chaincodes) > 0 {
		chainNames := make([]string, 0, len(cnf.Ecs.Chaincodes))
		for chainName, chain := range cnf.Ecs.Chaincodes {
			chainNames = append(chainNames, fmt.Sprintf("%s:%s", chainName, chain.Version))
		}
		report += "Chains: " + strings.Join(chainNames, ", ") + "\n"
	}
	report += "\n"

	for cName, cluster := range control.Clusters {
		failed := make(map[string][]string)
		for _, service := range cluster.ServiceDeploys {
			if service.GetStatus() == dep.DeployStatusFailure {
				failed["services"] = append(failed["services"], service.GetName())
			}
		}
		for _, chain := range cluster.ChainDeploys {
			if chain.GetStatus() == dep.DeployStatusFailure {
				failed["chains"] = append(failed["chains"], chain.GetName())
			}
		}
		if len(failed) > 0 || cluster.Status == dep.ClusterDeployStatusFailure {
			report += fmt.Sprintf("*CLUSTER FAILED*: %s\n", cName)
			for k, v := range failed {
				if len(v) > 0 {
					report += fmt.Sprintf("\t\t*failed %s*: %s", k, strings.Join(v, ", "))
				}
			}
			report += "\n"
		}
	}
	return report
}

func (control *ClusterControl) MakeTelegramReport() {
	cnf := config.GetConfig()
	// notifications are disabled if telegram section is missing, or it is explicitly set to disabled
	if cnf.TelegramConfig == nil || !cnf.TelegramConfig.Enabled {
		log.Infoln("Telegram notifications disabled, skipping")
		return
	}
	bot := telegram.NewBot(cnf.TelegramConfig.Token)
	err := bot.SendMessage(cnf.TelegramConfig.ChatID, control.internalBuildTelegramReport())
	if err != nil {
		log.Errorf("Error while sending telegram report: %v", err)
	}
}
