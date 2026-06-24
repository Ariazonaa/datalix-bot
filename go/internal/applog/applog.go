// Package applog builds a configured slog.Logger from the LogConfig.
package applog

import (
	"io"
	"log/slog"
	"os"
	"strings"

	"datalixbot/internal/config"
)

// Setup returns a logger and a closer. When cfg.File is set, logs are written
// there (created/appended); otherwise to stderr. The closer flushes the file.
func Setup(cfg config.LogConfig) (*slog.Logger, func() error, error) {
	var w io.Writer = os.Stderr
	closer := func() error { return nil }

	if cfg.File != "" {
		// 0o600: logs carry request IDs and API error bodies — keep them
		// owner-only rather than world-readable on multi-user hosts.
		f, err := os.OpenFile(cfg.File, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, nil, err
		}
		w = f
		closer = f.Close
	}

	handler := slog.NewTextHandler(w, &slog.HandlerOptions{Level: parseLevel(cfg.Level)})
	return slog.New(handler), closer, nil
}

// parseLevel maps a config level string to a slog.Level (defaults to info).
func parseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
