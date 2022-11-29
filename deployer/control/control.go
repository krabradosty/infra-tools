package control

import (
	"context"
	"errors"
)

// Controller is supposed to be used in main() function for starting application in different modes
type Controller interface {
	Start(context.Context) (string, int)
	BuildReport() string
}

func GetRunController(ctx context.Context, mode string) (ctrl Controller, err error) {
	switch mode {
	case "ecr":
		ctrl, err = NewRegistryControl(ctx)
		if err != nil {
			return nil, err
		}
	case "ecs":
		ctrl, err = NewEcsControl(ctx, false)
		if err != nil {
			return nil, err
		}
	case "ecs_declarative":
		ctrl, err = NewEcsControl(ctx, true)
		if err != nil {
			return nil, err
		}
	case "ecs_migrations":
		ctrl, err = NewEcsMigrationsControl(ctx)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("Unsupported controller mode: " + mode)
	}

	return ctrl, nil
}
