package control

import (
	"context"
	"fmt"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"infra-tools/deployer/dep"
	"infra-tools/foundation/slack"
	"infra-tools/foundation/telegram"
	"sync"
	"time"
)

// EcsControl allows to start a deployment of microservices and chaincodes for clusters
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
			services, chaincodes, err = makeDeployDeclarativeConfig(ctx, clusterName, region)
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

func NewEcsMigrationsControl(ctx context.Context) (*EcsControl, error) {
	gConf := config.GetConfig()

	cc := &EcsControl{
		Clusters: make(map[string]*dep.ClusterDeploy),
	}

	for _, clusterName := range gConf.Ecs.Targets {
		region := gConf.Region
		if gConf.Infra.Clusters[clusterName].Region != "" {
			region = gConf.Infra.Clusters[clusterName].Region
		}

		services := make(map[string]*config.ServiceConfig)
		for k, service := range gConf.Ecs.Services {
			if gConf.Infra.Services[k].Migrations {
				services[k] = service
			}
		}
		chaincodes := gConf.Ecs.Chaincodes
		deployment, err := dep.NewClusterMigrations(ctx, clusterName, region, services, chaincodes)
		if err != nil {
			deployment.Status = dep.ClusterDeployStatusFailure
			return nil, errors.Wrap(err, "Fail to initialize deployment for cluster "+clusterName)
		}
		cc.Clusters[clusterName] = deployment
	}

	return cc, nil
}

func makeDeployDeclarativeConfig(ctx context.Context, clusterName string, region string) (map[string]*config.ServiceConfig, map[string]*config.ChainConfig, error) {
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

func (control *EcsControl) Start(ctx context.Context) (string, int) {
	gConf := config.GetConfig()

	limiter := dep.NewECSConcurrencyLimiter()
	var wg sync.WaitGroup
	for _, deployment := range control.Clusters {
		wg.Add(1)
		go func(d *dep.ClusterDeploy) {
			d.Deploy(ctx, limiter)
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
	report := control.BuildReport()
	deploymentFailed := control.Failed()
	control.MakeReport(report, !deploymentFailed)

	exitCode := 0
	if deploymentFailed {
		exitCode = 1
	}

	return report, exitCode
}

func (control *EcsControl) Failed() bool {
	for _, cluster := range control.Clusters {
		if cluster.Status == dep.ClusterDeployStatusFailure {
			return true
		}
		for _, service := range cluster.ServiceDeploys {
			if service.Status == dep.DeployStatusFailure {
				return true
			}
		}
		for _, chain := range cluster.ChainDeploys {
			if chain.Status == dep.DeployStatusFailure {
				return true
			}
		}
	}
	return false
}

func (control *EcsControl) BuildReport() string {
	report := "Deployment report:"
	for cName, cluster := range control.Clusters {
		var clusterStatus string
		if cluster.Status == dep.ClusterDeployStatusFailure {
			clusterStatus = fmt.Sprintf("*%s*", string(cluster.Status))
		} else {
			clusterStatus = string(cluster.Status)
		}
		report += "\n\t\tCluster: " + cName + ": " + clusterStatus + "\n"
		for _, service := range cluster.ServiceDeploys {
			var serviceStatus string
			if service.GetStatus() == dep.DeployStatusFailure {
				serviceStatus = fmt.Sprintf("*%s*", string(service.GetStatus()))
			} else {
				serviceStatus = string(service.GetStatus())
			}
			report += "\t" + service.GetName() + ": " + serviceStatus + "\n"
		}
		for _, chain := range cluster.ChainDeploys {
			var chainStatus string
			if chain.GetStatus() == dep.DeployStatusFailure {
				chainStatus = fmt.Sprintf("*%s*", string(chain.GetStatus()))
			} else {
				chainStatus = string(chain.GetStatus())
			}
			report += "\t" + chain.GetName() + ": " + chainStatus + "\n"
		}
	}
	return report
}

func (control *EcsControl) MakeReport(report string, succeeded bool) {
	control.SendSlackReport(report, succeeded)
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

func (control *EcsControl) SendSlackReport(report string, succeeded bool) {
	cnf := config.GetConfig()
	// notifications are disabled if slack section is missing, or it is explicitly set to disabled
	if cnf.SlackConfig == nil || !cnf.SlackConfig.Enabled {
		log.Debugln("Slack notifications disabled, skipping")
		return
	}

	var color slack.Color
	var title string
	if succeeded {
		title = "ECS Deployment *succeeded*"
		color = slack.ColorGreen
	} else {
		title = "ECS Deployment *failed*"
		color = slack.ColorRed
	}

	w := slack.NewWebhook(cnf.SlackConfig.WebhookURL)
	err := w.SendColoredMessage(title, report, color)
	if err != nil {
		log.Errorf("Error while sending slack report: %v", err)
	}
}
