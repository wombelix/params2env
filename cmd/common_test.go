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

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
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

func TestResolveRegion(t *testing.T) {
	tests := []struct {
		name      string
		region    string
		envRegion string
		want      string
		wantErr   string
	}{
		{
			name:      "given region wins over AWS_REGION",
			region:    "eu-central-1",
			envRegion: "eu-west-1",
			want:      "eu-central-1",
		},
		{
			name:      "AWS_REGION when region is empty",
			envRegion: "eu-west-1",
			want:      "eu-west-1",
		},
		{
			name:    "error when both are empty",
			wantErr: "AWS region must be specified via --region, config file, or AWS_REGION environment variable",
		},
		{
			name:      "error names invalid AWS_REGION",
			envRegion: "invalid-region-format",
			wantErr:   "invalid AWS_REGION environment variable: invalid region format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AWS_REGION", tt.envRegion)

			got, err := resolveRegion(tt.region)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("resolveRegion() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveRegion() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("resolveRegion() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadLineFromStdin(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "line ending removed", input: "value\n", want: "value"},
		{name: "windows line ending removed", input: "value\r\n", want: "value"},
		{name: "no line ending", input: "value", want: "value"},
		{name: "only first line", input: "first\nsecond\n", want: "first"},
		{name: "spaces kept", input: "  value  \n", want: "  value  "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("Failed to create pipe: %v", err)
			}
			_, err = w.WriteString(tt.input)
			if err != nil {
				t.Fatalf("Failed to write to pipe: %v", err)
			}
			err = w.Close()
			if err != nil {
				t.Fatalf("Failed to close pipe: %v", err)
			}

			oldStdin := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = oldStdin }()

			got, err := readLineFromStdin()
			if err != nil {
				t.Fatalf("readLineFromStdin() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("readLineFromStdin() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadAllFromStdin(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "all lines kept", input: "first\nsecond\nthird\n", want: "first\nsecond\nthird"},
		{name: "line ending removed", input: "value\n", want: "value"},
		{name: "windows line ending removed", input: "first\r\nsecond\r\n", want: "first\r\nsecond"},
		{name: "only one line ending removed", input: "value\n\n", want: "value\n"},
		{name: "no line ending", input: "first\nsecond", want: "first\nsecond"},
		{name: "spaces kept", input: "  value  \n", want: "  value  "},
		{name: "empty input", input: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("Failed to create pipe: %v", err)
			}
			_, err = w.WriteString(tt.input)
			if err != nil {
				t.Fatalf("Failed to write to pipe: %v", err)
			}
			err = w.Close()
			if err != nil {
				t.Fatalf("Failed to close pipe: %v", err)
			}

			oldStdin := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = oldStdin }()

			got, err := readAllFromStdin()
			if err != nil {
				t.Fatalf("readAllFromStdin() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("readAllFromStdin() = %q, want %q", got, tt.want)
			}
		})
	}
}

type testContextKey struct{}

func TestCommandsUseCommandContext(t *testing.T) {
	tests := []struct {
		name    string
		command string
		args    []string
	}{
		{name: "create", command: "create", args: []string{"--path", "/app/a", "--value", "v", "--region", "eu-central-1"}},
		{name: "modify", command: "modify", args: []string{"--path", "/app/a", "--value", "v", "--region", "eu-central-1"}},
		{name: "delete", command: "delete", args: []string{"--path", "/app/a", "--region", "eu-central-1"}},
		{name: "read", command: "read", args: []string{"--path", "/app/a", "--region", "eu-central-1"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("AWS_REGION", "")

			// Nil means the mock was not called.
			var newClientValue any
			var ssmValue any
			value := "v"
			mockClient := &awstest.MockSSMClient{
				GetParamFunc: func(ctx context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					ssmValue = ctx.Value(testContextKey{})
					return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value}}, nil
				},
				PutParamFunc: func(ctx context.Context, _ *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					ssmValue = ctx.Value(testContextKey{})
					return &ssm.PutParameterOutput{}, nil
				},
				DeleteParamFunc: func(ctx context.Context, _ *ssm.DeleteParameterInput, _ ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
					ssmValue = ctx.Value(testContextKey{})
					return &ssm.DeleteParameterOutput{}, nil
				},
			}
			origNewClient := aws.NewClient
			defer func() { aws.NewClient = origNewClient }()
			aws.NewClient = func(ctx context.Context, _, _ string) (*aws.Client, error) {
				newClientValue = ctx.Value(testContextKey{})
				return &aws.Client{SSMClient: mockClient}, nil
			}

			ctx := context.WithValue(context.Background(), testContextKey{}, "from-test")
			sub := resetAndRegisterFlags(tt.command)
			// Cobra keeps a context set by an earlier test on the shared subcommand.
			sub.SetContext(ctx)
			root := &cobra.Command{Use: "params2env", SilenceUsage: true, SilenceErrors: true}
			root.AddCommand(sub)
			root.SetArgs(append([]string{tt.command}, tt.args...))

			var execErr error
			_ = captureOutput(func() {
				execErr = root.ExecuteContext(ctx)
			})

			if execErr != nil {
				t.Fatalf("Execute() error = %v", execErr)
			}
			if newClientValue != "from-test" {
				t.Errorf("NewClient got context value %v, want %q", newClientValue, "from-test")
			}
			if ssmValue != "from-test" {
				t.Errorf("SSM call got context value %v, want %q", ssmValue, "from-test")
			}
		})
	}
}
