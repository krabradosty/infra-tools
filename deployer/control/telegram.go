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

	report := "Deployment report:\n" +
		"Clusters: " + strings.Join(cnf.Ecs.Targets, ", ") + "\n"

	if len(cnf.Ecs.Services) > 0 {
		serviceNames := make([]string, 0, len(cnf.Ecs.Services))
		for service := range cnf.Ecs.Services {
			serviceNames = append(serviceNames, service)
		}
		report += "Services: " + strings.Join(serviceNames, ", ") + "\n"
	}
	if len(cnf.Ecs.Chaincodes) > 0 {
		chainNames := make([]string, 0, len(cnf.Ecs.Chaincodes))
		for chain := range cnf.Ecs.Chaincodes {
			chainNames = append(chainNames, chain)
		}
		report += "Chains: " + strings.Join(chainNames, ", ") + "\n"
	}
	report += "\n"

	for cName, cluster := range control.Clusters {
		failed := make(map[string][]string)
		log.Infof("\n\nStuff: %v\n\n", failed)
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
		if len(failed) > 0 {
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
	bot := telegram.Bot{Config: cnf.TelegramConfig}
	err := bot.SendMessage(bot.Config.ChatID, control.internalBuildTelegramReport())
	if err != nil {
		log.Errorf("Failed to send Telegram Report:\n\t%v\n\n", err)
	}
}
