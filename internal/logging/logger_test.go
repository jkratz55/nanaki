package logging

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestNew_ReturnsAdjustableLevel(t *testing.T) {
	logger, level, err := New(Config{Level: "info", Format: FormatJSON, Component: "portal", Version: "1.0.0"})
	require.NoError(t, err)
	assert.False(t, logger.Core().Enabled(zapcore.DebugLevel))

	// The level doubles as the /loglevel handler.
	request := httptest.NewRequest(http.MethodPut, "/loglevel", strings.NewReader(`{"level":"debug"}`))
	response := httptest.NewRecorder()
	level.ServeHTTP(response, request)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.True(t, logger.Core().Enabled(zapcore.DebugLevel), "raising the level must affect the running logger")
}

func TestNew_RejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{name: "unknown level", cfg: Config{Level: "loud", Format: FormatJSON}, wantErr: `unknown log level "loud"`},
		{name: "empty level", cfg: Config{Format: FormatJSON}, wantErr: `unknown log level ""`},
		{name: "level that hides errors", cfg: Config{Level: "fatal", Format: FormatJSON}, wantErr: `unknown log level "fatal"`},
		{name: "unknown format", cfg: Config{Level: "info", Format: "xml"}, wantErr: `unknown log format "xml"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := New(tt.cfg)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestBuildConfig_JSONOutput(t *testing.T) {
	lines := capture(t, Config{Level: "info", Format: FormatJSON, Component: "agent", Version: "1.2.3"}, func(logger *zap.Logger) {
		logger.Named("stream").Info("session connected", zap.Duration("backoff_seconds", 1500*time.Millisecond))
		logger.Error("send failed", zap.Error(os.ErrClosed))
	})
	require.Len(t, lines, 2)

	var info map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &info))
	assert.Equal(t, "info", info["level"])
	assert.Equal(t, "stream", info["logger"])
	assert.Equal(t, "session connected", info["msg"])
	assert.Equal(t, "agent", info["component"])
	assert.Equal(t, "1.2.3", info["version"])
	assert.InDelta(t, 1.5, info["backoff_seconds"], 0, "durations are encoded as seconds")
	assert.Contains(t, info["caller"], "logger_test.go")
	assert.Regexp(t, regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`), info["ts"])
	assert.NotContains(t, info, "stacktrace")

	var failure map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &failure))
	assert.Equal(t, os.ErrClosed.Error(), failure["error"])
	assert.Contains(t, failure, "stacktrace")
}

func TestBuildConfig_DoesNotSample(t *testing.T) {
	const repeated = 500

	lines := capture(t, Config{Level: "info", Format: FormatJSON}, func(logger *zap.Logger) {
		for range repeated {
			logger.Info("change request merged")
		}
	})

	assert.Len(t, lines, repeated)
}

func TestBuildConfig_ConsoleOutput(t *testing.T) {
	lines := capture(t, Config{Level: "debug", Format: FormatConsole, Component: "cli"}, func(logger *zap.Logger) {
		logger.Debug("request sent")
		logger.Warn("retrying")
	})

	require.Len(t, lines, 2, "a warning must not carry a stack trace")
	assert.Contains(t, lines[0], "request sent")
	assert.Contains(t, lines[1], "retrying")
}

func TestEncodeTime_ConvertsToUTC(t *testing.T) {
	zone := time.FixedZone("UTC-5", -5*60*60)
	encoder := zapcore.NewMapObjectEncoder()

	err := encoder.AddArray("times", zapcore.ArrayMarshalerFunc(func(array zapcore.ArrayEncoder) error {
		encodeTime(time.Date(2026, 12, 21, 10, 4, 5, 123_000_000, zone), array)
		return nil
	}))

	require.NoError(t, err)
	assert.Equal(t, []any{"2026-12-21T15:04:05.123Z"}, encoder.Fields["times"])
}

// capture runs write against a logger built from cfg and returns the lines it
// produced. It uses the real configuration and only redirects the output.
func capture(t *testing.T, cfg Config, write func(*zap.Logger)) []string {
	t.Helper()
	zapCfg, err := buildConfig(cfg)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "log")
	zapCfg.OutputPaths = []string{path}
	logger, err := zapCfg.Build(zap.AddStacktrace(zapcore.ErrorLevel))
	require.NoError(t, err)

	write(logger)
	require.NoError(t, logger.Sync())

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}
