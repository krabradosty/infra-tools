package tests

import (
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // required by migrations
	_ "github.com/golang-migrate/migrate/v4/source/file"       // required by migrations
	"github.com/jmoiron/sqlx"
	"testing"
	"time"
)

// DBContainer provides configuration for a container to run.
type DBContainer struct {
	Image string
	Port  string
	Args  []string
}

// NewUnit creates a test database inside a Docker container. It creates the
// required table structure but the database is otherwise empty. It returns
// the database to use
func NewUnit(t *testing.T, dbc DBContainer) *sqlx.DB {
	c := docker.StartContainer(t, dbc.Image, dbc.Port, dbc.Args...)
	t.Cleanup(func() {
		docker.StopContainer(t, c.ID)
	})
	dbConf := database.Config{
		User:     "postgres",
		Password: "postgres",
		Host:     c.Host,
		Db:       "postgres",
		Ssl:      false,
	}
	db, err := database.Open(dbConf)
	t.Cleanup(func() {
		t.Helper()
		_ = db.Close()
	})
	if err != nil {
		t.Fatalf("Opening database connection: %v", err)
	}

	t.Log("Waiting 2 seconds for database to be ready ...")
	time.Sleep(2 * time.Second)

	done, err := database.Migrate(dbConf, "file://schema/")
	if err != nil {
		t.Fatalf("Fail ro run migrations: %v", err)
	}
	if !done {
		t.Log("No new migrations to run")
	} else {
		t.Log("Migrations completed")
	}

	return db
}
