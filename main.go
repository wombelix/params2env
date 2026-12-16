// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// CLI tool to manage AWS SSM Parameter Store entries.
// Supports reading, creating, modifying, and deleting parameters.
// Config precedence: CLI flags > .params2env.yaml (cwd) > ~/.params2env.yaml
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wombelix/params2env/cmd"
)

// commandTimeout limits a whole run, including all AWS calls.
const commandTimeout = 5 * time.Minute

func main() {
	os.Exit(run())
}

// run executes the command and returns the exit code.
// The deferred calls run before main calls os.Exit.
func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	err := cmd.Execute(ctx)
	if err != nil {
		slog.Error("Error executing command", "error", err)
		return 1
	}
	return 0
}
