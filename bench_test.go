package zapfx

import (
	"errors"
	"io"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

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

				benchmarkOperation(b, write)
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

	for _, mode := range modes {
		b.Run(mode.name, func(b *testing.B) {
			w := makeBuffer(BufferConfig{FlushInterval: time.Hour}, io.Discard)
			if mode.isBuffered {
				w.start()
				defer w.stop()
			}

			data := make([]byte, 256)
			if _, err := w.Write(data); err != nil {
				b.Fatal(err)
			}
			if err := w.Sync(); err != nil {
				b.Fatal(err)
			}

			logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(makeEncoderConfig(FormatOpen)), w, zap.InfoLevel))
			fields := []zap.Field{zap.Int64("id", 123), zap.String("service", "example-api")}
			tests := []struct {
				name string
				run  func(*testing.B)
			}{
				{
					name: "Write",
					run: func(b *testing.B) {
						if _, err := w.Write(data); err != nil {
							b.Error(err)
						}
					},
				},
				{
					name: "Sync",
					run: func(b *testing.B) {
						if err := w.Sync(); err != nil {
							b.Error(err)
						}
					},
				},
				{
					name: "Info",
					run:  func(*testing.B) { logger.Info("request completed", fields...) },
				},
			}
			for _, tt := range tests {
				b.Run(tt.name, func(b *testing.B) { benchmarkOperation(b, tt.run) })
			}
		})
	}
}

func benchmarkOperation(b *testing.B, run func(*testing.B)) {
	b.Run("Serial", func(b *testing.B) {
		b.ReportAllocs()

		for b.Loop() {
			run(b)
		}
	})

	b.Run("Parallel", func(b *testing.B) {
		b.ReportAllocs()

		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				run(b)
			}
		})
	})
}
