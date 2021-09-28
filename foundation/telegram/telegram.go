package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/control"
	"github.com/Optherium/ecs-deployer/deployer/dep"
	log "github.com/sirupsen/logrus"
	"net/http"
	"strings"
)

type Bot struct {
	Config *config.TelegramConfig
}

func (bot Bot) postRequest(method string, body map[string]interface{}) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	post, err := http.Post(
		fmt.Sprintf("https://api.telegram.org/bot%s/%s", bot.Config.Token, method),
		"application/json",
		bytes.NewBuffer(jsonBody),
	)
	if err != nil {
		return err
	}
	if post.StatusCode != 200 {
		return errors.New("sendMessage request failed (non-200 status code)")
	}
	return nil
}

func (bot Bot) sendMessage(chatID int, message string) error {
	body := map[string]interface{}{
		"chat_id":    chatID,
		"text":       message,
		"parse_mode": "markdown", // support for *bold* text
	}
	return bot.postRequest("sendMessage", body)
}

func internalBuildReport(control *control.ClusterControl) string {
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
				report = append(report, fmt.Sprintf("*FAILEDU*: cluster: %s, chain: %s", cName, chain.GetName()))
			}
		}
	}
	return strings.Join(report, "\n")
}

func Report(control *control.ClusterControl) {
	cnf := config.GetConfig()
	// notifications are disabled if telegram section is missing, or it is explicitly set to disabled
	if cnf.TelegramConfig == nil || !cnf.TelegramConfig.Enabled {
		log.Infoln("Telegram notifications disabled, skipping")
		return
	}
	bot := Bot{Config: cnf.TelegramConfig}
	err := bot.sendMessage(bot.Config.ChatID, internalBuildReport(control))
	if err != nil {
		log.Infof("Failed to send Telegram Report:\n%v\n", err)
	}
}
