package main

import (
	"github.com/Optherium/ecs-deployer/config"
	"github.com/Optherium/ecs-deployer/ecs"
	log "github.com/sirupsen/logrus"
)

func init() {
	log.SetLevel(log.DebugLevel)
	log.SetFormatter(&log.TextFormatter{
		FullTimestamp: true,
	})
}

func main() {
	conf := config.InitConfig("./")
	log.Debug("Config: ", conf)
	control := ecs.NewDeployControl()
	clusterNames := make([]string, 0, len(conf.Clusters))
	for k := range conf.Clusters {
		clusterNames = append(clusterNames, k)
	}
	control.Start(clusterNames)
	log.Infof("Deploy completed")
}
