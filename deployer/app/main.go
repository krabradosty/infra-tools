package main

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/control"
	log "github.com/sirupsen/logrus"
	"os"
)

func init() {
	log.SetLevel(log.DebugLevel)
	log.SetFormatter(&log.TextFormatter{
		FullTimestamp: true,
	})
}

func main() {
	ctx := context.Background()
	conf, err := config.LoadDeployerConfig(ctx, "./sampleconfig/deployer.yaml")
	if err != nil {
		os.Exit(1)
	}
	log.Debug("Config: ", conf)
	// init the controller
	ctrl, err := control.GetRunController(ctx, conf.Mode)
	if err != nil {
		log.Fatal("fatal error to start deploy: ", err)
	}
	log.Info("controller initialized")
	report := ctrl.Start(ctx)

	log.Infof("Deploy completed. Printing report ...")
	fmt.Print(report)
}
