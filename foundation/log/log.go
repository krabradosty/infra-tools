package log

import (
	"github.com/pkg/errors"
	"go.uber.org/zap"
)


func Init(structured bool) (*zap.SugaredLogger, error) {
	var err error
	var l *zap.Logger
	if structured {
		l, err = zap.NewProduction()
	} else {
		l, err = zap.NewDevelopment()
	}
	if err != nil {
		return nil, errors.Wrap(err, "fail to init logger")
	}
	return l.Sugar(), nil
}
