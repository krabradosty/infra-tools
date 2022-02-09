package log

import (
	"context"
	"github.com/pkg/errors"
	"go.opentelemetry.io/otel/trace"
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

// EnrichWithTrace returns new zap logger with attached TraceID
// There is an issue in Zap project for creating a native integration with tracing https://github.com/uber-go/zap/issues/654
// Alternatively, if we need more functionality we can use https://github.com/uptrace/opentelemetry-go-extra/tree/main/otelzap
func EnrichWithTrace(ctx context.Context, l *zap.SugaredLogger) *zap.SugaredLogger {
	span := trace.SpanFromContext(ctx).SpanContext()
	if span.HasTraceID() {
		l = l.With(zap.String("traceid", span.TraceID().String()))
	}
	return l
}
