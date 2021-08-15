package main

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/config"
	"github.com/Optherium/ecs-deployer/foundation/log"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func main() {
	logger, err := log.Init(false);
	if err != nil {
		panic(err)
	}
	conf, err := config.Load(context.Background(), config.DefaultConfigPath)
	if err != nil {
		panic(err)
	}
	sslmode := "disable"
	if conf.Postgres.Ssl {
		sslmode = "require"
	}
	dbUrl := fmt.Sprintf("postgres://%s:%s@%s/%s?sslmode=%s",
		conf.Postgres.User, conf.Postgres.Password, conf.Postgres.Host, conf.Postgres.Db, sslmode)
	m, err := migrate.New(
		"file://domain/data/schema/",
		dbUrl)
	if err != nil {
		panic(err)
	}
	if err := m.Up(); err != nil {
		if err.Error() != "no change" {
			panic(err)
		} else {
			logger.Info("No changes to invoke")
		}
	}
	logger.Info("Completed!")
}
