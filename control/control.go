package control

import (
	"context"
	"errors"
)

type Controller interface {
	Start(context.Context) string
	BuildReport() string
}

func GetDeployController(mode string, ctx context.Context) (ctrl Controller, err error) {
	switch mode {
	case "ecr":
		ctrl, err = NewRegistryControl(ctx)
		if err != nil {
			return nil, err
		}
		break
	case "ecs":
		ctrl = NewClusterControl()
		break
	default:
		return nil, errors.New("Unsupported controller mode: " + mode)
	}

	return ctrl, nil
}
