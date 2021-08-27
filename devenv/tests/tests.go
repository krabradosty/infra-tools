package tests

import (
	_ "embed" // Calls init function.
	"fmt"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // required by migrations
	_ "github.com/golang-migrate/migrate/v4/source/file"       // required by migrations
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"testing"
)

var (
	//go:embed queries/wipeout.sql
	wipeoutQuery string
)

var defaultDBConf = database.Config{
	User:     "postgres",
	Password: "postgres",
	Host:     "",
	DB:       "postgres",
	Ssl:      false,
}

// InitDB creates a test database connection and runs migrations
func InitDB(dbc *docker.Container, schemaPath string) (*sqlx.DB, error) {
	conf := defaultDBConf
	conf.Host = dbc.Host
	db, err := database.Open(conf)
	if err != nil {
		return nil, errors.Wrap(err, "fail to open database connection")
	}

	done, err := database.Migrate(conf, fmt.Sprintf("file://%s", schemaPath))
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
	conf := defaultDBConf
	conf.Host = dbc.Host
	db, err := database.Open(conf)
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err != nil {
		t.Fatal("fail to open database connection", err)
	}
	return db
}

func WipeOutDB(t *testing.T, dbc *docker.Container) {
	conf := defaultDBConf
	conf.Host = dbc.Host
	db, err := database.Open(conf)
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err != nil {
		t.Fatal("fail to open database connection", err)
	}
	_, err = db.Exec(wipeoutQuery)
	if err != nil {
		t.Fatal("fail to execute wipeout query", err)
	}
}
