package zapfx_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/uchaloop/zapfx"
	"go.uber.org/zap"
)

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  zapfx.Config
		want []string
	}{
		{name: "zero"},
		{name: "mixed case", cfg: zapfx.Config{Format: "ElAsTiC"}},
		{name: "disabled", cfg: zapfx.Config{Buffer: zapfx.BufferConfig{Size: -1, FlushInterval: -1}}},
		{name: "defaults", cfg: zapfx.Config{Buffer: zapfx.BufferConfig{IsEnabled: true}}},
		{name: "invalid format", cfg: zapfx.Config{Format: "bad"}, want: []string{"unsupported log format"}},
		{
			name: "all errors",
			cfg: zapfx.Config{
				Format: "bad",
				Buffer: zapfx.BufferConfig{IsEnabled: true, Size: -1, FlushInterval: -1},
			},
			want: []string{"unsupported log format", "LOG_BUFFER_SIZE", "LOG_BUFFER_FLUSH_INTERVAL"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.cfg.Validate()
			if len(tt.want) == 0 {
				if err != nil {
					t.Fatal(err)
				}

				return
			}
			if err == nil {
				t.Fatal("expected validation error")
			}
			for _, field := range tt.want {
				if !strings.Contains(err.Error(), field) {
					t.Fatalf("missing %q in %v", field, err)
				}
			}
		})
	}
}

func TestConfigDefaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  zapfx.Config
	}{
		{name: "zero"},
		{
			name: "configured",
			cfg: zapfx.Config{
				Format:          zapfx.FormatElastic,
				Level:           zap.DebugLevel,
				IsCallerEnabled: new(true),
				Buffer:          zapfx.BufferConfig{IsEnabled: true, Size: 1024, FlushInterval: time.Minute},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := tt.cfg
			cfg.SetDefaults()
			want := tt.cfg
			want.Format = zapfx.FormatOpen
			want.Buffer.Size = 64 << 10
			want.Buffer.FlushInterval = time.Second
			if cfg != want || (cfg.IsCallerEnabled != nil && !*cfg.IsCallerEnabled) {
				t.Fatalf("got %+v, want %+v", cfg, want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, input string
		want        zapfx.Format
	}{
		{name: "empty", want: zapfx.FormatOpen},
		{name: "open", input: "Open", want: zapfx.FormatOpen},
		{name: "elastic", input: "ELASTIC", want: zapfx.FormatElastic},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var format zapfx.Format

			if err := format.UnmarshalText([]byte(tt.input)); err != nil || format != tt.want {
				t.Fatal(format, err)
			}
			raw, err := zapfx.Format(tt.input).MarshalText()
			if err != nil || string(raw) != string(tt.want) {
				t.Fatal(string(raw), err)
			}
		})
	}
}

func TestFormatDiagnostic(t *testing.T) {
	t.Parallel()

	const marker = "private-format-marker"

	t.Run("marshal", func(t *testing.T) {
		_, err := zapfx.Format(marker).MarshalText()
		checkFormatError(t, err, marker)
	})

	t.Run("unmarshal", func(t *testing.T) {
		format := zapfx.FormatElastic
		err := format.UnmarshalText([]byte(marker))
		checkFormatError(t, err, marker)
		if format != zapfx.FormatElastic {
			t.Fatal("invalid format changed destination")
		}
	})

	t.Run("validate", func(t *testing.T) {
		checkFormatError(t, zapfx.Config{Format: marker}.Validate(), marker)
	})
}

func checkFormatError(t *testing.T, err error, marker string) {
	t.Helper()

	if err == nil {
		t.Fatal("expected an unsupported format error")
	}
	msg := err.Error()
	if strings.Contains(msg, marker) || !strings.Contains(msg, "open or elastic") {
		t.Fatal("expected a format error listing only the supported profiles")
	}
}

func ExampleConfig_Validate() {
	cfg := zapfx.Config{
		Buffer: zapfx.BufferConfig{IsEnabled: true, Size: -1},
	}
	fmt.Println(cfg.Validate() != nil)
	// Output: true
}
