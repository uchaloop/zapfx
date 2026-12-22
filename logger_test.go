package zapfx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type shortOrigin struct {
	zapcore.PrimitiveArrayEncoder
	value string
}

func (o *shortOrigin) AppendString(value string) { o.value = value }

func TestJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		format                         Format
		timestamp, level, name, caller string
	}{
		{format: FormatOpen, timestamp: "timestamp", level: "level", name: "logger", caller: "source_location"},
		{format: FormatElastic, timestamp: "@timestamp", level: "log.level", name: "log.logger", caller: "log.origin"},
	}

	for _, tt := range tests {
		t.Run(string(tt.format), func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer

			core := zapcore.NewCore(
				zapcore.NewJSONEncoder(makeEncoderConfig(tt.format)),
				zapcore.AddSync(&output),
				zap.InfoLevel,
			)
			logger := zap.New(core, zap.AddCaller(), zap.AddStacktrace(zap.ErrorLevel)).Named("test")
			logger.Error(
				"failed",
				zap.Error(errors.New("timeout")),
				zap.NamedError("write_error", errors.New("closed")),
				zap.Duration("event.duration", time.Second),
			)

			var record map[string]any

			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			timestamp, ok := record[tt.timestamp].(string)
			if !ok {
				t.Fatalf("expected string field %q", tt.timestamp)
			}
			if _, err := time.Parse(time.RFC3339Nano, timestamp); err != nil {
				t.Fatal(err)
			}

			expected := map[string]any{
				tt.level:         "error",
				"message":        "failed",
				tt.name:          "test",
				"error":          "timeout",
				"write_error":    "closed",
				"event.duration": float64(time.Second),
			}
			for key, want := range expected {
				if got := record[key]; got != want {
					t.Errorf("%s = %v, want %v", key, got, want)
				}
			}
			stack, ok := record["stack_trace"].(string)
			if !ok || len(stack) == 0 {
				t.Fatal("unexpected stack or caller fields", record)
			}
			for _, key := range []string{"stacktrace", "caller"} {
				if _, ok := record[key]; ok {
					t.Fatalf("unexpected field %q", key)
				}
			}
			if tt.format == FormatElastic {
				location, ok := record[tt.caller].(map[string]any)
				if !ok || location["file.name"] != "logger_test.go" {
					t.Fatal(record)
				}
				line, ok := location["file.line"].(float64)
				if !ok || line <= 0 {
					t.Fatal(location)
				}
				function, ok := location["function"].(string)
				if !ok || !strings.Contains(function, "TestJSON") {
					t.Fatal(location)
				}
			} else if caller, ok := record[tt.caller].(string); !ok || !strings.Contains(caller, "logger_test.go:") {
				t.Fatal(caller)
			}

			output.Reset()
			zap.New(core).Info("disabled")
			var plain map[string]any

			if err := json.Unmarshal(output.Bytes(), &plain); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"source_location", "log.origin", "stack_trace", "stacktrace", "caller"} {
				if _, ok := plain[key]; ok {
					t.Fatalf("unexpected field %q", key)
				}
			}
		})
	}
}

func TestInvalidLoggerFormat(t *testing.T) {
	t.Parallel()

	if _, _, err := makeLogger(params{Config: Config{Format: "bad"}}); err == nil {
		t.Fatal("accepted invalid config")
	}
}

func TestConcurrentFields(t *testing.T) {
	t.Parallel()

	tests := []Format{FormatOpen, FormatElastic}
	for _, tt := range tests {
		logger := zap.New(
			zapcore.NewCore(zapcore.NewJSONEncoder(makeEncoderConfig(tt)), zapcore.AddSync(io.Discard), zap.InfoLevel),
			zap.AddCaller(),
		)
		fields := []zap.Field{zap.NamedError("write_error", errors.New("closed"))}

		var group sync.WaitGroup

		for range 8 {
			group.Go(func() { logger.Error("failed", fields...) })
		}
		group.Wait()
		if fields[0].Key != "write_error" || fields[0].Type != zapcore.ErrorType {
			t.Fatal(fields)
		}
	}
}

func TestOriginFallback(t *testing.T) {
	t.Parallel()

	var enc shortOrigin

	encodeOrigin(zapcore.EntryCaller{Defined: true, File: "/tmp/product/service.go", Line: 42}, &enc)
	if enc.value != "product/service.go:42" {
		t.Fatal(enc.value)
	}
}
