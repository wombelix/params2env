// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package logger

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
)

func TestInitLogger(t *testing.T) {
	tests := []struct {
		name      string
		level     string
		wantLevel slog.Level
		wantErr   bool
	}{
		{"debug level", "debug", slog.LevelDebug, false},
		{"info level", "info", slog.LevelInfo, false},
		{"warn level", "warn", slog.LevelWarn, false},
		{"error level", "error", slog.LevelError, false},
		{"invalid level", "invalid", slog.LevelInfo, true},
		{"empty level", "", slog.LevelInfo, true},
		{"case insensitive level", "DEBUG", slog.LevelDebug, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testLoggerLevel(t, tt.level, tt.wantLevel, tt.wantErr)
		})
	}
}

func testLoggerLevel(t *testing.T, level string, wantLevel slog.Level, wantErr bool) {
	t.Helper()

	logger, err := InitLogger(level)
	if wantErr {
		if err == nil {
			t.Errorf("InitLogger(%q) error = nil, want error", level)
		}
		return
	}
	if err != nil {
		t.Errorf("InitLogger(%q) unexpected error: %v", level, err)
		return
	}
	if logger == nil {
		t.Error("InitLogger() returned nil")
		return
	}

	handler, ok := logger.Handler().(*slog.TextHandler)
	if !ok {
		t.Error("Logger handler is not TextHandler")
		return
	}

	if !handler.Enabled(context.Background(), wantLevel) {
		t.Errorf("Logger level %v not enabled for wanted level %v", level, wantLevel)
	}
}

func TestInitLoggerWritesToStderr(t *testing.T) {
	tests := []struct {
		name    string
		message string
	}{
		{"info message", "test log message"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr := captureStdoutAndStderr(t, func() {
				_, err := InitLogger("info")
				if err != nil {
					t.Errorf("InitLogger() unexpected error: %v", err)
				}
				slog.Info(tt.message)
			})

			if stdout != "" {
				t.Errorf("Expected empty stdout, got: %q", stdout)
			}
			if !strings.Contains(stderr, tt.message) {
				t.Errorf("Expected %q on stderr, got: %q", tt.message, stderr)
			}
		})
	}
}

// captureStdoutAndStderr runs f with os.Stdout and os.Stderr replaced by
// pipes and returns what f wrote to each.
func captureStdoutAndStderr(t *testing.T, f func()) (string, string) {
	t.Helper()

	origStdout := os.Stdout
	origStderr := os.Stderr
	origDefault := slog.Default()

	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() failed: %v", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() failed: %v", err)
	}

	os.Stdout = outW
	os.Stderr = errW

	f()

	os.Stdout = origStdout
	os.Stderr = origStderr
	slog.SetDefault(origDefault)
	_ = outW.Close()
	_ = errW.Close()

	var outBuf bytes.Buffer
	var errBuf bytes.Buffer
	_, _ = outBuf.ReadFrom(outR)
	_, _ = errBuf.ReadFrom(errR)

	return outBuf.String(), errBuf.String()
}
