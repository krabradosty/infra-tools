package tests

import (
	"fmt"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // required by migrations
	_ "github.com/golang-migrate/migrate/v4/source/file"       // required by migrations
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"testing"
)

// NewUnit creates a test database inside a Docker container. It creates the
// required table structure but the database is otherwise empty. It returns
// the database to use
func NewUnit(dbc *docker.Container) (*sqlx.DB, error) {
	dbConf := database.Config{
		User:     "postgres",
		Password: "postgres",
		Host:     dbc.Host,
		Db:       "postgres",
		Ssl:      false,
	}
	db, err := database.Open(dbConf)
	if err != nil {
		return nil, errors.Wrap(err, "fail to open database connection")
	}

	done, err := database.Migrate(dbConf, "file://schema/")
	if err != nil {
		return nil, errors.Wrap(err, "fail to run database migrations")
	}
	if !done {
		fmt.Println("No new migrations to run")
	} else {
		fmt.Println("Migrations completed")
	}

	return db, nil
}

func NewDBConn(t *testing.T, dbc *docker.Container) *sqlx.DB {
	dbConf := database.Config{
		User:     "postgres",
		Password: "postgres",
		Host:     dbc.Host,
		Db:       "postgres",
		Ssl:      false,
	}
	db, err := database.Open(dbConf)
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err != nil {
		t.Fatal("fail to open database connection", err)
	}
	return db
}
