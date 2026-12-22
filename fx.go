// Package zapfx integrates zap with Fx and provides a JSON logger per application.
//
// [Module] routes Fx events through a child logger named "fx" and leaves
// the global zap logger unchanged. Optional buffering follows the Fx lifecycle.
package zapfx

import (
	"context"
	"fmt"
	"os"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Module provides one *[zap.Logger] per [fx.App]. Register it at the root
// with one [Config] and an optional slice of [zap.Option] values.
// Options apply in slice order after the configuration defaults.
//
// Fx manages the buffer. Each successful start activates a fresh buffer
// when enabled. When managing the lifecycle manually, wait for Start
// to return before calling Stop and for Stop to return before restarting.
var Module = fx.Options(
	fx.Module(
		"zapfx",

		fx.Provide(
			makeLogger,
		),

		fx.Invoke(
			registerBuffer,
		),
	),

	fx.WithLogger(
		makeEventLogger,
	),
)

type params struct {
	fx.In

	Config  Config
	Options []zap.Option `optional:"true"`
}

type eventLogger struct {
	fxevent.Logger
	buffer *buffer
}

func makeEventLogger(logger *zap.Logger, b *buffer) fxevent.Logger {
	l := &fxevent.ZapLogger{
		Logger: logger.Named("fx").WithOptions(
			zap.WithCaller(false),
			zap.AddStacktrace(zapcore.FatalLevel+1),
		),
	}
	l.UseLogLevel(zap.DebugLevel)

	if b == nil {
		return l
	}

	return &eventLogger{Logger: l, buffer: b}
}

func registerBuffer(lc fx.Lifecycle, b *buffer) {
	if b == nil {
		return
	}
	lc.Append(fx.Hook{
		OnStop: func(context.Context) error { return b.stop() },
	})
}

func (l *eventLogger) LogEvent(event fxevent.Event) {
	if _, ok := event.(*fxevent.Stopped); ok {
		if err := l.buffer.stop(); err != nil {
			fmt.Fprintln(os.Stderr, "failed to flush log buffer:", err)
		}
	}

	l.Logger.LogEvent(event)
	if started, ok := event.(*fxevent.Started); ok && started.Err == nil {
		l.buffer.start()
	}
}
