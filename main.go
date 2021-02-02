package main

import (
	"context"
	"fmt"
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
	conf := config.GetConfig()
	log.Debug("Config: ", conf)
	control := ecs.NewDeployControl()
	clusterNames := make([]string, 0, len(conf.Clusters))
	for k := range conf.Clusters {
		clusterNames = append(clusterNames, k)
	}
	report := control.Start(context.Background(), clusterNames)
	log.Infof("Deploy completed. Report.")
	fmt.Print(report)
}
