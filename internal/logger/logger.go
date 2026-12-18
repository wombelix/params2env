// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// Package logger sets up the default slog logger with a level from the CLI.
package logger

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

var levelMap = map[string]slog.Level{
	"debug": slog.LevelDebug,
	"info":  slog.LevelInfo,
	"warn":  slog.LevelWarn,
	"error": slog.LevelError,
}

// InitLogger sets a text logger on stderr as the slog default and returns it.
// It returns an error for an unknown level.
func InitLogger(level string) (*slog.Logger, error) {
	logLevel, exists := levelMap[strings.ToLower(level)]
	if !exists {
		return nil, fmt.Errorf("invalid log level %q: valid levels are debug, info, warn, error", level)
	}

	opts := &slog.HandlerOptions{
		Level: logLevel,
	}

	handler := slog.NewTextHandler(os.Stderr, opts)
	logger := slog.New(handler)
	slog.SetDefault(logger)

	return logger, nil
}
