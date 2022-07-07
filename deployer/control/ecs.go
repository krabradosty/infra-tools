package control

import (
	"context"
	"fmt"
	errors "github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"infra-tools/deployer/dep"
	"infra-tools/foundation/slack"
	"infra-tools/foundation/telegram"
	"strings"
	"sync"
	"time"
)

// Allows to start a deployment of microservices and chaincodes for clusters
type EcsControl struct {
	Clusters map[string]*dep.ClusterDeploy
}

func NewEcsControl(ctx context.Context, declarative bool) (*EcsControl, error) {
	gConf := config.GetConfig()

	cc := &EcsControl{
		Clusters: make(map[string]*dep.ClusterDeploy),
	}
	for _, clusterName := range gConf.Ecs.Targets {
		region := gConf.Region
		if gConf.Infra.Clusters[clusterName].Region != "" {
			region = gConf.Infra.Clusters[clusterName].Region
		}
		var services map[string]*config.ServiceConfig
		var chaincodes map[string]*config.ChainConfig
		var err error
		if declarative {
			services, chaincodes, err = buildDeployInfoFromDeclarativeConf(ctx, clusterName, region)
			if err != nil {
				return nil, err
			}
		} else {
			services = gConf.Ecs.Services
			chaincodes = gConf.Ecs.Chaincodes
		}
		deployment, err := dep.NewClusterDeploy(ctx, clusterName, region, services, chaincodes)
		if err != nil {
			deployment.Status = dep.ClusterDeployStatusFailure
			return nil, errors.Wrap(err, "Fail to initialize deployment for cluster "+clusterName)
		}
		cc.Clusters[clusterName] = deployment
	}
	return cc, nil
}

func buildDeployInfoFromDeclarativeConf(ctx context.Context, clusterName string, region string) (map[string]*config.ServiceConfig, map[string]*config.ChainConfig, error) {
	gConf := config.GetConfig()
	clusterData := gConf.Infra.Clusters[clusterName]

	if clusterData.ClusterVersionsKey == "" {
		return nil, nil, errors.New("cluster ms versions are not defined for " + clusterName)
	}
	versions, err := dep.GetClusterMsVersion(ctx, clusterData.ClusterVersionsKey, region, gConf.HTTPRequestTimeout)
	if err != nil {
		return nil, nil, err
	}

	services := make(map[string]*config.ServiceConfig)
	chaincodes := make(map[string]*config.ChainConfig)
	for srvKey, srv := range gConf.Ecs.Services {
		currentVersion, ok := versions[gConf.Infra.Services[srvKey].Name]
		if !ok {
			// service is not deployed for this cluster, skipping
			continue
		}
		if currentVersion == srv.ImageTag {
			continue
		}
		services[srvKey] = srv
	}
	for ccKey, cc := range gConf.Ecs.Chaincodes {
		currentVersion, ok := versions[gConf.Infra.Chaincodes[ccKey].Name]
		if !ok {
			// chaincode is not used for this cluster, skipping
			continue
		}
		if currentVersion == cc.Version {
			continue
		}
		chaincodes[ccKey] = cc
	}

	return services, chaincodes, nil
}

func (control *EcsControl) Start(ctx context.Context) string {
	gConf := config.GetConfig()

	var wg sync.WaitGroup
	for _, deployment := range control.Clusters {
		wg.Add(1)
		go func(d *dep.ClusterDeploy) {
			d.Deploy(ctx)
			wg.Done()
		}(deployment)
	}

	reportDone := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Duration(gConf.ReportInterval) * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				fmt.Println("Intermediate report:\n", control.BuildReport())
				break
			case <-reportDone:
				return
			}
		}
	}()

	wg.Wait()
	close(reportDone)
	control.MakeReport()
	return control.BuildReport()
}

func (control *EcsControl) BuildReport() string {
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

func (control *EcsControl) internalBuildMessageReport() string {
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

func (control *EcsControl) MakeReport() {
	report := control.internalBuildMessageReport()
	control.SendSlackReport(report)
	control.SendTelegramReport(report)
}

func (control *EcsControl) SendTelegramReport(report string) {
	cnf := config.GetConfig()
	// notifications are disabled if telegram section is missing, or it is explicitly set to disabled
	if cnf.TelegramConfig == nil || !cnf.TelegramConfig.Enabled {
		log.Debugln("Telegram notifications disabled, skipping")
		return
	}
	b := telegram.NewBot(cnf.TelegramConfig.Token)
	err := b.SendMessage(cnf.TelegramConfig.ChatID, report)
	if err != nil {
		log.Errorf("Error while sending telegram report: %v", err)
	}
}

func (control *EcsControl) SendSlackReport(report string) {
	cnf := config.GetConfig()
	// notifications are disabled if slack section is missing, or it is explicitly set to disabled
	if cnf.SlackConfig == nil || !cnf.SlackConfig.Enabled {
		log.Debugln("Slack notifications disabled, skipping")
		return
	}
	w := slack.NewWebhook(cnf.SlackConfig.WebhookURL)
	err := w.SendMessage(report)
	if err != nil {
		log.Errorf("Error while sending slack report: %v", err)
	}
}
