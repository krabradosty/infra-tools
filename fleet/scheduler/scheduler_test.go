package scheduler

import (
	"context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"infra-tools/fleet/state"
	"infra-tools/fleet/tests"
	"infra-tools/foundation/docker"
	"infra-tools/foundation/log"
	"os"
	"testing"
)

const (
	DefaultReadinessTimeout = 1000
)

var testState struct {
	pgc    docker.Container
	logger *zap.SugaredLogger
}

func TestMain(t *testing.M) {
	// set up
	l, err := log.Init()
	if err != nil {
		panic(err)
	}
	testState.logger = l
	c, dbTeardown, err := tests.InitDB("../state/schema/")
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

func TestScheduler_EC2Stop(t *testing.T) {
	ctx := context.Background()
	db := tests.NewDBConn(t, testState.pgc.Host)
	inst := state.NewDevEnvInstances(testState.logger, db)
	ec2APIMock := tests.NewAwsEC2Mock(&tests.EC2MockRunnerSettings{Instances: inst, RunInstancesError: false, ChangeInstanceStateError: false})
	scheduler := NewScheduler(ec2APIMock, db, testState.logger)

	t.Run("Stops running instances", func(t *testing.T) {
		err := tests.SeedEC2StopScheduler(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to seed db", err)
		}
		scheduler.ec2StopRunning()
		out, err := inst.ListHumanByState(ctx, []state.InstanceState{state.InstanceStateStopped})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 3, len(out), "wrong size of the sopped instances")
	})

	t.Run("Does nothing when no running", func(t *testing.T) {
		scheduler.ec2StopRunning()
		out, err := inst.ListHumanByState(ctx, []state.InstanceState{state.InstanceStateStopped})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 3, len(out), "wrong size of the sopped instances")
		err = tests.WipeOutDB(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to wipe out db", err)
		}
	})

	t.Run("Fails instances when API responses with error", func(t *testing.T) {
		scheduler = NewScheduler(tests.NewAwsEC2Mock(&tests.EC2MockRunnerSettings{RunInstancesError: false, ChangeInstanceStateNotFoundError: true, Instances: inst}), db, testState.logger)
		err := tests.SeedEC2StopScheduler(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to seed db", err)
		}
		scheduler.ec2StopRunning()
		out, err := inst.ListHumanByState(ctx, []state.InstanceState{state.InstanceStateFailed})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 3, len(out), "wrong size of the failed instances")
	})

	t.Run("Does nothing when all failed", func(t *testing.T) {
		scheduler.ec2StopRunning()
		out, err := inst.ListHumanByState(ctx, []state.InstanceState{state.InstanceStateFailed})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 3, len(out), "wrong size of the failed instances")
		err = tests.WipeOutDB(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to wipe out db", err)
		}
	})

	t.Run("Does nothing with instances when API responses with unexpected error", func(t *testing.T) {
		scheduler = NewScheduler(tests.NewAwsEC2Mock(&tests.EC2MockRunnerSettings{RunInstancesError: false, ChangeInstanceStateError: true, Instances: inst}), db, testState.logger)
		err := tests.SeedEC2StopScheduler(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to seed db", err)
		}
		scheduler.ec2StopRunning()
		out, err := inst.ListHumanByState(ctx, []state.InstanceState{state.InstanceStateFailed})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 0, len(out), "wrong size of the failed instances")
		err = tests.WipeOutDB(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to wipe out db", err)
		}
	})
}

func TestScheduler_EC2Idle(t *testing.T) {
	ctx := context.Background()
	db := tests.NewDBConn(t, testState.pgc.Host)
	inst := state.NewDevEnvInstances(testState.logger, db)
	ec2APIMock := tests.NewAwsEC2Mock(&tests.EC2MockRunnerSettings{Instances: inst, RunInstancesError: false, ChangeInstanceStateError: false})
	scheduler := NewScheduler(ec2APIMock, db, testState.logger)

	t.Run("Cleans up only expired instances", func(t *testing.T) {
		err := tests.SeedEC2IdleScheduler(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to seed db", err)
		}
		scheduler.handleIdleEC2(DefaultReadinessTimeout)
		out, err := inst.ListByState(ctx, []state.InstanceState{state.InstanceStateTerminated, state.InstanceStateProvisioned, state.InstanceStateFailed})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 3, len(out), "wrong size of the idle instances")
		assert.Equal(t, state.InstanceStateFailed, out[0].State)
		assert.Equal(t, state.InstanceStateTerminated, out[1].State)
		assert.Equal(t, state.InstanceStateProvisioned, out[2].State)
		err = tests.WipeOutDB(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to wipe out db", err)
		}
	})

	t.Run("Skips cleanup when get transient error from AWS", func(t *testing.T) {
		scheduler = NewScheduler(tests.NewAwsEC2Mock(&tests.EC2MockRunnerSettings{RunInstancesError: false, ChangeInstanceStateError: true, Instances: inst}), db, testState.logger)
		err := tests.SeedEC2IdleScheduler(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to seed db", err)
		}
		scheduler.handleIdleEC2(DefaultReadinessTimeout)
		out, err := inst.ListByState(ctx, []state.InstanceState{state.InstanceStateTerminated, state.InstanceStateProvisioned, state.InstanceStateFailed})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 5, len(out), "wrong size of the idle instances")
		err = tests.WipeOutDB(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to wipe out db", err)
		}
	})

	t.Run("Cleans up expired and 'not found' instances when receives expected error from AWS", func(t *testing.T) {
		scheduler = NewScheduler(tests.NewAwsEC2Mock(&tests.EC2MockRunnerSettings{RunInstancesError: false, ChangeInstanceStateNotFoundError: true, Instances: inst}), db, testState.logger)
		err := tests.SeedEC2IdleScheduler(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to seed db", err)
		}
		scheduler.handleIdleEC2(DefaultReadinessTimeout)
		out, err := inst.ListByState(ctx, []state.InstanceState{state.InstanceStateTerminated, state.InstanceStateProvisioned, state.InstanceStateFailed})
		require.Nil(t, err, "fail to list instances")
		assert.Equal(t, 2, len(out), "wrong size of the idle instances")
		assert.Equal(t, state.InstanceStateTerminated, out[0].State, "wrong state")
		assert.Equal(t, state.InstanceStateProvisioned, out[1].State, "wrong state")
		err = tests.WipeOutDB(testState.pgc.Host)
		if err != nil {
			t.Fatal("Fail to wipe out db", err)
		}
	})
}
