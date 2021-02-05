package control

import (
	"context"
	"errors"
)

type Controller interface {
	Start(context.Context) string
	BuildReport() string
}

func GetDeployController(mode string) (ctrl Controller, err error) {
	switch mode {
	case "ecr":
		ctrl, err = NewRegistryControl()
		if err != nil {
			return nil, err
		}
		break
	case "ecs":
		ctrl = NewClusterControl()
		break
	default:
		return nil, errors.New("Unsuported controller mode: " + mode)
	}

	return ctrl, nil
}
