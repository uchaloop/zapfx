package zapfx

import (
	"cmp"
	"io"
	"sync"
	"time"

	"go.uber.org/zap/zapcore"
)

const (
	defaultBufferSize    = 64 << 10
	defaultFlushInterval = time.Second
)

type buffer struct {
	mu     sync.Mutex
	direct zapcore.WriteSyncer
	cfg    BufferConfig
	batch  *zapcore.BufferedWriteSyncer
}

func makeBuffer(cfg BufferConfig, out io.Writer) *buffer {
	cfg.Size = cmp.Or(cfg.Size, defaultBufferSize)
	cfg.FlushInterval = cmp.Or(cfg.FlushInterval, defaultFlushInterval)

	return &buffer{
		direct: zapcore.AddSync(struct{ io.Writer }{Writer: out}),
		cfg:    cfg,
	}
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.batch == nil {
		return b.direct.Write(p)
	}

	return b.batch.Write(p)
}

func (b *buffer) Sync() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.batch == nil {
		return b.direct.Sync()
	}

	return b.batch.Sync()
}

func (b *buffer) start() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.batch != nil {
		return
	}

	b.batch = &zapcore.BufferedWriteSyncer{
		WS:            b.direct,
		Size:          b.cfg.Size,
		FlushInterval: b.cfg.FlushInterval,
	}
}

func (b *buffer) stop() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.batch == nil {
		return nil
	}

	batch := b.batch

	b.batch = nil

	return batch.Stop()
}
