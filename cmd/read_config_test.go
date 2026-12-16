// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
	"github.com/wombelix/params2env/internal/config"
)

func TestRunReadWithConfig(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()

	mockClient := &awstest.MockSSMClient{
		GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			value := "test-value-" + *input.Name
			return &ssm.GetParameterOutput{
				Parameter: &types.Parameter{
					Value: &value,
				},
			}, nil
		},
	}
	aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
		return &aws.Client{SSMClient: mockClient}, nil
	}

	configContent := []byte(`
region: eu-central-1
role: arn:aws:iam::123456789012:role/test
env_prefix: APP
upper: true
params:
  - name: /app/db/url
    env: DB_URL
    region: us-east-1
  - name: /app/db/user
    env: DB_USER
  - name: /app/db/password
    env: DB_PASSWORD
`)
	err := os.WriteFile(filepath.Join(rts.tmpDir, ".params2env.yaml"), configContent, 0600)
	if err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	tests := []struct {
		name       string
		args       []string
		wantOutput string
		wantErr    bool
	}{
		{
			name:       "read_from_config",
			args:       []string{},
			wantOutput: "export DB_URL='test-value-/app/db/url'\nexport DB_USER='test-value-/app/db/user'\nexport DB_PASSWORD='test-value-/app/db/password'\n",
			wantErr:    false,
		},
		{
			name:       "override_config_with_path",
			args:       []string{"--path", "/custom/param"},
			wantOutput: "export APP_PARAM='test-value-/custom/param'\n",
			wantErr:    false,
		},
		{
			name:       "write_to_file",
			args:       []string{"--file", "test.env"},
			wantOutput: "",
			wantErr:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_ = os.Remove("test.env")

			testRoot := &cobra.Command{Use: "params2env"}
			readCmd.ResetFlags()
			registerReadFlags()
			testRoot.AddCommand(readCmd)

			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			args := append([]string{"read"}, tt.args...)
			testRoot.SetArgs(args)
			err := testRoot.Execute()

			closeErr := w.Close()
			if closeErr != nil {
				t.Fatalf("Failed to close pipe writer: %v", closeErr)
			}
			os.Stdout = oldStdout

			var buf bytes.Buffer
			_, copyErr := io.Copy(&buf, r)
			if copyErr != nil {
				t.Fatalf("Failed to read captured output: %v", copyErr)
			}

			if (err != nil) != tt.wantErr {
				t.Errorf("runRead() error = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.wantOutput != "" {
				if got := buf.String(); got != tt.wantOutput {
					t.Errorf("runRead() output = %q, want %q", got, tt.wantOutput)
				}
			}

			if readFile != "" {
				content, err := os.ReadFile(readFile)
				if err != nil {
					t.Errorf("Failed to read output file: %v", err)
				} else {
					expectedOutput := "export DB_URL='test-value-/app/db/url'\nexport DB_USER='test-value-/app/db/user'\nexport DB_PASSWORD='test-value-/app/db/password'\n"
					if string(content) != expectedOutput {
						t.Errorf("File content = %q, want %q", string(content), expectedOutput)
					}
				}
			}
		})
	}
}

func TestRunReadWithInvalidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("AWS_REGION", "eu-central-1")

	invalidConfigContent := []byte(`
region: [invalid yaml
params:
  - name: /test
`)
	err := os.WriteFile(filepath.Join(tmpDir, ".params2env.yaml"), invalidConfigContent, 0600)
	if err != nil {
		t.Fatalf("Failed to write invalid config file: %v", err)
	}

	testRoot := &cobra.Command{Use: "params2env"}
	readCmd.ResetFlags()
	registerReadFlags()
	testRoot.AddCommand(readCmd)

	testRoot.SetArgs([]string{"read", "--path", "/test/param"})
	err = testRoot.Execute()

	if err == nil {
		t.Error("Expected error due to invalid YAML config, but got none")
	}
}

func TestReadConfigFormatIntegration(t *testing.T) {
	tests := []struct {
		name              string
		configFormat      string
		cliFormat         string
		formatExplicitSet bool
		wantFormat        string
	}{
		{
			name:              "use config format when cli not set",
			configFormat:      "github-env",
			cliFormat:         "env", // default value
			formatExplicitSet: false,
			wantFormat:        "github-env",
		},
		{
			name:              "cli overrides config format",
			configFormat:      "env",
			cliFormat:         "github-env",
			formatExplicitSet: true,
			wantFormat:        "github-env",
		},
		{
			name:              "empty config uses cli default",
			configFormat:      "",
			cliFormat:         "env",
			formatExplicitSet: false,
			wantFormat:        "env",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create mock config
			cfg := &config.Config{
				Format: tt.configFormat,
			}

			// Simulate CLI flag value and explicit set state
			origFormat := readFormat
			origExplicitSet := readFormatExplicitSet
			readFormat = tt.cliFormat
			readFormatExplicitSet = tt.formatExplicitSet
			defer func() {
				readFormat = origFormat
				readFormatExplicitSet = origExplicitSet
			}()

			// Test mergeReadConfig function
			mergeReadConfig(cfg)

			// Verify format is set correctly
			if readFormat != tt.wantFormat {
				t.Errorf("Expected format %q, got %q", tt.wantFormat, readFormat)
			}
		})
	}
}

func TestReadConfigUpperMerge(t *testing.T) {
	configFalse := false
	configTrue := true

	tests := []struct {
		name             string
		configUpper      *bool
		cliUpper         bool
		upperExplicitSet bool
		wantUpper        bool
	}{
		{
			name:             "config false applies when flag not set",
			configUpper:      &configFalse,
			cliUpper:         true, // default value
			upperExplicitSet: false,
			wantUpper:        false,
		},
		{
			name:             "flag false overrides config true",
			configUpper:      &configTrue,
			cliUpper:         false,
			upperExplicitSet: true,
			wantUpper:        false,
		},
		{
			name:             "no config value keeps flag default",
			configUpper:      nil,
			cliUpper:         true,
			upperExplicitSet: false,
			wantUpper:        true,
		},
		{
			name:             "flag true overrides config false",
			configUpper:      &configFalse,
			cliUpper:         true,
			upperExplicitSet: true,
			wantUpper:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{
				Upper: tt.configUpper,
			}

			origUpper := readUpper
			origExplicitSet := readUpperExplicitSet
			readUpper = tt.cliUpper
			readUpperExplicitSet = tt.upperExplicitSet
			defer func() {
				readUpper = origUpper
				readUpperExplicitSet = origExplicitSet
			}()

			mergeReadConfig(cfg)

			if readUpper != tt.wantUpper {
				t.Errorf("Expected upper %v, got %v", tt.wantUpper, readUpper)
			}
		})
	}
}
