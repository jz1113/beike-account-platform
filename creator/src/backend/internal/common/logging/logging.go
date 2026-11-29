// Package logging configures structured diagnostics on stderr. Application
// payloads and command stdout are deliberately outside this package.
package logging

import (
	"context"
	"io"
	"log/slog"
	"strings"

	requestcontext "beike.local/cloud/src/backend/internal/common/context"
)

func Configure(output io.Writer, level string) {
	var minimum slog.Level
	switch strings.ToLower(level) {
	case "debug":
		minimum = slog.LevelDebug
	case "warn":
		minimum = slog.LevelWarn
	case "error":
		minimum = slog.LevelError
	default:
		minimum = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: minimum})))
}

func From(ctx context.Context) *slog.Logger {
	logger := slog.Default()
	if id := requestcontext.RequestID(ctx); id != "" {
		logger = logger.With("request_id", id)
	}
	return logger
}
