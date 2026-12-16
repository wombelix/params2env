// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

func containsString(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

var testRoot = &cobra.Command{Use: "params2env"}

type testSetup struct {
	output        *bytes.Buffer
	tmpDir        string
	origNewClient aws.NewClientFunc
	origStdout    *os.File
	cleanup       func()
}

// setupTest points HOME to a temp dir and sets AWS_REGION. t.Setenv restores both after the test.
func setupTest(t *testing.T) *testSetup {
	t.Helper()
	var output bytes.Buffer
	testRoot.SetOut(&output)

	tmpDir := t.TempDir()
	origNewClient := aws.NewClient
	origStdout := os.Stdout

	t.Setenv("HOME", tmpDir)
	t.Setenv("AWS_REGION", "us-west-2")

	cleanup := func() {
		aws.NewClient = origNewClient
		os.Stdout = origStdout
	}

	return &testSetup{
		output:        &output,
		tmpDir:        tmpDir,
		origNewClient: origNewClient,
		origStdout:    origStdout,
		cleanup:       cleanup,
	}
}

func (ts *testSetup) setupMockClient(mockClient *awstest.MockSSMClient) {
	aws.NewClient = func(_ context.Context, _, _ string) (*aws.Client, error) {
		return &aws.Client{SSMClient: mockClient}, nil
	}
}

func (ts *testSetup) setupConfigFile(t *testing.T, content []byte) {
	t.Helper()
	err := os.WriteFile(filepath.Join(ts.tmpDir, ".params2env.yaml"), content, 0600)
	if err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}
}

func buildArgs(command string, flags map[string]string) []string {
	args := []string{command}
	for flag, value := range flags {
		if value != "" {
			args = append(args, "--"+flag, value)
		}
	}
	return args
}

func setupCreateFlags() {
	createCmd.ResetFlags()
	registerCreateFlags()
}

func setupModifyFlags() {
	modifyCmd.ResetFlags()
	registerModifyFlags()
}

func TestConfigValuesAreValidated(t *testing.T) {
	validRole := "arn:aws:iam::123456789012:role/test"

	tests := []struct {
		name    string
		command string
		args    []string
		config  string
		wantErr string
	}{
		{
			name:    "read config region",
			command: "read",
			args:    []string{"--path", "/app/a"},
			config:  "region: not_a_region\n",
			wantErr: "invalid region format",
		},
		{
			name:    "read config role",
			command: "read",
			args:    []string{"--path", "/app/a"},
			config:  "region: eu-central-1\nrole: not-an-arn\n",
			wantErr: "invalid role ARN format",
		},
		{
			name:    "read config param region",
			command: "read",
			config:  "region: eu-central-1\nparams:\n  - name: /app/a\n    region: not_a_region\n",
			wantErr: "invalid region format",
		},
		{
			name:    "create config region",
			command: "create",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: not_a_region\n",
			wantErr: "invalid region format",
		},
		{
			name:    "create config replica",
			command: "create",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: eu-central-1\nreplica: not_a_region\n",
			wantErr: "invalid replica region",
		},
		{
			name:    "create config role",
			command: "create",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: eu-central-1\nrole: not-an-arn\n",
			wantErr: "invalid role ARN format",
		},
		{
			name:    "create config kms",
			command: "create",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: eu-central-1\nrole: " + validRole + "\nkms: not-a-key\n",
			wantErr: "invalid KMS key format",
		},
		{
			name:    "modify config region",
			command: "modify",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: not_a_region\n",
			wantErr: "invalid region format",
		},
		{
			name:    "modify config replica",
			command: "modify",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: eu-central-1\nreplica: not_a_region\n",
			wantErr: "invalid replica region",
		},
		{
			name:    "modify config role",
			command: "modify",
			args:    []string{"--path", "/app/a", "--value", "v"},
			config:  "region: eu-central-1\nrole: not-an-arn\n",
			wantErr: "invalid role ARN format",
		},
		{
			name:    "delete config region",
			command: "delete",
			args:    []string{"--path", "/app/a"},
			config:  "region: not_a_region\n",
			wantErr: "invalid region format",
		},
		{
			name:    "delete config replica",
			command: "delete",
			args:    []string{"--path", "/app/a"},
			config:  "region: eu-central-1\nreplica: not_a_region\n",
			wantErr: "invalid replica region",
		},
		{
			name:    "delete config role",
			command: "delete",
			args:    []string{"--path", "/app/a"},
			config:  "region: eu-central-1\nrole: not-an-arn\n",
			wantErr: "invalid role ARN format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AWS_REGION", "")
			writeHomeConfig(t, home, tt.config)

			clientCreated := false
			origNewClient := aws.NewClient
			defer func() { aws.NewClient = origNewClient }()
			aws.NewClient = func(_ context.Context, _, _ string) (*aws.Client, error) {
				clientCreated = true
				return &aws.Client{SSMClient: &awstest.MockSSMClient{}}, nil
			}

			root := &cobra.Command{Use: "params2env", SilenceUsage: true, SilenceErrors: true}
			root.AddCommand(resetAndRegisterFlags(tt.command))
			root.SetArgs(append([]string{tt.command}, tt.args...))

			var execErr error
			_ = captureOutput(func() {
				execErr = root.Execute()
			})

			if execErr == nil || !strings.Contains(execErr.Error(), tt.wantErr) {
				t.Errorf("Execute() error = %v, want it to contain %q", execErr, tt.wantErr)
			}
			if clientCreated {
				t.Error("AWS client was created before the config values were validated")
			}
		})
	}
}
