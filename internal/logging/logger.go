package logging

import (
	"fmt"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Format selects how log entries are written.
type Format string

// Supported formats.
const (
	FormatJSON    Format = "json"    // one JSON object per line, for log collection
	FormatConsole Format = "console" // human-readable, for local development
)

// timestampLayout is RFC 3339 with milliseconds. zap's production default is
// epoch seconds, which nobody can read in a terminal.
const timestampLayout = "2006-01-02T15:04:05.000Z07:00"

// Config describes the logger of one binary. Level and Format come from the
// binary's configuration; Component and Version are fixed by its main.
type Config struct {
	Level     string // debug, info, warn or error
	Format    Format
	Component string // portal, controller, agent or cli
	Version   string
}

// New builds the process-wide logger. The returned level can be changed while
// the process runs; it is also an http.Handler, which the long-running binaries
// mount at /loglevel on their operations listener.
//
// Callers should defer logger.Sync.
func New(cfg Config) (*zap.Logger, zap.AtomicLevel, error) {
	zapCfg, err := buildConfig(cfg)
	if err != nil {
		return nil, zap.AtomicLevel{}, err
	}
	// The development preset attaches stack traces from warn upwards. Both
	// formats use error, so that switching format does not change what is logged.
	logger, err := zapCfg.Build(zap.AddStacktrace(zapcore.ErrorLevel))
	if err != nil {
		return nil, zap.AtomicLevel{}, fmt.Errorf("build logger: %w", err)
	}
	return logger, zapCfg.Level, nil
}

// buildConfig translates cfg into zap's configuration. It is separate from New
// so that tests can redirect the output.
func buildConfig(cfg Config) (zap.Config, error) {
	level, err := parseLevel(cfg.Level)
	if err != nil {
		return zap.Config{}, err
	}

	var zapCfg zap.Config
	switch cfg.Format {
	case FormatJSON:
		zapCfg = zap.NewProductionConfig()
	case FormatConsole:
		zapCfg = zap.NewDevelopmentConfig()
	default:
		return zap.Config{}, fmt.Errorf("unknown log format %q: use %q or %q", cfg.Format, FormatJSON, FormatConsole)
	}

	zapCfg.Level = zap.NewAtomicLevelAt(level)
	zapCfg.OutputPaths = []string{"stderr"}
	zapCfg.ErrorOutputPaths = []string{"stderr"}
	zapCfg.EncoderConfig.EncodeTime = encodeTime
	zapCfg.EncoderConfig.EncodeDuration = zapcore.SecondsDurationEncoder
	// zap's production preset drops repeated messages. State transitions are
	// logged with constant messages, so sampling would lose exactly those.
	zapCfg.Sampling = nil
	zapCfg.InitialFields = map[string]any{
		keyComponent: cfg.Component,
		keyVersion:   cfg.Version,
	}
	return zapCfg, nil
}

// parseLevel accepts only the levels Nanaki uses. zap itself would also accept
// dpanic, panic and fatal, which as thresholds would hide every error.
func parseLevel(name string) (zapcore.Level, error) {
	switch name {
	case "debug":
		return zapcore.DebugLevel, nil
	case "info":
		return zapcore.InfoLevel, nil
	case "warn":
		return zapcore.WarnLevel, nil
	case "error":
		return zapcore.ErrorLevel, nil
	default:
		return 0, fmt.Errorf("unknown log level %q: use debug, info, warn or error", name)
	}
}

// encodeTime writes timestamps in UTC whatever the host's time zone is, so
// that lines from different clusters sort together.
func encodeTime(t time.Time, encoder zapcore.PrimitiveArrayEncoder) {
	encoder.AppendString(t.UTC().Format(timestampLayout))
}
