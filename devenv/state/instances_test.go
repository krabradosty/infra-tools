package state_test

import (
	"context"
	"github.com/Optherium/ecs-deployer/devenv/state"
	"github.com/Optherium/ecs-deployer/devenv/tests"
	"github.com/Optherium/ecs-deployer/foundation/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestInstances(t *testing.T) {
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

	engineerID, err := eng.Create(context.TODO(), name, email, password)
	require.Nil(t, err, "fail to create engineer")
	instID, err := inst.Init(context.TODO(), "feature-1", engineerID)
	require.Nil(t, err, "fail to init new instance")
	_, err = inst.Get(context.TODO(), instID)
	require.Nil(t, err, "fail to get instance")

	err = inst.AddDetails(context.TODO(), instID, "i-sdsd123sd123", "10.1.1.12")
	require.Nil(t, err, "fail to add instance details")
	l, err := inst.List(context.TODO(), engineerID)
	require.Nil(t, err, "fail to list instances")
	assert.Equal(t, 1, len(l), "wrong size of the list of instances")
	count, err := inst.CountRunning(context.TODO(), engineerID)
	require.Nil(t, err, "fail to count instances")
	assert.Equal(t, 1, count, "wrong number of running instances")

	_, err = inst.Init(context.TODO(), "feature2", engineerID)
	require.Nil(t, err, "fail to init new instance")
	l, err = inst.List(context.TODO(), engineerID)
	require.Nil(t, err, "fail to list instances")
	assert.Equal(t, 2, len(l), "wrong size of the list of instances")
	count, err = inst.CountRunning(context.TODO(), engineerID)
	require.Nil(t, err, "fail to count instances")
	assert.Equal(t, 2, count, "wrong number of running instances")

	err = inst.UpdateState(context.TODO(), instID, "terminated")
	require.Nil(t, err, "fail to update instance state")
	l, err = inst.List(context.TODO(), engineerID)
	require.Nil(t, err, "fail to list instances")
	assert.Equal(t, 2, len(l), "wrong size of the list of instances")
	count, err = inst.CountRunning(context.TODO(), engineerID)
	require.Nil(t, err, "fail to count instances")
	assert.Equal(t, 1, count, "wrong number of running instances")

	fakeEngineerID := 99999999
	l, err = inst.List(context.TODO(), fakeEngineerID)
	require.Nil(t, err, "fail to list instances")
	assert.Equal(t, 0, len(l), "wrong size of the list of instances")
	count, err = inst.CountRunning(context.TODO(), fakeEngineerID)
	require.Nil(t, err, "fail to count instances")
	assert.Equal(t, 0, count, "wrong number of running instances")
	err = tests.WipeOutDB(dbc)
	if err != nil {
		t.Fatal("Fail to wipe out db", err)
	}
}
