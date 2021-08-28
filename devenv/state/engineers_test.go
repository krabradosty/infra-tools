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

var dbc = &docker.Container{
	Image:        "postgres:13-alpine",
	InternalPort: "5432",
	Args:         []string{"-e", "POSTGRES_PASSWORD=postgres"},
	Host:         "", // will be filled during startup, see TestMain
	ID:           "", //
}

func TestMain(t *testing.M) {
	var err error
	err = docker.StartContainer(dbc)
	if err != nil {
		panic(err)
	}
	fmt.Println("Wait 2 seconds container to start")
	time.Sleep(2 * time.Second)
	db, err := tests.InitDB(dbc, "schema/")
	if err != nil {
		panic(err)
	}
	_ = db.Close()
	code := t.Run()
	err = docker.StopContainer(dbc.ID)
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
	db := tests.NewDBConn(t, dbc)
	eng := state.NewEngineers(logger, db)

	var testCases = []struct {
		name     string
		email    string
		password string
	}{
		{name: "kevin a", email: "kevin_a@test.com", password: "kevin1987"},
		{name: "kevin b", email: "kevin_b@test.com", password: "kevin1988"},
		{name: "kevin c", email: "kevin_c@test.com", password: "kevin1989"},
	}
	t.Run("new", func(t *testing.T) {
		for _, c := range testCases {
			_, err := eng.Create(context.TODO(), c.name, c.email, c.password)
			require.Nil(t, err, "fail to create identity with proper parameters")
		}
	})

	t.Run("duplicate", func(t *testing.T) {
		_, err := eng.Create(context.TODO(), testCases[0].name, testCases[0].email, testCases[0].password)
		require.NotNil(t, err, "should fail with error due to duplicate email")
	})

	err = tests.WipeOutDB(dbc)
	if err != nil {
		t.Error("Fail to wipe out db", err)
	}
}

func TestEngineer_Authenticate(t *testing.T) {
	logger, err := log.Init(false)
	if err != nil {
		t.Fatal()
	}
	db := tests.NewDBConn(t, dbc)
	eng := state.NewEngineers(logger, db)

	name := "kevin auth"
	email := "kevin_auth@test.com"
	password := "strong_1989"
	_, err = eng.Create(context.TODO(), name, email, password)
	require.Nil(t, err, "fail to create identity")

	id, err := eng.Authenticate(context.TODO(), email, password)
	require.Nil(t, err, "should not fail with error")
	require.NotEqual(t, -1, id, "authentication should pass")

	id, err = eng.Authenticate(context.TODO(), email, "wrong_password")
	require.Nil(t, err, "should not fail with error")
	require.Equal(t, -1, id, "authentication should not pass")

	id, err = eng.Authenticate(context.TODO(), "wrong_email", password)
	require.Nil(t, err, "should not fail with error")
	require.Equal(t, -1, id, "authentication should not pass")

	err = tests.WipeOutDB(dbc)
	if err != nil {
		t.Error("Fail to wipe out db", err)
	}
}
