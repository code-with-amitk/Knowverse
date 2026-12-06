package observability

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

type LoggingConfig struct {
	Backend      string `json:"backend"`
	FilePath     string `json:"file_path"`
	Level        string `json:"level"`
	LogQueryText bool   `json:"log_query_text"`
}

func LoadLoggingConfig(path string) (LoggingConfig, error) {
	file, err := os.Open(path)
	if err != nil {
		return LoggingConfig{}, fmt.Errorf("open logging config %q: %w", path, err)
	}
	defer file.Close()

	var config LoggingConfig
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return LoggingConfig{}, fmt.Errorf("decode logging config %q: %w", path, err)
	}
	if err := config.Validate(); err != nil {
		return LoggingConfig{}, fmt.Errorf("validate logging config %q: %w", path, err)
	}
	return config, nil
}

func (c LoggingConfig) Validate() error {
	switch c.Backend {
	case "file", "stdout", "both":
	default:
		return errors.New("logging backend must be file, stdout, or both")
	}
	if (c.Backend == "file" || c.Backend == "both") && strings.TrimSpace(c.FilePath) == "" {
		return errors.New("file_path is required for file logging")
	}
	switch strings.ToLower(c.Level) {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("logging level must be debug, info, warn, or error")
	}
	return nil
}

func NewLogger(config LoggingConfig) (*slog.Logger, func() error, error) {
	if err := config.Validate(); err != nil {
		return nil, nil, err
	}
	var writer io.Writer
	var closeFile func() error
	switch config.Backend {
	case "stdout":
		writer = os.Stdout
	case "file", "both":
		parent := filepath.Dir(config.FilePath)
		if parent != "." {
			if err := os.MkdirAll(parent, 0700); err != nil {
				return nil, nil, fmt.Errorf("create log directory: %w", err)
			}
		}
		file, err := os.OpenFile(config.FilePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return nil, nil, fmt.Errorf("open log file %q: %w", config.FilePath, err)
		}
		closeFile = file.Close
		writer = file
		if config.Backend == "both" {
			writer = io.MultiWriter(os.Stdout, file)
		}
	}
	level := slog.LevelInfo
	switch strings.ToLower(config.Level) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	logger := slog.New(slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: level}))
	if closeFile == nil {
		closeFile = func() error { return nil }
	}
	return logger, closeFile, nil
}
