package zapfx

import (
	"os"
	"path"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type origin zapcore.EntryCaller

func makeLogger(p params) (*zap.Logger, *buffer, error) {
	format, err := p.Config.resolve()
	if err != nil {
		return nil, nil, err
	}

	isCallerEnabled := p.Config.Level == zap.DebugLevel
	if p.Config.IsCallerEnabled != nil {
		isCallerEnabled = *p.Config.IsCallerEnabled
	}

	var (
		b   *buffer
		out zapcore.WriteSyncer
	)

	if p.Config.Buffer.IsEnabled {
		b = makeBuffer(p.Config.Buffer, os.Stdout)
		out = b
	} else {
		out = zapcore.Lock(os.Stdout)
	}

	logger := zap.New(
		zapcore.NewCore(
			zapcore.NewJSONEncoder(makeEncoderConfig(format)),
			out,
			p.Config.Level,
		),
		zap.WithCaller(isCallerEnabled),
	)
	if len(p.Options) == 0 {
		return logger, b, nil
	}

	return logger.WithOptions(p.Options...), b, nil
}

func makeEncoderConfig(format Format) zapcore.EncoderConfig {
	cfg := zapcore.EncoderConfig{
		TimeKey:        "timestamp",
		LevelKey:       "level",
		MessageKey:     "message",
		NameKey:        "logger",
		CallerKey:      "source_location",
		StacktraceKey:  "stack_trace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.RFC3339NanoTimeEncoder,
		EncodeDuration: zapcore.NanosDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	if format == FormatElastic {
		cfg.TimeKey = "@timestamp"
		cfg.LevelKey = "log.level"
		cfg.NameKey = "log.logger"
		cfg.CallerKey = "log.origin"
		cfg.EncodeCaller = encodeOrigin
	}

	return cfg
}

func (o origin) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("file.name", path.Base(o.File))
	enc.AddInt("file.line", o.Line)
	if len(o.Function) > 0 {
		enc.AddString("function", o.Function)
	}

	return nil
}

func encodeOrigin(caller zapcore.EntryCaller, enc zapcore.PrimitiveArrayEncoder) {
	array, ok := enc.(zapcore.ArrayEncoder)
	if !ok {
		zapcore.ShortCallerEncoder(caller, enc)

		return
	}

	_ = array.AppendObject(origin(caller))
}
