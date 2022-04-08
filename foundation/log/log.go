package log

import (
	"context"
	"github.com/pkg/errors"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"os"
	"strings"
)

func Init() (*zap.SugaredLogger, error) {
	structured := false
	if os.Getenv("LOG_STRUCTURED") == "true" {
		structured = true
	}
	var level zapcore.Level
	switch strings.ToLower(os.Getenv("LOG_LEVEL")) {
	case "info":
		level = zapcore.InfoLevel
	case "warn":
		level = zapcore.WarnLevel
	case "error":
		level = zapcore.ErrorLevel
	default:
		level = zapcore.DebugLevel
	}

	var err error
	var l *zap.Logger
	if structured {
		l, err = buildProdLogger(level)
	} else {
		l, err = zap.NewDevelopment(zap.IncreaseLevel(level))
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

func buildProdLogger(level zapcore.Level) (*zap.Logger, error) {
	cfg := zap.Config{
		Level:       zap.NewAtomicLevelAt(level),
		Development: false,
		Sampling: &zap.SamplingConfig{
			Initial:    100,
			Thereafter: 100,
		},
		Encoding:         "json",
		EncoderConfig:    zap.NewProductionEncoderConfig(),
		OutputPaths:      []string{"stderr"},
		ErrorOutputPaths: []string{"stderr"},
	}

	return cfg.Build()
}
