package confx_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/uchaloop/confmaker/v3"
	"github.com/uchaloop/confx"
	"github.com/uchaloop/zapfx"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

type serverConfig struct {
	Port int `env:"PORT"`
}

func TestBufferLifecycle(t *testing.T) {
	if mode := os.Getenv("ZAPFX_TEST_CHILD"); len(mode) != 0 {
		runApplication(mode, os.Getenv("ZAPFX_TEST_FORMAT"))
		os.Exit(0)
	}

	t.Parallel()

	tests := []struct {
		name      string
		mode      string
		format    string
		loggerKey string
		exitCode  int
		stdout    []string
		stderr    string
	}{
		{name: "invalid log format", mode: "format", exitCode: 1, stderr: "LOG_FORMAT"},
		{name: "invalid domain config", mode: "domain", exitCode: 1, stderr: "PORT"},
		{name: "invoke failure", mode: "invoke", exitCode: 1, stdout: []string{"before-invoke", "start failed"}},
		{name: "start failure", mode: "start", exitCode: 1, stdout: []string{"before-start", "start failed"}},
		{name: "stop failure", mode: "stop", exitCode: 1, stdout: []string{"last-record", "stop failed"}},
		{
			name:      "clean shutdown",
			format:    "open",
			loggerKey: "logger",
			mode:      "success",
			exitCode:  0,
			stdout:    []string{"before-invoke", "before-start", "started", "last-record"},
		},
		{
			name:      "clean shutdown elastic",
			mode:      "success",
			format:    "elastic",
			loggerKey: "log.logger",
			exitCode:  0,
			stdout:    []string{"before-invoke", "before-start", "started", "last-record"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBufferLifecycle$")
			cmd.Env = append(os.Environ(), "ZAPFX_TEST_CHILD="+tt.mode, "ZAPFX_TEST_FORMAT="+tt.format)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err := cmd.Run()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tt.exitCode {
				t.Fatalf("exit %v, stdout %s, stderr %s", err, stdout.String(), stderr.String())
			}
			if len(tt.stderr) != 0 && (!strings.Contains(stderr.String(), tt.stderr) || stdout.Len() != 0) {
				t.Fatal(stdout.String(), stderr.String())
			}

			if tt.mode == "format" && strings.Contains(stderr.String(), "private-format-marker") {
				t.Fatal("invalid format value leaked to stderr")
			}

			messages := make(map[string]int)

			for line := range bytes.Lines(stdout.Bytes()) {
				var record map[string]any

				if err := json.Unmarshal(line, &record); err != nil {
					t.Fatalf("invalid log record: %v", err)
				}
				msg, ok := record["message"].(string)
				if !ok {
					t.Fatal(record)
				}
				if msg == "started" && len(tt.loggerKey) != 0 && record[tt.loggerKey] != "fx" {
					t.Fatalf("expected started event from fx, got %v", record)
				}
				messages[msg]++
			}
			for _, msg := range tt.stdout {
				if messages[msg] != 1 {
					t.Fatalf("expected %q once in %s", msg, stdout.String())
				}
			}
		})
	}
}

func runApplication(mode, format string) {
	env := map[string]string{
		"LOG_BUFFER_ENABLED":        "true",
		"LOG_BUFFER_SIZE":           "1048576",
		"LOG_BUFFER_FLUSH_INTERVAL": "1h",
	}
	if len(format) != 0 {
		env["LOG_FORMAT"] = format
		env["LOG_LEVEL"] = "debug"
	}
	switch mode {
	case "format":
		env["LOG_FORMAT"] = "private-format-marker"
	case "domain":
		env["PORT"] = "invalid"
	}

	loader := confmaker.MakeLoader(confmaker.WithEnv(env))
	fx.New(
		confx.FromLoader(loader),
		confx.FromHandle(loader.Register[zapfx.Config]("")),
		confx.FromHandle(loader.Register[serverConfig]("")),

		zapfx.Module,

		fx.Invoke(
			func(lc fx.Lifecycle, logger *zap.Logger, shutdown fx.Shutdowner, _ serverConfig, cfg zapfx.Config) error {
				if !cfg.Buffer.IsEnabled || cfg.Buffer.Size != 1048576 || cfg.Buffer.FlushInterval != time.Hour {
					return errors.New("unexpected buffer configuration")
				}
				logger.Info("before-invoke")
				if mode == "invoke" {
					return errors.New("invoke failure")
				}

				lc.Append(fx.Hook{
					OnStart: func(context.Context) error {
						logger.Info("before-start")
						if mode == "start" {
							return errors.New("start failure")
						}

						return shutdown.Shutdown()
					},
					OnStop: func(context.Context) error {
						logger.Info("last-record")
						if mode == "stop" {
							return errors.New("stop failure")
						}

						return nil
					},
				})

				return nil
			},
		),
	).Run()
}
