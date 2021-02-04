package main

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/config"
	"github.com/Optherium/ecs-deployer/ecr"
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

	var control Controller
	var err error

	mode := conf.Mode
	switch mode {
	case "ecr":
		control, err = ecr.NewRegistryControl()
		if err != nil {
			log.Fatal("Can't create registry: ", err)
			return
		}
		break
	case "ecs":
		control = ecs.NewDeployControl()
		break
	default:
		log.Fatal("Unsupported mode: ", mode)
		return
	}

	report := control.Start(context.Background())
	log.Infof("Deploy completed. Report.")
	fmt.Print(report)
}

type Controller interface {
	Start(context.Context) string
}
