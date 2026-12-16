// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// Package cmd implements the CLI commands for params2env.
package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/logger"
)

var (
	// Set via ldflags during build
	version = "dev"
	commit  = "none"
	date    = "unknown"

	logLevel    string
	showVersion bool

	rootCmd = &cobra.Command{
		Use:   "params2env",
		Short: "A tool to manage AWS SSM Parameter Store entries",
		Long: `params2env is a command-line tool for managing AWS SSM Parameter Store entries.
It allows you to read, create, and modify parameters, with support for replication
across regions and secure string parameters using KMS keys.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				fmt.Printf("params2env version %s (commit %s, built on %s)\n", version, commit, date)
				return nil
			}
			return cmd.Help()
		},
	}
)

func init() {
	registerRootFlags()

	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		_, err := logger.InitLogger(logLevel)
		return err
	}

	rootCmd.AddCommand(readCmd)
	rootCmd.AddCommand(createCmd)
	rootCmd.AddCommand(modifyCmd)
	rootCmd.AddCommand(deleteCmd)

	rootCmd.InitDefaultCompletionCmd()
}

// registerRootFlags registers the persistent flags of the root command.
func registerRootFlags() {
	rootCmd.PersistentFlags().StringVar(&logLevel, "loglevel", "info", "Log level (debug, info, warn, error)")
	rootCmd.PersistentFlags().BoolVar(&showVersion, "version", false, "Show version information")
}

// Execute runs the root command. Commands get ctx from cmd.Context().
func Execute(ctx context.Context) error {
	return rootCmd.ExecuteContext(ctx)
}
