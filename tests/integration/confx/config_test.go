package confx_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/uchaloop/confmaker/v3"
	"github.com/uchaloop/confx"
	"github.com/uchaloop/zapfx"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestConfiguration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		env              map[string]string
		format           zapfx.Format
		level            zapcore.Level
		isCallerExpected bool
	}{
		{name: "defaults", format: zapfx.FormatOpen},
		{
			name:             "elastic",
			env:              map[string]string{"LOG_LEVEL": "debug", "LOG_FORMAT": "ElAsTiC"},
			format:           zapfx.FormatElastic,
			level:            zap.DebugLevel,
			isCallerExpected: true,
		},
		{
			name:   "override",
			env:    map[string]string{"LOG_LEVEL": "debug", "LOG_FORMAT": "", "LOG_CALLER_ENABLED": "false"},
			format: zapfx.FormatOpen,
			level:  zap.DebugLevel,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var (
				cfg    zapfx.Config
				logger *zap.Logger
			)

			core, logs := observer.New(tt.level)
			errStop := errors.New("stop failed")
			loader := confmaker.MakeLoader(confmaker.WithEnv(tt.env))
			handle := loader.Register[zapfx.Config]("")
			doc, err := loader.Manifest(confmaker.IncludeDefaults())
			if err != nil || len(doc.Configs) != 1 || len(doc.Problems) != 0 {
				t.Fatal(doc, err)
			}
			defaults := make(map[string]string)
			for _, v := range doc.Configs[0].Variables {
				defaults[v.Name] = v.Default.Text
			}
			if defaults["LOG_FORMAT"] != "open" {
				t.Fatal(defaults)
			}

			app := fx.New(
				confx.FromLoader(loader),
				confx.FromHandle(handle),

				fx.Supply(
					[]zap.Option{zap.WrapCore(func(zapcore.Core) zapcore.Core { return core })},
				),

				zapfx.Module,

				fx.Populate(
					&cfg,
					&logger,
				),
				fx.Invoke(
					func(lc fx.Lifecycle) {
						lc.Append(fx.Hook{OnStop: func(context.Context) error { return errStop }})
					},
				),
			)
			if err := app.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			if cfg.Format != tt.format || cfg.Level != tt.level {
				t.Errorf("unexpected configuration: %+v", cfg)
			}
			logger.Info("sample")
			records := logs.FilterMessage("sample").All()
			if len(records) != 1 || records[0].Caller.Defined != tt.isCallerExpected {
				t.Error(records)
			}
			if err := app.Stop(t.Context()); !errors.Is(err, errStop) {
				t.Fatal(err)
			}
			if logs.FilterMessage("OnStop hook failed").FilterLevelExact(zap.ErrorLevel).Len() != 1 {
				t.Fatal("missing Fx shutdown error")
			}
		})
	}
}

func TestInvalidEnvironment(t *testing.T) {
	t.Parallel()

	tests := []string{"LOG_LEVEL", "LOG_FORMAT", "LOG_CALLER_ENABLED"}
	for _, tt := range tests {
		t.Run(tt, func(t *testing.T) {
			t.Parallel()

			loader := confmaker.MakeLoader(confmaker.WithEnv(map[string]string{tt: "invalid"}))
			app := fx.New(
				confx.FromLoader(loader),
				confx.FromHandle(loader.Register[zapfx.Config]("")),

				zapfx.Module,
			)
			if err := app.Err(); err == nil || !strings.Contains(err.Error(), tt) {
				t.Fatalf("expected error for %s, got %v", tt, err)
			}
		})
	}
}

func TestCompositionValidation(t *testing.T) {
	t.Parallel()

	application := confx.Declare(
		confx.Module,
		confx.Provide[zapfx.Config](),
		confx.Options(
			confmaker.WithEnv(map[string]string{
				"LOG_BUFFER_ENABLED":        "true",
				"LOG_BUFFER_SIZE":           "-1",
				"LOG_BUFFER_FLUSH_INTERVAL": "-1s",
			}),
		),

		fx.NopLogger,
		fx.Invoke(
			func(zapfx.Config) { t.Fatal("invalid configuration reached the consumer") },
		),
	)
	err := fx.New(
		application,
	).Err()
	if cfgErr, isOK := errors.AsType[*confmaker.ConfigError](err); !isOK || cfgErr.Kind != confmaker.ErrorValidation {
		t.Fatalf("expected configuration validation failure, got %v", err)
	}
	for _, field := range []string{"LOG_BUFFER_SIZE", "LOG_BUFFER_FLUSH_INTERVAL"} {
		if !strings.Contains(err.Error(), field) {
			t.Fatalf("missing %q in %v", field, err)
		}
	}
}

func TestComposition(t *testing.T) {
	t.Parallel()

	var (
		cfg    zapfx.Config
		logger *zap.Logger
	)

	application := confx.Declare(
		confx.Module,
		confx.Provide[zapfx.Config](),
		confx.Options(
			confmaker.WithEnv(map[string]string{
				"LOG_FORMAT": "Elastic",
				"LOG_LEVEL":  "warn",
			}),
		),

		zapfx.Module,

		fx.Populate(
			&cfg,
			&logger,
		),
	)
	app := fx.New(
		application,
	)
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cfg.Format != zapfx.FormatElastic || cfg.Level != zap.WarnLevel || logger.Level() != zap.WarnLevel {
		t.Errorf("unexpected profile %q or level %v (logger %v)", cfg.Format, cfg.Level, logger.Level())
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
