package main

import (
	"github.com/Optherium/ecs-deployer/config"
	"github.com/Optherium/ecs-deployer/ecs"
	"log"
)

func main() {
	conf := config.InitConfig("./")
	control := ecs.NewDeployControl()
	clusterNames := make([]string, len(conf.Clusters))
	for k := range conf.Clusters {
		clusterNames = append(clusterNames, k)
	}
	control.Start(clusterNames)
	log.Println("Deploy completed")
}
