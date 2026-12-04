package logger

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"avito-ai-host/internal/config"
	"avito-ai-host/internal/filesystem"
)

func New(cfg *config.AppConfig) (*os.File, error) {
	writers := make([]io.Writer, 0, 2)
	var logFile *os.File

	if cfg.LogConfig.Console {
		writers = append(writers, os.Stdout)
	}

	if cfg.LogConfig.File {
		logDir := filepath.Join(
			filesystem.BaseDir("config.yaml"),
			cfg.LogConfig.Folder,
		)
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			return nil, fmt.Errorf("create log directory: %w", err)
		}

		fileName := fmt.Sprintf(
			"%s_%s.log",
			cfg.AppName,
			time.Now().Format("20060102_150405"),
		)
		filePath := filepath.Join(logDir, fileName)

		file, err := os.OpenFile(
			filePath,
			os.O_CREATE|os.O_WRONLY|os.O_APPEND,
			0o644,
		)
		if err != nil {
			return nil, fmt.Errorf("open log file: %w", err)
		}
		logFile = file
		writers = append(writers, file)
	}

	if len(writers) == 0 {
		writers = append(writers, os.Stdout)
	}

	handler := slog.NewTextHandler(
		io.MultiWriter(writers...),
		&slog.HandlerOptions{Level: parseLevel(cfg.LogConfig.Level)},
	)
	slog.SetDefault(slog.New(handler))
	return logFile, nil
}

func parseLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
