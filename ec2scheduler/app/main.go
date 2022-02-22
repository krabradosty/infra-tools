package main

import (
	"context"
	"fmt"
	log "github.com/sirupsen/logrus"
	"infra-tools/ec2scheduler/config"
	"infra-tools/ec2scheduler/ec2"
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
	conf, err := config.LoadConfig(ctx, "./sampleconfig/ec2scheduler.yaml")
	if err != nil {
		log.Info("Fail to load config: ", err)
		os.Exit(1)
	}
	log.Debug("Config: ", conf)
	// init the controller
	ctrl, err := ec2.NewEC2Control(ctx, conf)
	if err != nil {
		log.Fatal("fatal error while initializing controller: ", err)
	}
	log.Info("controller initialized")
	report := ctrl.Start(ctx, conf)

	log.Infof("Action completed. Printing report ...")
	fmt.Print(report)
}
