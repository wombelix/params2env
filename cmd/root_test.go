// SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombelix.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

func setupExecuteTest(t *testing.T) func() {
	origRegion := os.Getenv("AWS_REGION")
	origHome := os.Getenv("HOME")
	tmpDir, err := os.MkdirTemp("", "params2env-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	_ = os.Setenv("AWS_REGION", "eu-central-1")
	_ = os.Setenv("HOME", tmpDir)

	// Replace AWS client globally
	mockClient := &awstest.MockSSMClient{
		GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			value := "test-value"
			return &ssm.GetParameterOutput{
				Parameter: &types.Parameter{Value: &value},
			}, nil
		},
	}
	origNewClient := aws.NewClient
	aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
		return &aws.Client{SSMClient: mockClient}, nil
	}

	return func() {
		_ = os.Setenv("AWS_REGION", origRegion)
		_ = os.Setenv("HOME", origHome)
		_ = os.RemoveAll(tmpDir)
		aws.NewClient = origNewClient
	}
}

func setupRootCmd() {
	rootCmd.ResetFlags()
	rootCmd.ResetCommands()
	registerRootFlags()
	// reset globals
	readPath, readRegion, readRole, readFile, readEnvName, readPrefix = "", "", "", "", "", ""
	readUpper, readFormat, readFormatExplicitSet, readUpperExplicitSet = true, "env", false, false
	modifyPath, modifyValue, modifyDesc, modifyRegion, modifyRole, modifyReplica = "", "", "", "", "", ""

	rootCmd.AddCommand(readCmd)
	rootCmd.AddCommand(createCmd)
	rootCmd.AddCommand(modifyCmd)
	rootCmd.AddCommand(deleteCmd)
}

func captureOutput(f func()) string {
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w

	outC := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r)
		outC <- buf.String()
	}()

	f()

	_ = w.Close()
	os.Stdout = stdout
	return <-outC
}

func captureStderr(f func()) string {
	r, w, _ := os.Pipe()
	stderr := os.Stderr
	os.Stderr = w

	outC := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r)
		outC <- buf.String()
	}()

	f()

	_ = w.Close()
	os.Stderr = stderr
	return <-outC
}

func TestRegisterFlags(t *testing.T) {
	tests := []struct {
		name         string
		defaults     map[string]string
		pathRequired bool
	}{
		{
			name: "create",
			defaults: map[string]string{
				"path": "", "value": "", "type": "String", "description": "", "kms": "",
				"region": "", "role": "", "replica": "", "overwrite": "false",
			},
			pathRequired: false,
		},
		{
			name: "modify",
			defaults: map[string]string{
				"path": "", "value": "", "description": "", "region": "", "role": "", "replica": "",
			},
			pathRequired: true,
		},
		{
			name: "delete",
			defaults: map[string]string{
				"path": "", "region": "", "role": "", "replica": "",
			},
			pathRequired: true,
		},
		{
			name: "read",
			defaults: map[string]string{
				"path": "", "region": "", "role": "", "file": "", "upper": "true",
				"env-prefix": "", "env": "", "format": "env",
			},
			pathRequired: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			command := resetAndRegisterFlags(tt.name)
			flags := command.Flags()

			for name, want := range tt.defaults {
				flag := flags.Lookup(name)
				if flag == nil {
					t.Errorf("flag --%s not registered", name)
					continue
				}
				if flag.DefValue != want {
					t.Errorf("flag --%s default = %q, want %q", name, flag.DefValue, want)
				}
			}

			_, required := flags.Lookup("path").Annotations[cobra.BashCompOneRequiredFlag]
			if required != tt.pathRequired {
				t.Errorf("--path required = %v, want %v", required, tt.pathRequired)
			}
		})
	}
}

// resetAndRegisterFlags clears the flags of the named command, registers them again and returns the command.
func resetAndRegisterFlags(name string) *cobra.Command {
	switch name {
	case "create":
		createCmd.ResetFlags()
		registerCreateFlags()
		return createCmd
	case "modify":
		modifyCmd.ResetFlags()
		registerModifyFlags()
		return modifyCmd
	case "delete":
		deleteCmd.ResetFlags()
		registerDeleteFlags()
		return deleteCmd
	case "read":
		readCmd.ResetFlags()
		registerReadFlags()
		return readCmd
	}
	return nil
}

func TestRegisterRootFlags(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "loglevel", want: "info"},
		{name: "version", want: "false"},
	}

	rootCmd.ResetFlags()
	registerRootFlags()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flag := rootCmd.PersistentFlags().Lookup(tt.name)
			if flag == nil {
				t.Fatalf("flag --%s not registered", tt.name)
			}
			if flag.DefValue != tt.want {
				t.Errorf("flag --%s default = %q, want %q", tt.name, flag.DefValue, tt.want)
			}
		})
	}
}

func TestCommandsRejectArgs(t *testing.T) {
	tests := []struct {
		name string
		cmd  *cobra.Command
	}{
		{name: "read", cmd: readCmd},
		{name: "create", cmd: createCmd},
		{name: "modify", cmd: modifyCmd},
		{name: "delete", cmd: deleteCmd},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cmd.ValidateArgs([]string{"false"})
			if err == nil {
				t.Errorf("%s accepted a positional argument, want error", tt.name)
			}
		})
	}
}

func TestRootPersistentPreRunE(t *testing.T) {
	tests := []struct {
		name     string
		logLevel string
		wantErr  bool
	}{
		{name: "valid level", logLevel: "debug", wantErr: false},
		{name: "unknown level", logLevel: "bogus", wantErr: true},
	}

	origLogLevel := logLevel
	origDefault := slog.Default()
	t.Cleanup(func() {
		logLevel = origLogLevel
		slog.SetDefault(origDefault)
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logLevel = tt.logLevel
			err := rootCmd.PersistentPreRunE(rootCmd, nil)
			if (err != nil) != tt.wantErr {
				t.Errorf("PersistentPreRunE() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
