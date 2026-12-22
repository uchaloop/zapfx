package zapfx_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/uchaloop/zapfx"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestModule(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		cfg              zapfx.Config
		isCallerExpected bool
	}{
		{name: "default"},
		{name: "debug", cfg: zapfx.Config{Level: zap.DebugLevel}, isCallerExpected: true},
		{name: "explicit off", cfg: zapfx.Config{Level: zap.DebugLevel, IsCallerEnabled: new(false)}},
		{name: "explicit on", cfg: zapfx.Config{IsCallerEnabled: new(true)}, isCallerExpected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var logger *zap.Logger

			core, logs := observer.New(tt.cfg.Level)
			app := fx.New(
				fx.Supply(
					tt.cfg,
					[]zap.Option{zap.WrapCore(func(zapcore.Core) zapcore.Core { return core })},
				),

				zapfx.Module,

				fx.Populate(
					&logger,
				),
			)
			if err := app.Err(); err != nil {
				t.Fatal(err)
			}
			if len(logger.Name()) != 0 || logger.Level() != tt.cfg.Level {
				t.Fatal("unexpected application logger")
			}
			if (logs.Len() > 0) != (tt.cfg.Level == zap.DebugLevel) {
				t.Fatal("unexpected Fx event level")
			}
			for _, entry := range logs.TakeAll() {
				if entry.LoggerName != "fx" || entry.Level != zap.DebugLevel {
					t.Fatal(entry)
				}
			}
			logger.Error("application")
			entries := logs.All()
			if len(entries) != 1 {
				t.Fatal(entries)
			}

			entry := entries[0]
			if entry.Caller.Defined != tt.isCallerExpected || len(entry.Stack) != 0 {
				t.Fatal(entry)
			}
		})
	}
}

func TestProvidedOptions(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zap.InfoLevel)
	errStartup := errors.New("startup failure")
	app := fx.New(
		fx.Supply(
			zapfx.Config{},
		),

		zapfx.Module,

		fx.Module(
			"consumer",

			fx.Provide(
				func(cfg zapfx.Config) []zap.Option {
					return []zap.Option{
						zap.WrapCore(func(zapcore.Core) zapcore.Core { return core }),
						zap.Fields(zap.String("threshold", cfg.Level.String())),
					}
				},
			),

			fx.Invoke(
				func() error { return errStartup },
			),
		),
	)
	if !errors.Is(app.Err(), errStartup) {
		t.Fatal(app.Err())
	}
	failures := logs.FilterLevelExact(zap.ErrorLevel)
	for _, entry := range failures.All() {
		if entry.LoggerName != "fx" || entry.ContextMap()["threshold"] != "info" {
			t.Fatal(entry)
		}
	}
	entries := failures.FilterMessage("invoke failed").All()
	if len(entries) != 1 {
		t.Fatalf("expected one invoke failure, got %d", len(entries))
	}
	for _, field := range entries[0].Context {
		if field.Key != "error" || field.Type != zapcore.ErrorType {
			continue
		}
		if err, ok := field.Interface.(error); ok && errors.Is(err, errStartup) {
			return
		}
	}
	t.Fatal("invoke failure missing original startup error")
}

func TestIndependentApplications(t *testing.T) {
	t.Parallel()

	global := zap.L()
	makeApp := func(level zapcore.Level) *zap.Logger {
		var logger *zap.Logger

		app := fx.New(
			fx.Supply(
				zapfx.Config{Level: level},
			),

			zapfx.Module,

			fx.Populate(
				&logger,
			),
		)
		if err := app.Err(); err != nil {
			t.Fatal(err)
		}

		return logger
	}
	first, second := makeApp(zap.InfoLevel), makeApp(zap.WarnLevel)
	if first.Core().Enabled(zap.DebugLevel) || !first.Core().Enabled(zap.InfoLevel) {
		t.Fatal("expected info threshold")
	}
	if second.Core().Enabled(zap.InfoLevel) || !second.Core().Enabled(zap.WarnLevel) {
		t.Fatal("expected warn threshold")
	}
	if first == second || first.Level() != zap.InfoLevel || second.Level() != zap.WarnLevel || zap.L() != global {
		t.Fatal("logger state shared between applications")
	}
}

func TestFxEventFields(t *testing.T) {
	t.Parallel()

	errHook := errors.New("hook failed")
	tests := []struct {
		name              string
		errStart, errStop error
	}{
		{name: "success"},
		{name: "start failure", errStart: errHook},
		{name: "stop failure", errStop: errHook},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			core, logs := observer.New(zap.DebugLevel)
			app := fx.New(
				fx.Supply(
					zapfx.Config{Level: zap.DebugLevel},
					[]zap.Option{
						zap.WrapCore(func(zapcore.Core) zapcore.Core { return core }),
						zap.Fields(zap.String("component", "test")),
						zap.AddCaller(),
						zap.AddStacktrace(zap.DebugLevel),
					},
				),

				zapfx.Module,

				fx.Invoke(
					func(lc fx.Lifecycle, logger *zap.Logger) {
						logger.Info("application")
						logger.Named("http").Error("request")
						lc.Append(fx.Hook{
							OnStart: func(context.Context) error { return tt.errStart },
							OnStop:  func(context.Context) error { return tt.errStop },
						})
					},
				),
			)
			if err := app.Start(t.Context()); !errors.Is(err, tt.errStart) {
				t.Fatal(err)
			}
			if tt.errStart == nil {
				if err := app.Stop(t.Context()); !errors.Is(err, tt.errStop) {
					t.Fatal(err)
				}
			}

			var hooks, failures, origins, applicationLogs int

			for _, entry := range logs.All() {
				fields := entry.ContextMap()
				if fields["component"] != "test" {
					t.Fatal("missing inherited field")
				}
				if entry.LoggerName != "fx" {
					if !entry.Caller.Defined || len(entry.Stack) == 0 {
						t.Fatal("application diagnostics disabled", entry.LoggerName)
					}
					applicationLogs++
					continue
				}
				if entry.Caller.Defined || len(entry.Stack) != 0 {
					t.Fatalf("automatic Fx diagnostics on %q", entry.Message)
				}
				if entry.Message == "provided" && fields["stacktrace"] != nil {
					origins++
				}
				if strings.HasPrefix(entry.Message, "OnStart hook") || strings.HasPrefix(entry.Message, "OnStop hook") {
					hooks++
					if caller, ok := fields["caller"].(string); !ok || len(caller) == 0 {
						t.Fatal("missing Fx caller")
					}
					if entry.Level == zap.ErrorLevel && fields["error"] == errHook.Error() {
						failures++
					}
				}
			}
			wantHooks := 4
			if tt.errStart != nil {
				wantHooks = 2
			}
			wantFailures := 0
			if tt.errStart != nil || tt.errStop != nil {
				wantFailures = 1
			}
			if hooks != wantHooks || failures != wantFailures || origins == 0 || applicationLogs != 2 {
				t.Fatalf(
					"hooks=%d failures=%d origins=%d application logs=%d",
					hooks,
					failures,
					origins,
					applicationLogs,
				)
			}
		})
	}
}

func ExampleModule() {
	var logger *zap.Logger

	app := fx.New(
		fx.Supply(
			zapfx.Config{},
		),

		zapfx.Module,

		fx.Populate(
			&logger,
		),
	)
	if err := app.Err(); err != nil {
		fmt.Println(err)

		return
	}
	fmt.Println(logger.Level())
	// Output: info
}
