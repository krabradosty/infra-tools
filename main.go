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
	ctx := context.Background()
	conf := config.LoadConfig(ctx, "./")
	log.Debug("Config: ", conf)

	ctrl, err := control.GetDeployController(conf.Mode, ctx)
	if err != nil {
		log.Fatal("fatal error to start deploy: ", err)
	}
	log.Info("controller initialized")
	report := ctrl.Start(ctx)

	log.Infof("Deploy completed. Printing report ...")
	fmt.Print(report)
}
