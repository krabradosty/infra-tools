package state_test

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/state"
	"github.com/Optherium/ecs-deployer/devenv/tests"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	"github.com/Optherium/ecs-deployer/foundation/log"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
	"time"
)

var dbc = docker.ContainerDef{
	Image:        "postgres:13-alpine",
	InternalPort: "5432",
	Args:         []string{"-e", "POSTGRES_PASSWORD=postgres"},
}

var dbContainer docker.Container

func TestMain(t *testing.M) {
	var err error
	dbContainer, err = docker.StartContainer(dbc)
	if err != nil {
		panic(err)
	}
	fmt.Println("Wait 2 seconds container to start")
	time.Sleep(2 * time.Second)
	db, err := tests.NewUnit(dbContainer)
	if err != nil {
		panic(err)
	}
	_ = db.Close()
	code := t.Run()
	err = docker.StopContainer(dbContainer.ID)
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}

func TestEngineer_Create(t *testing.T) {
	logger, err := log.Init(false)
	if err != nil {
		t.Fatal()
	}
	db := tests.NewDBConn(t, dbContainer)
	eng := state.NewEngineer(logger, db)

	t.Run("creating new", func(t *testing.T) {
		{
			err := eng.Create(context.TODO(), "kevin p", "kevin@test.com", "kevin1987")
			require.Nil(t, err, "fail to create identity with proper parameters")

		}
		{
			err := eng.Create(context.TODO(), "kevin p", "kevin@test.com", "kevin1987")
			require.NotNil(t, err, "should fail with error due to duplicate email")
		}
	})
}
