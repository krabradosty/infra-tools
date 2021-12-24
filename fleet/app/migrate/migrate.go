package main

import (
	"context"
	"infra-tools/fleet/config"
	"infra-tools/foundation/database"
	"infra-tools/foundation/log"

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
	done, err := database.Migrate(conf.Postgres, "file://fleet/state/schema/")
	if err != nil {
		panic(err)
	}
	if !done {
		logger.Info("No new changes to apply")
	} else {
		logger.Info("Completed")
	}
}
