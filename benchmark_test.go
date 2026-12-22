package zapfx

import (
	"errors"
	"io"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type benchmarkFunc func(*testing.B)

func BenchmarkLogger(b *testing.B) {
	tests := []struct {
		name                                     string
		isCallerEnabled, isStackEnabled, isError bool
	}{
		{name: "Info"},
		{name: "Error", isError: true},
		{name: "Caller", isCallerEnabled: true},
		{name: "Stack", isCallerEnabled: true, isStackEnabled: true, isError: true},
	}

	for _, format := range []Format{FormatOpen, FormatElastic} {
		for _, tt := range tests {
			b.Run(string(format)+"/"+tt.name, func(b *testing.B) {
				logger := zap.New(
					zapcore.NewCore(
						zapcore.NewJSONEncoder(makeEncoderConfig(format)),
						zapcore.Lock(zapcore.AddSync(io.Discard)),
						zap.InfoLevel,
					),
					zap.WithCaller(tt.isCallerEnabled),
				).Named("product")
				if tt.isStackEnabled {
					logger = logger.WithOptions(zap.AddStacktrace(zap.ErrorLevel))
				}

				err := errors.New("timeout")
				write := func(*testing.B) {
					if tt.isError {
						logger.Error("failed", zap.Int("http.response.status_code", 500), zap.Error(err))

						return
					}
					logger.Info("done", zap.Int("id", 1), zap.Duration("duration", time.Second))
				}

				benchmarkOperation(b, func(*testing.B) benchmarkFunc { return write })
			})
		}
	}
}

func BenchmarkConfigValidate(b *testing.B) {
	tests := []struct {
		name            string
		cfg             Config
		isErrorExpected bool
	}{
		{name: "Zero"},
		{name: "Open", cfg: Config{Format: FormatOpen}},
		{name: "Elastic", cfg: Config{Format: FormatElastic, Buffer: BufferConfig{IsEnabled: true}}},
		{name: "MixedCase", cfg: Config{Format: "ElAsTiC", Buffer: BufferConfig{IsEnabled: true}}},
		{
			name: "Invalid",
			cfg: Config{
				Format: "bad",
				Buffer: BufferConfig{IsEnabled: true, Size: -1, FlushInterval: -1},
			},
			isErrorExpected: true,
		},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := tt.cfg.Validate(); (err != nil) != tt.isErrorExpected {
					b.Fatalf("unexpected validation result: %v", err)
				}
			}
		})
	}
}

func BenchmarkBuffer(b *testing.B) {
	modes := []struct {
		name       string
		isBuffered bool
	}{
		{name: "Direct"},
		{name: "Buffered", isBuffered: true},
	}

	data := make([]byte, 256)
	tests := []struct {
		name  string
		setup func(*buffer) benchmarkFunc
	}{
		{
			name: "Write",
			setup: func(w *buffer) benchmarkFunc {
				return func(b *testing.B) {
					if _, err := w.Write(data); err != nil {
						b.Error(err)
					}
				}
			},
		},
		{
			name: "Sync",
			setup: func(w *buffer) benchmarkFunc {
				return func(b *testing.B) {
					if err := w.Sync(); err != nil {
						b.Error(err)
					}
				}
			},
		},
		{
			name: "Info",
			setup: func(w *buffer) benchmarkFunc {
				logger := zap.New(
					zapcore.NewCore(zapcore.NewJSONEncoder(makeEncoderConfig(FormatOpen)), w, zap.InfoLevel),
				)
				fields := []zap.Field{zap.Int64("id", 123), zap.String("service", "example-api")}

				return func(*testing.B) { logger.Info("request completed", fields...) }
			},
		},
		{
			name: "WriteSync",
			setup: func(w *buffer) benchmarkFunc {
				return func(b *testing.B) {
					if _, err := w.Write(data); err != nil {
						b.Error(err)

						return
					}
					if err := w.Sync(); err != nil {
						b.Error(err)
					}
				}
			},
		},
	}

	for _, mode := range modes {
		for _, tt := range tests {
			b.Run(mode.name+"/"+tt.name, func(b *testing.B) {
				benchmarkOperation(b, func(b *testing.B) benchmarkFunc {
					return tt.setup(makeBenchmarkBuffer(b, mode.isBuffered, data))
				})
			})
		}
	}
}

func makeBenchmarkBuffer(b *testing.B, isBuffered bool, data []byte) *buffer {
	b.Helper()

	w := makeBuffer(BufferConfig{FlushInterval: time.Hour}, io.Discard)
	if isBuffered {
		w.start()
		b.Cleanup(func() {
			if err := w.stop(); err != nil {
				b.Error(err)
			}
		})
	}
	if _, err := w.Write(data); err != nil {
		b.Fatal(err)
	}
	if err := w.Sync(); err != nil {
		b.Fatal(err)
	}

	return w
}

func benchmarkOperation(b *testing.B, setup func(*testing.B) benchmarkFunc) {
	b.Run("Serial", func(b *testing.B) {
		run := setup(b)
		b.ReportAllocs()
		b.ResetTimer()

		for b.Loop() {
			run(b)
		}
	})

	b.Run("Parallel", func(b *testing.B) {
		run := setup(b)
		b.ReportAllocs()
		b.ResetTimer()

		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				run(b)
			}
		})
	})
}
