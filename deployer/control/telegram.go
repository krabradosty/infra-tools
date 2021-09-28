package control

import (
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/dep"
	"github.com/Optherium/ecs-deployer/foundation/telegram"
	log "github.com/sirupsen/logrus"
	"strings"
)

func (control *ClusterControl) internalBuildTelegramReport() string {
	cnf := config.GetConfig()
	serviceNames := make([]string, 0, len(cnf.Ecs.Services))
	for service := range cnf.Ecs.Services {
		serviceNames = append(serviceNames, service)
	}
	chainNames := make([]string, 0, len(cnf.Ecs.Chaincodes))
	for chain := range cnf.Ecs.Chaincodes {
		chainNames = append(chainNames, chain)
	}

	report := []string{
		"Deployment report:",
		"Clusters: " + strings.Join(cnf.Ecs.Targets, ", "),
		"Services: " + strings.Join(serviceNames, ", "),
		"Chains: " + strings.Join(chainNames, ", "),
		"",
	}

	for cName, cluster := range control.Clusters {
		if cluster.Status == dep.ClusterDeployStatusFailure {
			report = append(report, fmt.Sprintf("*FAILED*: cluster: %s", cName))
		}
		for _, service := range cluster.ServiceDeploys {
			if service.GetStatus() == dep.DeployStatusFailure {
				report = append(report, fmt.Sprintf("*FAILED*: cluster: %s, service: %s", cName, service.GetName()))
			}
		}
		for _, chain := range cluster.ChainDeploys {
			if chain.GetStatus() == dep.DeployStatusFailure {
				report = append(report, fmt.Sprintf("*FAILED*: cluster: %s, chain: %s", cName, chain.GetName()))
			}
		}
	}
	return strings.Join(report, "\n")
}

func (control *ClusterControl) MakeTelegramReport() {
	cnf := config.GetConfig()
	// notifications are disabled if telegram section is missing, or it is explicitly set to disabled
	if cnf.TelegramConfig == nil || !cnf.TelegramConfig.Enabled {
		log.Infoln("Telegram notifications disabled, skipping")
		return
	}
	bot := telegram.Bot{Config: cnf.TelegramConfig}
	err := bot.SendMessage(bot.Config.ChatID, control.internalBuildTelegramReport())
	if err != nil {
		log.Errorf("Failed to send Telegram Report:\n%v\n", err)
	}
}
