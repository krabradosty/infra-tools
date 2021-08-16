package main

import (
	"context"
	"github.com/Optherium/ecs-deployer/devenv/config"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/Optherium/ecs-deployer/foundation/log"

	_ "github.com/golang-migrate/migrate/v4/database/postgres" // required by running migrations
	_ "github.com/golang-migrate/migrate/v4/source/file"       // required by running migrations
)

func main() {
	logger, err := log.Init(false)
	if err != nil {
		panic(err)
	}
	conf, err := config.Load(context.Background(), config.DefaultConfigPath)
	if err != nil {
		panic(err)
	}
	done, err := database.Migrate(conf.Postgres, "file://devenv/state/schema/")
	if err != nil {
		panic(err)
	}
	if !done {
		logger.Info("No new changes to apply")
	} else {
		logger.Info("Completed")
	}
}
