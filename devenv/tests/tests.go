package tests

import (
	"bytes"
	"fmt"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	"github.com/golang-migrate/migrate/v4"
	"github.com/jmoiron/sqlx"
	"io"
	"os"
	"testing"
)

// DBContainer provides configuration for a container to run.
type DBContainer struct {
	Image string
	Port  string
	Args  []string
}

// NewUnit creates a test database inside a Docker container. It creates the
// required table structure but the database is otherwise empty. It returns
// the database to use as well as a function to call at the end of the test.
func NewUnit(t *testing.T, dbc DBContainer) (*sqlx.DB, func()) {
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w

	c := docker.StartContainer(t, dbc.Image, dbc.Port, dbc.Args...)

	dbConf := database.Config{
		User:       "postgres",
		Password:   "postgres",
		Host:       c.Host,
		Db:       "postgres",
		Ssl: false,
	}
	db, err := database.Open(dbConf)
	if err != nil {
		t.Fatalf("Opening database connection: %v", err)
	}

	t.Log("Waiting for database to be ready ...")

	sslmode := "disable"
	if dbConf.Ssl {
		sslmode = "require"
	}
	dbURL := fmt.Sprintf("postgres://%s:%s@%s/%s?sslmode=%s",
		dbConf.User, dbConf.Password, dbConf.Host, dbConf.Db, sslmode)
	m, err := migrate.New(
		"file://devenv/state/schema/",
		dbURL)
	if err != nil {
		t.Fatalf("Fail to init db migrations: %v", err)
	}
	if err := m.Up(); err != nil {
		if err.Error() != "no change" {
			t.Fatalf("DB migrations failed: %v", err)
		} else {
			fmt.Println("No changes to invoke")
		}
	}

	// teardown is the function that should be invoked when the caller is done
	// with the database.
	teardown := func() {
		t.Helper()
		db.Close()
		docker.StopContainer(t, c.ID)

		w.Close()
		var buf bytes.Buffer
		io.Copy(&buf, r)
		os.Stdout = old
		fmt.Println("******************** LOGS ********************")
		fmt.Print(buf.String())
		fmt.Println("******************** LOGS ********************")
	}

	return db, teardown
}
