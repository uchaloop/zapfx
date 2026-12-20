package zapfx

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type recoveringWriter struct {
	bytes.Buffer
}

func (w *recoveringWriter) Write(p []byte) (int, error) {
	if bytes.Equal(p, []byte("fail")) {
		return 0, io.ErrClosedPipe
	}

	return w.Buffer.Write(p)
}

func TestBufferConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		cfg             BufferConfig
		isErrorExpected bool
	}{
		{name: "disabled", cfg: BufferConfig{Size: -1, FlushInterval: -1}},
		{name: "size", cfg: BufferConfig{IsEnabled: true, Size: -1}, isErrorExpected: true},
		{name: "interval", cfg: BufferConfig{IsEnabled: true, FlushInterval: -1}, isErrorExpected: true},
		{name: "defaults", cfg: BufferConfig{IsEnabled: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, b, err := makeLogger(params{Config: Config{Buffer: tt.cfg}})
			if (err != nil) != tt.isErrorExpected || (b != nil) != (tt.cfg.IsEnabled && !tt.isErrorExpected) {
				t.Fatal(b, err)
			}
			if b != nil && (b.cfg.Size != 65536 || b.cfg.FlushInterval != time.Second) {
				t.Fatal(b)
			}
		})
	}
}

func TestBuffer(t *testing.T) {
	t.Parallel()

	app, logger, out := makeBufferedApp(t)
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkStoppedBuffer(t, logger, out)
}

func TestBufferCanceledStop(t *testing.T) {
	t.Parallel()

	app, logger, out := makeBufferedApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := app.Stop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkStoppedBuffer(t, logger, out)
}

func TestBufferConcurrentStop(t *testing.T) {
	t.Parallel()

	const (
		workers = 5
		records = 100
	)

	var wg sync.WaitGroup

	gate := make(chan struct{})
	ready := make(chan struct{}, workers)
	app, logger, out := makeBufferedApp(
		t,
		fx.Invoke(
			func(lc fx.Lifecycle) {
				lc.Append(fx.Hook{
					OnStop: func(context.Context) error {
						close(gate)
						for range workers {
							<-ready
						}

						return nil
					},
				})
			},
		),
	)
	for range workers {
		wg.Go(func() {
			<-gate
			logger.Info("concurrent")
			ready <- struct{}{}
			for range records - 1 {
				logger.Info("concurrent")
			}
		})
	}
	err := app.Stop(t.Context())
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
	checkStoppedBuffer(t, logger, out)
	if bytes.Count(out.Bytes(), []byte("concurrent")) != workers*records {
		t.Fatal("lost concurrent logs")
	}
}

func makeBufferedApp(t *testing.T, opts ...fx.Option) (*fx.App, *zap.Logger, *bytes.Buffer) {
	t.Helper()

	var out bytes.Buffer

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, &out)
	t.Cleanup(func() {
		if err := b.stop(); err != nil {
			t.Error(err)
		}
	})
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(makeEncoderConfig(FormatOpen)), b, zap.InfoLevel))
	app := fx.New(
		fx.Supply(
			b,
			logger,
		),

		fx.WithLogger(
			makeEventLogger,
		),
		fx.Invoke(
			registerBuffer,
		),
		fx.Options(
			opts...,
		),
	)
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	logger.Error("explicit")
	if out.Len() != 0 {
		t.Fatal("premature flush")
	}
	if err := logger.Sync(); err != nil {
		t.Fatal(err)
	}
	if bytes.Count(out.Bytes(), []byte("explicit")) != 1 {
		t.Fatal(out.String())
	}

	logger.Info("pending")
	if bytes.Contains(out.Bytes(), []byte("pending")) {
		t.Fatal("premature flush")
	}

	return app, logger, &out
}

func checkStoppedBuffer(t *testing.T, logger *zap.Logger, out *bytes.Buffer) {
	t.Helper()

	if bytes.Count(out.Bytes(), []byte("pending")) != 1 {
		t.Fatal(out.String())
	}
	logger.Info("after-stop")
	if !bytes.Contains(out.Bytes(), []byte("after-stop")) {
		t.Fatal(out.String())
	}
}

func TestPeriodicFlush(t *testing.T) {
	t.Parallel()

	r, w := io.Pipe()
	defer w.Close()

	b := makeBuffer(BufferConfig{FlushInterval: time.Millisecond}, w)
	defer b.stop()
	defer r.Close()

	for range 2 {
		var data [4]byte

		b.start()
		done := make(chan error, 1)
		go func() {
			_, err := io.ReadFull(r, data[:])
			done <- err
		}()
		if _, err := b.Write([]byte("test")); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil || string(data[:]) != "test" {
				t.Fatal(data, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("flush timed out")
		}
		if err := b.stop(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFlushError(t *testing.T) {
	t.Parallel()

	r, w := io.Pipe()
	r.Close()
	defer w.Close()

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, w)
	app := fx.New(
		fx.NopLogger,

		fx.Supply(
			b,
		),
		fx.Invoke(
			registerBuffer,
		),
	)
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.start()
	if _, err := b.Write([]byte("record")); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(t.Context()); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if err := b.stop(); err != nil {
		t.Fatal(err)
	}
}

func TestBufferCapacity(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	b := makeBuffer(BufferConfig{Size: 4, FlushInterval: time.Hour}, &out)
	b.start()
	defer b.stop()

	if _, err := b.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("de")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "abc" {
		t.Fatal(out.String())
	}
	if err := b.stop(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "abcde" {
		t.Fatal(out.String())
	}
	b.start()
	if _, err := b.Write([]byte("f")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "abcde" {
		t.Fatal(out.String())
	}
	if err := b.stop(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "abcdef" {
		t.Fatal(out.String())
	}
}

func TestBufferRestart(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, &out)
	defer b.stop()

	errStartup := errors.New("startup failed")
	isFirst := true
	app := fx.New(
		fx.Supply(
			b,
			zap.NewNop(),
		),

		fx.WithLogger(
			makeEventLogger,
		),
		fx.Invoke(
			registerBuffer,
			func(lc fx.Lifecycle) {
				lc.Append(fx.Hook{
					OnStart: func(context.Context) error {
						if _, err := b.Write([]byte("start")); err != nil {
							return err
						}
						if out.String() != "start" {
							return errors.New("startup record was buffered")
						}
						if isFirst {
							isFirst = false

							return errStartup
						}

						return nil
					},
				})
			},
		),
	)
	if err := app.Start(t.Context()); !errors.Is(err, errStartup) {
		t.Fatal(err)
	}
	if b.batch != nil {
		t.Fatal("buffer active after failed start")
	}

	for range 2 {
		out.Reset()
		if err := app.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Write([]byte("pending")); err != nil {
			t.Fatal(err)
		}
		if out.String() != "start" {
			t.Fatal(out.String())
		}
		if err := app.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Write([]byte("end")); err != nil {
			t.Fatal(err)
		}
		if out.String() != "startpendingend" {
			t.Fatal(out.String())
		}
	}
}

func TestBufferRecovery(t *testing.T) {
	t.Parallel()

	var out recoveringWriter

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, &out)
	defer b.stop()

	b.start()
	if _, err := b.Write([]byte("fail")); err != nil {
		t.Fatal(err)
	}
	b.start()
	if err := b.stop(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if err := b.stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("direct")); err != nil {
		t.Fatal(err)
	}
	b.start()
	if _, err := b.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "direct" {
		t.Fatal(out.String())
	}
	if err := b.Sync(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "directnew" {
		t.Fatal(out.String())
	}
}

func TestBufferConcurrentRestart(t *testing.T) {
	t.Parallel()

	const (
		workers = 8
		records = 2000
		cycles  = 100
	)

	var (
		out bytes.Buffer
		wg  sync.WaitGroup
	)

	b := makeBuffer(BufferConfig{Size: 257, FlushInterval: time.Millisecond}, &out)
	defer b.stop()

	for cycle := range cycles {
		b.start()
		ready := make(chan struct{}, workers)
		for worker := range workers {
			wg.Go(func() {
				var data [8]byte

				for i := range records / cycles {
					id := worker*records + cycle*(records/cycles) + i
					binary.BigEndian.PutUint64(data[:], uint64(id))
					if _, err := b.Write(data[:]); err != nil {
						t.Error(err)
					}
					if i == 0 {
						ready <- struct{}{}
					}
				}
			})
		}
		for range workers {
			<-ready
		}
		if err := b.Sync(); err != nil {
			t.Error(err)
		}
		if err := b.stop(); err != nil {
			t.Error(err)
		}
		wg.Wait()
	}
	if out.Len() != workers*records*8 {
		t.Fatalf("unexpected byte count: %d", out.Len())
	}

	var seen [workers * records]bool

	for out.Len() > 0 {
		id := binary.BigEndian.Uint64(out.Next(8))
		if id >= workers*records || seen[id] {
			t.Fatalf("invalid or duplicate record: %d", id)
		}
		seen[id] = true
	}
}

func TestBufferCanceledStart(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, &out)
	defer b.stop()

	done := make(chan struct{})
	app := fx.New(
		fx.Supply(
			b,
			zap.NewNop(),
		),

		fx.WithLogger(
			makeEventLogger,
		),
		fx.Invoke(
			registerBuffer,
			func(lc fx.Lifecycle) {
				lc.Append(fx.Hook{
					OnStart: func(context.Context) error {
						defer close(done)
						if _, err := b.Write([]byte("startup")); err != nil {
							return err
						}
						cancel()

						return context.Canceled
					},
				})
			},
		),
	)
	if err := app.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	<-done
	if out.String() != "startup" {
		t.Fatal("missing startup record")
	}
}

func TestBufferStarted(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, &out)
	defer b.stop()

	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(makeEncoderConfig(FormatOpen)), b, zap.DebugLevel))
	app := fx.New(
		fx.Supply(
			b,
			logger,
		),

		fx.WithLogger(
			makeEventLogger,
		),
		fx.Invoke(
			registerBuffer,
		),
	)
	for range 2 {
		if err := logger.Sync(); err != nil {
			t.Fatal(err)
		}
		if err := app.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		logger.Info("pending")
		if bytes.Count(out.Bytes(), []byte(`"message":"started"`)) != 1 {
			t.Fatal(out.String())
		}
		if bytes.Contains(out.Bytes(), []byte("pending")) {
			t.Fatal(out.String())
		}
		if err := app.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := logger.Sync(); err != nil {
			t.Fatal(err)
		}
		if bytes.Count(out.Bytes(), []byte("pending")) != 1 {
			t.Fatal(out.String())
		}
		out.Reset()
	}
}

func TestBufferFallbackError(t *testing.T) {
	var out recoveringWriter

	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()

	original := os.Stderr

	os.Stderr = stderr
	defer func() { os.Stderr = original }()

	b := makeBuffer(BufferConfig{FlushInterval: time.Hour}, &out)
	defer b.stop()

	events := makeEventLogger(zap.NewNop(), b)
	events.LogEvent(&fxevent.Started{})
	if _, err := b.Write([]byte("fail")); err != nil {
		t.Fatal(err)
	}
	events.LogEvent(&fxevent.Stopped{})
	events.LogEvent(&fxevent.Stopped{})
	if _, err := b.Write([]byte("direct")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "direct" {
		t.Fatal(out.String())
	}

	data, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(data, []byte(io.ErrClosedPipe.Error())) != 1 {
		t.Fatalf("unexpected fallback diagnostics: %q", data)
	}
}
