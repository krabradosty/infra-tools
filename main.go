package main

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/config"
	control "github.com/Optherium/ecs-deployer/ecs/control"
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

	ctrl, err := control.GetDeployController(conf.Mode)
	if err != nil {
		log.Fatal("fatal error to start deploy: ", err)
	}
	report := ctrl.Start(context.Background())
	log.Infof("Deploy completed. Printing report ...")
	fmt.Print(report)
}
