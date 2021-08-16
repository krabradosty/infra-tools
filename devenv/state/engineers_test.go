package state_test

import (
	"context"
	"github.com/Optherium/ecs-deployer/devenv/state"
	"github.com/Optherium/ecs-deployer/devenv/tests"
	"github.com/Optherium/ecs-deployer/foundation/log"
	"testing"
)

var dbc = tests.DBContainer{
	Image: "postgres:13-alpine",
	Port:  "5432",
	Args:  []string{"-e", "POSTGRES_PASSWORD=postgres"},
}

func TestEngineer(t *testing.T) {
	logger, err := log.Init(false)
	if err != nil {
		t.Fatal()
	}
	db := tests.NewUnit(t, dbc)
	eng := state.NewEngineer(logger, db)

	t.Log("Given the need to work with Engineer.")
	{
		t.Log("Create new engineer")
		{
			err := eng.Create(context.TODO(), "dima p", "pugachev@opt.com", "loxer")
			if err != nil {
				t.Fatal("fail to create new engineer: ", err)
			}
		}
	}
}
