package state_test

import (
	"context"
	"github.com/Optherium/ecs-deployer/devenv/state"
	"github.com/Optherium/ecs-deployer/devenv/tests"
	"github.com/Optherium/ecs-deployer/foundation/docker"
	"github.com/Optherium/ecs-deployer/foundation/log"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"os"
	"testing"
)

var postgres = docker.ContainerDef{
	Image:        "postgres:13-alpine",
	InternalPort: "5432",
	Args:         []string{"-e", "POSTGRES_PASSWORD=postgres"},
}

var testState struct {
	pgc    docker.Container
	logger *zap.SugaredLogger
}

func TestMain(t *testing.M) {
	// set up
	l, err := log.Init(false)
	if err != nil {
		panic(err)
	}
	testState.logger = l
	c, dbTeardown, err := tests.InitDB(postgres, "schema/")
	if err != nil {
		panic(err)
	}
	testState.pgc = c
	// run tests
	code := t.Run()
	// clean up
	dbTeardown()
	os.Exit(code)
}

func TestEngineer_Create(t *testing.T) {
	db := tests.NewDBConn(t, testState.pgc.Host)
	eng := state.NewEngineers(testState.logger, db)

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

	err := tests.WipeOutDB(testState.pgc.Host)
	if err != nil {
		t.Fatal("Fail to wipe out db", err)
	}
}

func TestEngineer_Authenticate(t *testing.T) {
	db := tests.NewDBConn(t, testState.pgc.Host)
	eng := state.NewEngineers(testState.logger, db)

	name := "kevin auth"
	email := "kevin_auth@test.com"
	password := "strong_1989"
	_, err := eng.Create(context.TODO(), name, email, password)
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

	err = tests.WipeOutDB(testState.pgc.Host)
	if err != nil {
		t.Fatal("Fail to wipe out db", err)
	}
}
