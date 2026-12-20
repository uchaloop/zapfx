# zapfx

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**zapfx integrates [zap](https://github.com/uber-go/zap) with [Fx](https://github.com/uber-go/fx).** Each application gets a native `*zap.Logger` that writes JSON to stdout. A child logger named `fx` handles Fx events. Optional buffering follows the application lifecycle. The global zap logger stays unchanged.

[Installation](#installation) · [Quick start](#quick-start) · [Lifecycle](#lifecycle) · [Configuration](#configuration) · [Options](#options) · [Errors and diagnostics](#errors-and-diagnostics) · [Reference](#reference)

The core module requires Go 1.26.0 or later. The quick start and integration tests require Go 1.27.0 or later.

## Installation

```sh
go get github.com/uchaloop/zapfx
```

## Quick start

This example uses [confx](https://github.com/uchaloop/confx) to load environment variables. You can also [supply zapfx.Config directly through Fx](fx_test.go) without confx.
Add the example dependencies and save the program as `main.go`.

```sh
go get github.com/uchaloop/confx go.uber.org/fx go.uber.org/zap
```

```go
package main

import (
	"github.com/uchaloop/confx"
	"github.com/uchaloop/zapfx"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

var application = confx.Declare(
	confx.Module,
	confx.Provide[zapfx.Config](),

	zapfx.Module,

	fx.Invoke(
		func(logger *zap.Logger) {
			logger.Info("application initialized")
		},
	),
)

func main() {
	fx.New(
		application,
	).Run()
}
```

Run `LOG_FORMAT=open go run .` in the directory containing `main.go`. At the default log level, stdout shows one record with the current timestamp.

```json
{"level":"info","timestamp":"2026-01-01T12:00:00Z","message":"application initialized"}
```

Press Ctrl+C to stop. Run `LOG_FORMAT=elastic LOG_LEVEL=debug go run .` to see the Elastic profile, caller information and Fx events.

## Lifecycle

1. Register `zapfx.Module` at the application root. Fx resolves one `zapfx.Config` and an optional `[]zap.Option`.
2. zapfx creates the logger and its `fx` child. Startup logs go directly to stdout, including the `started` event at debug level.
3. Each successful start activates a fresh buffer if buffering is enabled.
4. The stop hook flushes pending records and restores direct writes for the remaining shutdown events.

When managing the lifecycle manually, wait for `Start` to return before calling `Stop` and for `Stop` to return before restarting. With `fx.App.Run`, components can request shutdown through `fx.Shutdowner`, even from an `OnStart` hook.

## Configuration

The following environment variables apply when loading `zapfx.Config` through confx.

| Variable | Default | Behavior |
| --- | --- | --- |
| `LOG_FORMAT` | `open` | Accepts `open` or `elastic` case-insensitively. Empty selects Open. Unknown values fail startup. |
| `LOG_LEVEL` | `info` | Minimum level, parsed by `zapcore.Level`. |
| `LOG_CALLER_ENABLED` | Automatic | Includes the caller at a configured level of debug. Set true or false to override. |
| `LOG_BUFFER_ENABLED` | `false` | Batch stdout writes after successful startup. |
| `LOG_BUFFER_SIZE` | `65536` | Buffer size in bytes (64 KiB by default). |
| `LOG_BUFFER_FLUSH_INTERVAL` | `1s` | Interval between flushes, for example `250ms` or `5s`. |

### JSON profiles

Open uses general-purpose JSON keys. Elastic uses a subset of Elastic Common Schema field names. Both profiles emit one JSON object per line with RFC3339Nano timestamps and nanosecond durations. Sampling and automatic stack traces are off by default.

| Field | Open | Elastic |
| --- | --- | --- |
| Timestamp | `timestamp` | `@timestamp` |
| Level | `level` | `log.level` |
| Message | `message` | `message` |
| Named logger | `logger` | `log.logger` |
| Caller | `source_location` (short path and line) | `log.origin` (object with `file.name`, `file.line` and optional `function`) |
| Automatic stack trace | `stack_trace` | `stack_trace` |

Both profiles preserve application fields such as `error` and `write_error`. Configure your log pipeline to normalize errors and add service metadata and the ECS version if required. Avoid reusing encoder keys in application fields.

### Buffering

Set `LOG_BUFFER_ENABLED=true` to batch writes. Zero size and interval select the defaults. Negative values fail startup when buffering is enabled.

Zap flushes periodically and when a write exceeds the remaining space. With buffering enabled, `logger.Sync()` drains pending records to stdout without requesting a filesystem sync. With buffering disabled, it calls the underlying stdout sync operation, which may return an error on a pipe or terminal.

If the stop context expires before the hook runs, the final Fx event triggers a fallback flush. Hook errors propagate through Fx. Fallback flush errors go to stderr. A blocked stdout can delay shutdown beyond its deadline. Forced termination can lose pending records.

## Options

Supply a single `[]zap.Option` at the root or export it from a module. Options apply in slice order after the configuration defaults. Insert the following option in `confx.Declare` alongside `zapfx.Module` in the quick start.

```go
fx.Supply(
	[]zap.Option{
		zap.AddStacktrace(zap.ErrorLevel),
	},
),
```

Replace `logger.Info("application initialized")` with `logger.Error("operation failed")` to see `stack_trace` on application records at error level and above.

Use `fx.Provide` for a constructor returning `[]zap.Option` when options depend on other components. Depending on the application logger here creates a cycle.

If you replace the core, manage the replacement’s buffers and shutdown in your application.

## Errors and diagnostics

`Config.Validate()` reports an unsupported format and invalid settings for an enabled buffer together. The format error lists the accepted profiles without repeating the supplied value.

Fx events use debug, and failures use error. The `fx` child logger keeps Fx’s own `caller` and `stacktrace` fields and disables automatic zap annotations for these two keys. Levels above error suppress these failure logs. If logger construction fails, Fx reports the failure through its fallback logger. Zap's internal diagnostics go to stderr by default.

zapfx preserves application fields. Keep credentials, tokens and other sensitive values out of messages, fields and errors.

## Reference

[API reference](fx.go) · [Zap options](https://pkg.go.dev/go.uber.org/zap#Option) · [Fx](https://pkg.go.dev/go.uber.org/fx) · [confx](https://github.com/uchaloop/confx) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md) · [MIT License](LICENSE)
