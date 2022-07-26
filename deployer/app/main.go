package main

import (
	"context"
	"fmt"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"infra-tools/deployer/control"
	"os"
)

func init() {
	l := os.Getenv("LOG_LEVEL")
	var level log.Level
	switch l {
	case "DEBUG":
		level = log.DebugLevel
	case "ERROR":
		level = log.ErrorLevel
	default:
		level = log.InfoLevel
	}
	log.SetLevel(level)
	log.SetFormatter(&log.TextFormatter{
		FullTimestamp: true,
	})
}

func main() {
	ctx := context.Background()
	defaultPath := "./sampleconfig/deployer.yaml"
	conf, err := config.LoadDeployerConfig(ctx, defaultPath)
	if err != nil {
		log.Error("Fail to load config: ", err)
		os.Exit(1)
	}
	log.Debug("Config: ", conf)
	// init the controller
	ctrl, err := control.GetRunController(ctx, conf.Mode)
	if err != nil {
		log.Error("fatal error to init the deployer: ", err)
		os.Exit(1)
	}
	log.Info("Deployer started")
	report, exitCode := ctrl.Start(ctx)

	log.Infof("Deploy completed. Printing report ...")
	fmt.Print(report)
	os.Exit(exitCode)
}
