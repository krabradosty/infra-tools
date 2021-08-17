package state_test

import (
	"context"
	"github.com/Optherium/ecs-deployer/devenv/state"
	"github.com/Optherium/ecs-deployer/devenv/tests"
	"github.com/Optherium/ecs-deployer/foundation/log"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestInstances_List(t *testing.T) {
	logger, err := log.Init(false)
	if err != nil {
		t.Fatal()
	}
	db := tests.NewDBConn(t, dbc)
	eng := state.NewEngineers(logger, db)
	inst := state.NewInstances(logger, db)
	name := "kevin instance"
	email := "kevin_instance@test.com"
	password := "strong_1989"

	id, err := eng.Create(context.TODO(), name, email, password)
	require.Nil(t, err, "fail to create engineer")
	_, err = inst.Init(context.TODO(), "feature-1", id)
	require.Nil(t, err, "fail to init new instance")

	_, err = inst.List(context.TODO(), id)
	require.Nil(t, err, "fail to list instances")
}
