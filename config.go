package zapfx

import (
	"errors"
	"strings"
	"time"

	"github.com/uchaloop/validate"
	"go.uber.org/zap/zapcore"
)

var _ validate.Validator = Config{}

// Format selects the JSON field names used by the application logger.
type Format string

const (
	// FormatOpen uses general-purpose JSON keys.
	FormatOpen Format = "open"
	// FormatElastic uses a subset of Elastic Common Schema field names.
	FormatElastic Format = "elastic"
)

const (
	defaultBufferSize    = 64 << 10
	defaultFlushInterval = time.Second
)

// BufferConfig controls stdout buffering after successful startup.
// Zero size and interval select 64 KiB and one second respectively.
// Negative values are rejected only when buffering is enabled.
type BufferConfig struct {
	IsEnabled     bool          `env:"ENABLED" envDoc:"Buffer stdout after startup."`
	Size          int           `env:"SIZE" envDoc:"Buffer size in bytes."`
	FlushInterval time.Duration `env:"FLUSH_INTERVAL" envDoc:"Periodic flush interval."`
}

// Config controls the JSON profile, log level, caller information and buffering.
// Its zero value selects [FormatOpen], logs at info and above, and disables buffering.
// A nil IsCallerEnabled enables caller information only when Level is debug.
type Config struct {
	Buffer          BufferConfig  `env:"prefix=LOG_BUFFER_"`
	Level           zapcore.Level `env:"LOG_LEVEL" envDoc:"Minimum log level. Defaults to info."`
	Format          Format        `env:"LOG_FORMAT" envDoc:"JSON profile: open or elastic."`
	IsCallerEnabled *bool         `env:"LOG_CALLER_ENABLED" envDoc:"Include caller. Default: debug only."`
}

// UnmarshalText accepts case-insensitive profile names. Empty input selects
// [FormatOpen]. Unsupported input returns an error and leaves f unchanged.
func (f *Format) UnmarshalText(data []byte) error {
	format, err := Format(data).normalized()
	if err != nil {
		return err
	}

	*f = format

	return nil
}

// MarshalText returns the canonical lowercase profile name or an error
// for an unsupported format.
func (f Format) MarshalText() ([]byte, error) {
	format, err := f.normalized()
	if err != nil {
		return nil, err
	}

	return []byte(format), nil
}

func (f Format) normalized() (Format, error) {
	switch Format(strings.ToLower(string(f))) {
	case "", FormatOpen:
		return FormatOpen, nil
	case FormatElastic:
		return FormatElastic, nil
	default:
		return "", errors.New("unsupported log format, expected open or elastic")
	}
}

// SetDefaults overwrites Format, Buffer.Size and Buffer.FlushInterval with
// [FormatOpen], 64 KiB and one second. It leaves all other fields unchanged.
func (cfg *Config) SetDefaults() {
	cfg.Format = FormatOpen
	cfg.Buffer.Size = defaultBufferSize
	cfg.Buffer.FlushInterval = defaultFlushInterval
}

// Validate checks the JSON format and the settings of an enabled buffer.
// It returns all detected configuration errors without modifying cfg.
func (cfg Config) Validate() error {
	if _, err := cfg.resolve(); err != nil {
		return err
	}

	return nil
}

func (cfg Config) resolve() (Format, error) {
	var errs validate.Errors

	format, err := cfg.Format.normalized()
	if err != nil {
		errs.Add(err)
	}
	if cfg.Buffer.IsEnabled {
		errs.Require(cfg.Buffer.Size >= 0, "LOG_BUFFER_SIZE must not be negative")
		errs.Require(cfg.Buffer.FlushInterval >= 0, "LOG_BUFFER_FLUSH_INTERVAL must not be negative")
	}

	return format, errs.Err()
}
