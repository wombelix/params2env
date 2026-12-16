// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/aws/smithy-go"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
	"github.com/wombelix/params2env/internal/config"
)

type readTestSetup struct {
	tmpDir        string
	origHome      string
	origRegion    string
	origNewClient aws.NewClientFunc
}

func setupReadTest(t *testing.T) *readTestSetup {
	tmpDir, err := os.MkdirTemp("", "params2env-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	origHome := os.Getenv("HOME")
	origRegion := os.Getenv("AWS_REGION")
	os.Setenv("HOME", tmpDir)
	os.Setenv("AWS_REGION", "eu-central-1")

	origNewClient := aws.NewClient
	mockClient := &awstest.MockSSMClient{
		GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			value := "test-value"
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

	return &readTestSetup{
		tmpDir:        tmpDir,
		origHome:      origHome,
		origRegion:    origRegion,
		origNewClient: origNewClient,
	}
}

func (rts *readTestSetup) cleanup() {
	_ = os.RemoveAll(rts.tmpDir)
	_ = os.Setenv("HOME", rts.origHome)
	_ = os.Setenv("AWS_REGION", rts.origRegion)
	aws.NewClient = rts.origNewClient
}

func setupReadFlags(t *testing.T, testRoot *cobra.Command) {
	readCmd.ResetFlags()
	registerReadFlags()
	testRoot.AddCommand(readCmd)
}

func TestRunRead(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()

	tests := []struct {
		name       string
		args       []string
		wantOutput string
		wantErr    bool
		mockError  error
		setupFunc  func()
	}{
		{
			name:    "missing_path",
			args:    []string{},
			wantErr: true,
		},
		{
			name:       "basic_read",
			args:       []string{"--path", "/test/param", "--region", "us-west-2"},
			wantOutput: "export PARAM='test-value'\n",
		},
		{
			name:       "read_with_prefix",
			args:       []string{"--path", "/test/param", "--region", "us-west-2", "--env-prefix", "APP"},
			wantOutput: "export APP_PARAM='test-value'\n",
		},
		{
			name:       "read_with_env_name",
			args:       []string{"--path", "/test/param", "--region", "us-west-2", "--env", "CUSTOM_NAME"},
			wantOutput: "export CUSTOM_NAME='test-value'\n",
		},
		{
			name:       "read_with_env_name_ignores_prefix",
			args:       []string{"--path", "/test/param", "--region", "us-west-2", "--env", "CUSTOM_NAME", "--env-prefix", "APP"},
			wantOutput: "export CUSTOM_NAME='test-value'\n",
		},
		{
			name:       "read_with_file",
			args:       []string{"--path", "/test/param", "--region", "us-west-2", "--file", "test.txt"},
			wantOutput: "",
		},
		{
			name:       "read_with_no_upper",
			args:       []string{"--path", "/test/param", "--region", "us-west-2", "--upper=false"},
			wantOutput: "export param='test-value'\n",
		},
		{
			name:    "aws_client_error",
			args:    []string{"--path", "/test/param", "--region", "invalid-region"},
			wantErr: true,
			setupFunc: func() {
				aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
					return nil, fmt.Errorf("invalid region")
				}
			},
		},
		{
			name:      "parameter_not_found",
			args:      []string{"--path", "/test/param"},
			wantErr:   true,
			mockError: fmt.Errorf("ParameterNotFound"),
			setupFunc: func() {
				aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
					return &aws.Client{SSMClient: &awstest.MockSSMClient{
						GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
							return nil, fmt.Errorf("ParameterNotFound")
						},
					}}, nil
				}
			},
		},
		{
			name:    "access_denied_error",
			args:    []string{"--path", "/test/param"},
			wantErr: true,
			setupFunc: func() {
				aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
					return &aws.Client{SSMClient: &awstest.MockSSMClient{
						GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
							return nil, aws.ErrNoAccess
						},
					}}, nil
				}
			},
		},
		{
			name:    "throttling_error",
			args:    []string{"--path", "/test/param"},
			wantErr: true,
			setupFunc: func() {
				aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
					return &aws.Client{SSMClient: &awstest.MockSSMClient{
						GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
							return nil, &smithy.GenericAPIError{Code: "ThrottlingException", Message: "Rate exceeded"}
						},
					}}, nil
				}
			},
		},
		{
			name:    "file_write_error",
			args:    []string{"--path", "/test/param", "--file", "/invalid/path/test.env"},
			wantErr: true,
			setupFunc: func() {
				mockClient := &awstest.MockSSMClient{
					GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
						value := "test-value"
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
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setupFunc != nil {
				tt.setupFunc()
				defer func() {
					aws.NewClient = rts.origNewClient
				}()
			}
			testRoot := &cobra.Command{Use: "params2env"}
			setupReadFlags(t, testRoot)

			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			args := append([]string{"read"}, tt.args...)
			testRoot.SetArgs(args)
			err := testRoot.Execute()

			w.Close()
			os.Stdout = oldStdout

			var buf bytes.Buffer
			if _, err := io.Copy(&buf, r); err != nil {
				t.Fatalf("Failed to read captured output: %v", err)
			}

			if (err != nil) != tt.wantErr {
				t.Errorf("runRead() error = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.wantOutput != "" {
				if got := buf.String(); got != tt.wantOutput {
					t.Errorf("runRead() output = %q, want %q", got, tt.wantOutput)
				}

				if readFile != "" {
					content, err := os.ReadFile(readFile)
					if err != nil {
						t.Errorf("Failed to read output file: %v", err)
					} else if string(content) != tt.wantOutput {
						t.Errorf("File content = %q, want %q", string(content), tt.wantOutput)
					}
				}
			}
		})
	}
}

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
	if err := os.WriteFile(filepath.Join(rts.tmpDir, ".params2env.yaml"), configContent, 0644); err != nil {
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

			w.Close()
			os.Stdout = oldStdout

			var buf bytes.Buffer
			if _, err := io.Copy(&buf, r); err != nil {
				t.Fatalf("Failed to read captured output: %v", err)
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
	tmpDir, err := os.MkdirTemp("", "params2env-test-invalid-config")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	origHome := os.Getenv("HOME")
	origRegion := os.Getenv("AWS_REGION")
	defer func() {
		_ = os.Setenv("HOME", origHome)
		_ = os.Setenv("AWS_REGION", origRegion)
	}()
	_ = os.Setenv("HOME", tmpDir)
	_ = os.Setenv("AWS_REGION", "eu-central-1")

	invalidConfigContent := []byte(`
region: [invalid yaml
params:
  - name: /test
`)
	if err := os.WriteFile(filepath.Join(tmpDir, ".params2env.yaml"), invalidConfigContent, 0644); err != nil {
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

func TestErrorMessageFormatting(t *testing.T) {
	tests := []struct {
		name           string
		paramName      string
		region         string
		mockError      error
		expectedFormat string
	}{
		{
			name:           "not_found_error",
			paramName:      "/test/param",
			region:         "us-west-2",
			mockError:      aws.ErrNotFound,
			expectedFormat: "parameter '/test/param' not found in region 'us-west-2'",
		},
		{
			name:           "access_denied_error",
			paramName:      "/test/secret",
			region:         "eu-central-1",
			mockError:      aws.ErrNoAccess,
			expectedFormat: "access denied to parameter '/test/secret' in region 'eu-central-1': check IAM permissions",
		},
		{
			name:           "throttling_error",
			paramName:      "/app/config",
			region:         "us-east-1",
			mockError:      &smithy.GenericAPIError{Code: "ThrottlingException", Message: "Rate exceeded"},
			expectedFormat: "request throttled for parameter '/app/config' in region 'us-east-1': try again later",
		},
		{
			name:           "param_name_contains_throttle",
			paramName:      "/app/throttle",
			region:         "us-east-1",
			mockError:      errors.New("network timeout"),
			expectedFormat: "failed to get parameter '/app/throttle' from region 'us-east-1'",
		},
		{
			name:           "generic_error_with_context",
			paramName:      "/my/param",
			region:         "ap-southeast-1",
			mockError:      fmt.Errorf("network timeout"),
			expectedFormat: "failed to get parameter '/my/param' from region 'ap-southeast-1'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &aws.Client{SSMClient: &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return nil, tt.mockError
				},
			}}

			_, err := getParameterValue(context.Background(), client, tt.paramName, tt.region)

			if err == nil {
				t.Errorf("getParameterValue() expected error but got none")
				return
			}

			if !containsString(err.Error(), tt.expectedFormat) {
				t.Errorf("getParameterValue() error = %q, expected to contain %q", err.Error(), tt.expectedFormat)
			}
		})
	}
}

func TestSecureFilePermissions(t *testing.T) {
	tmpDir := t.TempDir() // Automatically cleaned up

	tests := []struct {
		name     string
		filePath string
	}{
		{
			name:     "file_in_existing_dir",
			filePath: filepath.Join(tmpDir, "test.env"),
		},
		{
			name:     "file_in_nested_dir",
			filePath: filepath.Join(tmpDir, "nested", "dir", "test.env"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outputs := []paramOutput{{name: "TEST_PARAM", value: "secret-value"}}
			origReadFile := readFile
			readFile = tt.filePath
			defer func() { readFile = origReadFile }()

			err := writeOutput(outputs, nil)
			if err != nil {
				t.Fatalf("writeOutput failed: %v", err)
			}

			content, err := os.ReadFile(tt.filePath)
			if err != nil {
				t.Fatalf("Failed to read created file: %v", err)
			}
			expectedOutput := "export TEST_PARAM='secret-value'\n"
			if string(content) != expectedOutput {
				t.Errorf("File content = %q, want %q", string(content), expectedOutput)
			}

			fileInfo, err := os.Stat(tt.filePath)
			if err != nil {
				t.Fatalf("Failed to stat file: %v", err)
			}
			fileMode := fileInfo.Mode().Perm()
			expectedFileMode := os.FileMode(0600)
			if fileMode != expectedFileMode {
				t.Errorf("File permissions = %o, want %o (owner read/write only)", fileMode, expectedFileMode)
			}

			dir := filepath.Dir(tt.filePath)
			if dir != tmpDir {
				dirInfo, err := os.Stat(dir)
				if err != nil {
					t.Fatalf("Failed to stat directory: %v", err)
				}
				dirMode := dirInfo.Mode().Perm()
				expectedDirMode := os.FileMode(0700)
				if dirMode != expectedDirMode {
					t.Errorf("Directory permissions = %o, want %o (owner access only)", dirMode, expectedDirMode)
				}
			}
		})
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

// Format validation tests
func TestReadFormatValidation(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()

	testRoot := &cobra.Command{Use: "params2env"}
	setupReadFlags(t, testRoot)

	args := []string{"read", "--path", "/test/param", "--format", "invalid"}
	testRoot.SetArgs(args)
	err := testRoot.Execute()

	if err == nil {
		t.Error("Expected error for invalid format, got none")
	}
	if !containsString(err.Error(), "invalid format") {
		t.Errorf("Error should contain 'invalid format', got: %v", err)
	}
}

func TestReadFormatGithubEnv(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()
	t.Setenv("GITHUB_ACTIONS", "true")

	testFile := filepath.Join(rts.tmpDir, "test.env")

	testRoot := &cobra.Command{Use: "params2env"}
	setupReadFlags(t, testRoot)

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	args := []string{"read", "--path", "/test/param", "--region", "us-west-2", "--format", "github-env", "--file", testFile}
	testRoot.SetArgs(args)
	err := testRoot.Execute()

	_ = w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Errorf("GitHub env format test failed: %v", err)
	}

	if !containsString(buf.String(), "::add-mask::test-value") {
		t.Errorf("Expected masking command in stdout, got: %q", buf.String())
	}

	// Should write KEY=value to file
	content, _ := os.ReadFile(testFile)
	if string(content) != "PARAM=test-value\n" {
		t.Errorf("Expected 'PARAM=test-value\n' in file, got: %q", string(content))
	}
}

func TestReadFileWriteMode(t *testing.T) {
	tests := []struct {
		name   string
		format string
		want   string
	}{
		{
			name:   "env_overwrites",
			format: "env",
			want:   "export PARAM='test-value'\n",
		},
		{
			name:   "github_env_appends",
			format: "github-env",
			want:   "EXISTING=value\nPARAM=test-value\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rts := setupReadTest(t)
			defer rts.cleanup()

			testFile := filepath.Join(rts.tmpDir, "existing.env")
			err := os.WriteFile(testFile, []byte("EXISTING=value\n"), 0600)
			if err != nil {
				t.Fatalf("Failed to write existing file: %v", err)
			}

			testRoot := &cobra.Command{Use: "params2env"}
			setupReadFlags(t, testRoot)

			args := []string{"read", "--path", "/test/param", "--region", "us-west-2", "--format", tt.format, "--file", testFile}
			testRoot.SetArgs(args)
			err = testRoot.Execute()
			if err != nil {
				t.Fatalf("Execute() failed: %v", err)
			}

			content, err := os.ReadFile(testFile) //nolint:gosec // G304: path is a test temp file
			if err != nil {
				t.Fatalf("Failed to read output file: %v", err)
			}
			if string(content) != tt.want {
				t.Errorf("File content = %q, want %q", string(content), tt.want)
			}
		})
	}
}

func TestReadSingleLineGithubEnv(t *testing.T) {
	cleanup := setupExecuteTest(t)
	defer cleanup()
	setupRootCmd()

	tmpEnvFile := t.TempDir() + "/GITHUB_ENV"
	_ = os.Setenv("GITHUB_ENV", tmpEnvFile)
	readFormat = "github-env"

	rootCmd.SetArgs([]string{"read", "--path", "/test/singleline"})
	err := Execute(context.Background())
	if err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	data, err := os.ReadFile(tmpEnvFile)
	if err != nil {
		t.Fatalf("failed to read github env file: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, "test-value") {
		t.Errorf("Expected value 'test-value' in env file, got:\n%s", content)
	}
	if strings.Contains(content, "<<") {
		t.Errorf("Single-line value should not use a delimiter, got:\n%s", content)
	}
}

func TestReadMultiLineGithubEnv(t *testing.T) {
	cleanup := setupExecuteTest(t)
	defer cleanup()
	setupRootCmd()
	t.Setenv("GITHUB_ACTIONS", "true")

	multiLineValue := `line1
line2
line3`

	mockClient := &awstest.MockSSMClient{
		GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			return &ssm.GetParameterOutput{
				Parameter: &types.Parameter{Value: &multiLineValue},
			}, nil
		},
	}
	origNewClient := aws.NewClient
	aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
		return &aws.Client{SSMClient: mockClient}, nil
	}
	defer func() { aws.NewClient = origNewClient }()

	tmpEnvFile := t.TempDir() + "/GITHUB_ENV"
	_ = os.Setenv("GITHUB_ENV", tmpEnvFile)
	readFormat = "github-env"

	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"read", "--path", "/test/multiline"})
		err := Execute(context.Background())
		if err != nil {
			t.Fatalf("Execute() failed: %v", err)
		}
	})

	// Env file should contain a random delimiter block
	data, err := os.ReadFile(tmpEnvFile)
	if err != nil {
		t.Fatalf("failed to read github env file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "<<ghadelimiter_") {
		t.Errorf("Expected random delimiter syntax for multi-line value, got:\n%s", content)
	}

	// All lines preserved
	for _, line := range []string{"line1", "line2", "line3"} {
		if !strings.Contains(content, line) {
			t.Errorf("Expected line '%s' in env file, got:\n%s", line, content)
		}
	}

	// Each line should be masked separately
	expectedMasks := []string{
		"::add-mask::line1",
		"::add-mask::line2",
		"::add-mask::line3",
	}
	for _, mask := range expectedMasks {
		if !strings.Contains(out, mask) {
			t.Errorf("Expected mask %q in output, got:\n%s", mask, out)
		}
	}
}

func TestReadEnvShellFormat(t *testing.T) {
	cleanup := setupExecuteTest(t)
	defer cleanup()
	setupRootCmd()

	readFormat = "env"
	tmpFile := t.TempDir() + "/.env"
	readFile = tmpFile

	rootCmd.SetArgs([]string{"read", "--path", "/test/env"})
	err := Execute(context.Background())
	if err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	data, err := os.ReadFile(tmpFile)
	if err != nil {
		t.Fatalf("failed to read env file: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, `export`) {
		t.Errorf("Expected export line, got:\n%s", content)
	}
	if !strings.Contains(content, "test-value") {
		t.Errorf("Expected value 'test-value', got:\n%s", content)
	}
}

func TestShellQuote(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "plain", value: "test-value", want: `'test-value'`},
		{name: "empty", value: "", want: `''`},
		{name: "variable", value: "$HOME", want: `'$HOME'`},
		{name: "command_substitution", value: "$(echo INJECTED)", want: `'$(echo INJECTED)'`},
		{name: "backticks", value: "`echo INJECTED`", want: "'`echo INJECTED`'"},
		{name: "single_quote", value: "it's", want: `'it'\''s'`},
		{name: "double_quote", value: `say "hi"`, want: `'say "hi"'`},
		{name: "backslash", value: `a\nb`, want: `'a\nb'`},
		{name: "newline", value: "line1\nline2", want: "'line1\nline2'"},
		{name: "non_ascii", value: "gruesse aus Muenchen \u00fc\u4e16", want: "'gruesse aus Muenchen \u00fc\u4e16'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shellQuote(tt.value)
			if got != tt.want {
				t.Errorf("shellQuote(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestMaskValue(t *testing.T) {
	tests := []struct {
		name          string
		githubActions string
		value         string
		want          string
	}{
		{name: "in_github_actions", githubActions: "true", value: "secret", want: "::add-mask::secret\n"},
		{name: "in_github_actions_multi_line", githubActions: "true", value: "a\n\nb", want: "::add-mask::a\n::add-mask::b\n"},
		{name: "outside_github_actions", githubActions: "", value: "secret", want: ""},
		{name: "github_actions_false", githubActions: "false", value: "secret", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GITHUB_ACTIONS", tt.githubActions)
			got := captureOutput(func() {
				maskValue(tt.value)
			})
			if got != tt.want {
				t.Errorf("maskValue(%q) with GITHUB_ACTIONS=%q printed %q, want %q", tt.value, tt.githubActions, got, tt.want)
			}
		})
	}
}

func TestGithubEnvEntry(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "single_line", value: "test-value", want: "PARAM=test-value"},
		{name: "multi_line_without_trailing_newline", value: "a\nb", want: "PARAM<<DELIM\na\nb\nDELIM"},
		{name: "multi_line_with_trailing_newline", value: "a\nb\n", want: "PARAM<<DELIM\na\nb\nDELIM"},
		{name: "injection_attempt", value: "a\nEOF\nBASH_ENV=/tmp/x", want: "PARAM<<DELIM\na\nEOF\nBASH_ENV=/tmp/x\nDELIM"},
		{name: "value_contains_delimiter", value: "a\nDELIM\nBASH_ENV=/tmp/x", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := githubEnvEntry("PARAM", tt.value, "DELIM")
			if tt.wantErr {
				if err == nil {
					t.Errorf("githubEnvEntry(%q) expected error, got %q", tt.value, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("githubEnvEntry(%q) unexpected error: %v", tt.value, err)
			}
			if got != tt.want {
				t.Errorf("githubEnvEntry(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestFormatEnvName(t *testing.T) {
	tests := []struct {
		name      string
		paramPath string
		envName   string
		prefix    string
		cfg       *config.Config
		upper     bool
		want      string
		wantErr   bool
	}{
		{name: "derived_dash", paramPath: "/app/db-password", upper: true, want: "DB_PASSWORD"},
		{name: "derived_dot", paramPath: "/app/db.host", upper: false, want: "db_host"},
		{name: "derived_leading_digit", paramPath: "/app/1password", wantErr: true},
		{name: "explicit_valid", paramPath: "/app/x", envName: "MY_VAR", want: "MY_VAR"},
		{name: "explicit_dash_not_mapped", paramPath: "/app/x", envName: "MY-VAR", wantErr: true},
		{name: "explicit_semicolon", paramPath: "/app/x", envName: "A;rm -rf /", wantErr: true},
		{name: "explicit_newline", paramPath: "/app/x", envName: "A\nBASH_ENV", wantErr: true},
		{name: "flag_prefix_valid", paramPath: "/app/db-password", prefix: "MYAPP", upper: true, want: "MYAPP_DB_PASSWORD"},
		{name: "flag_prefix_invalid", paramPath: "/app/x", prefix: "MY-APP", wantErr: true},
		{name: "config_prefix_invalid", paramPath: "/app/x", cfg: &config.Config{EnvPrefix: "A=B"}, wantErr: true},
		{name: "explicit_ignores_flag_prefix", paramPath: "/app/x", envName: "LEGACY_KEY", prefix: "APP", want: "LEGACY_KEY"},
		{name: "explicit_ignores_config_prefix", paramPath: "/app/x", envName: "LEGACY_KEY", cfg: &config.Config{EnvPrefix: "APP"}, want: "LEGACY_KEY"},
	}

	origPrefix := readPrefix
	origUpper := readUpper
	defer func() {
		readPrefix = origPrefix
		readUpper = origUpper
	}()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readPrefix = tt.prefix
			readUpper = tt.upper

			got, err := formatEnvName(tt.paramPath, tt.envName, tt.cfg)
			if tt.wantErr {
				if err == nil {
					t.Errorf("formatEnvName(%q, %q) expected error, got %q", tt.paramPath, tt.envName, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("formatEnvName(%q, %q) unexpected error: %v", tt.paramPath, tt.envName, err)
			}
			if got != tt.want {
				t.Errorf("formatEnvName(%q, %q) = %q, want %q", tt.paramPath, tt.envName, got, tt.want)
			}
		})
	}
}

func TestGithubEnvRequiresFileDestination(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()

	origGithubEnv := os.Getenv("GITHUB_ENV")
	_ = os.Unsetenv("GITHUB_ENV")
	defer func() {
		if origGithubEnv != "" {
			_ = os.Setenv("GITHUB_ENV", origGithubEnv)
		}
	}()

	testRoot := &cobra.Command{Use: "params2env"}
	setupReadFlags(t, testRoot)

	args := []string{"read", "--path", "/test/param", "--region", "us-west-2", "--format", "github-env"}
	testRoot.SetArgs(args)
	err := testRoot.Execute()

	if err == nil {
		t.Error("Expected error when using github-env format without file destination, got none")
	}

	expectedError := "github-env format requires --file or GITHUB_ENV environment variable"
	if !containsString(err.Error(), expectedError) {
		t.Errorf("Expected error containing %q, got: %v", expectedError, err)
	}
}

func TestReadStatusLinesGoToStderr(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantStderr string
	}{
		{"env file output", "/test/status", "Reading parameter '/test/status'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cleanup := setupExecuteTest(t)
			defer cleanup()
			setupRootCmd()

			readFormat = "env"
			readFile = t.TempDir() + "/.env"

			var stdout string
			stderr := captureStderr(func() {
				stdout = captureOutput(func() {
					rootCmd.SetArgs([]string{"read", "--path", tt.path})
					err := Execute(context.Background())
					if err != nil {
						t.Fatalf("Execute() failed: %v", err)
					}
				})
			})

			if stdout != "" {
				t.Errorf("Expected empty stdout, got:\n%s", stdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("Expected %q on stderr, got:\n%s", tt.wantStderr, stderr)
			}
		})
	}
}

func TestReadBatchUsesMergedConfig(t *testing.T) {
	cfgRole := "arn:aws:iam::123456789012:role/cfg"
	flagRole := "arn:aws:iam::123456789012:role/flag"
	baseConfig := "region: eu-central-1\nrole: " + cfgRole + "\nparams:\n  - name: /app/a\n"
	paramRegionConfig := "region: eu-central-1\nrole: " + cfgRole + "\nparams:\n  - name: /app/a\n    region: eu-west-1\n"

	tests := []struct {
		name       string
		config     string
		addFile    bool
		envRegion  string
		args       []string
		wantRegion string
		wantRole   string
		wantFile   string
		wantStderr string
	}{
		{
			name:       "config role is used",
			config:     baseConfig,
			wantRegion: "eu-central-1",
			wantRole:   cfgRole,
		},
		{
			name:       "role flag wins over config",
			config:     baseConfig,
			args:       []string{"--role", flagRole},
			wantRegion: "eu-central-1",
			wantRole:   flagRole,
		},
		{
			name:       "region flag wins over config",
			config:     baseConfig,
			args:       []string{"--region", "us-east-1"},
			wantRegion: "us-east-1",
			wantRole:   cfgRole,
		},
		{
			name:       "param region wins over region flag",
			config:     paramRegionConfig,
			args:       []string{"--region", "us-east-1"},
			wantRegion: "eu-west-1",
			wantRole:   cfgRole,
		},
		{
			name:       "config file is used for github-env",
			config:     baseConfig + "format: github-env\n",
			addFile:    true,
			wantRegion: "eu-central-1",
			wantRole:   cfgRole,
			wantFile:   "A=v-/app/a\n",
		},
		{
			name:       "status line shows config region",
			config:     baseConfig,
			addFile:    true,
			wantRegion: "eu-central-1",
			wantRole:   cfgRole,
			wantFile:   "export A='v-/app/a'\n",
			wantStderr: "Reading parameter '/app/a' from region 'eu-central-1'",
		},
		{
			name:       "status line shows param region",
			config:     paramRegionConfig,
			addFile:    true,
			wantRegion: "eu-west-1",
			wantRole:   cfgRole,
			wantFile:   "export A='v-/app/a'\n",
			wantStderr: "Reading parameter '/app/a' from region 'eu-west-1'",
		},
		{
			name:       "status line shows AWS_REGION",
			config:     "role: " + cfgRole + "\nparams:\n  - name: /app/a\n",
			addFile:    true,
			envRegion:  "eu-west-1",
			wantRegion: "eu-west-1",
			wantRole:   cfgRole,
			wantFile:   "export A='v-/app/a'\n",
			wantStderr: "Reading parameter '/app/a' from region 'eu-west-1'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AWS_REGION", tt.envRegion)
			t.Setenv("GITHUB_ENV", "")
			t.Setenv("GITHUB_ACTIONS", "")

			outFile := filepath.Join(home, "out.env")
			config := tt.config
			if tt.addFile {
				config += "file: " + outFile + "\n"
			}
			writeHomeConfig(t, home, config)

			var gotRegion string
			var gotRole string
			mockClient := &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, input *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					value := "v-" + *input.Name
					return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value}}, nil
				},
			}
			origNewClient := aws.NewClient
			defer func() { aws.NewClient = origNewClient }()
			aws.NewClient = func(_ context.Context, region, role string) (*aws.Client, error) {
				gotRegion = region
				gotRole = role
				return &aws.Client{SSMClient: mockClient}, nil
			}

			testRoot := &cobra.Command{Use: "params2env"}
			setupReadFlags(t, testRoot)
			testRoot.SetArgs(append([]string{"read"}, tt.args...))

			var execErr error
			stderr := captureStderr(func() {
				_ = captureOutput(func() {
					execErr = testRoot.Execute()
				})
			})
			if execErr != nil {
				t.Fatalf("Execute() failed: %v", execErr)
			}

			if gotRegion != tt.wantRegion {
				t.Errorf("region = %q, want %q", gotRegion, tt.wantRegion)
			}
			if gotRole != tt.wantRole {
				t.Errorf("role = %q, want %q", gotRole, tt.wantRole)
			}
			if tt.wantFile != "" {
				assertFileContent(t, outFile, tt.wantFile)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

// assertFileContent fails the test if the file at path does not hold want.
func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path) //nolint:gosec // G304: path is in the test's temp dir
	if err != nil {
		t.Fatalf("Failed to read output file: %v", err)
	}
	if string(content) != want {
		t.Errorf("file content = %q, want %q", string(content), want)
	}
}

// writeHomeConfig writes content as the global config in home.
func writeHomeConfig(t *testing.T, home, content string) {
	t.Helper()
	err := os.WriteFile(filepath.Join(home, ".params2env.yaml"), []byte(content), 0600)
	if err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}
}

func TestBatchReadReusesClientPerRegion(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   map[string]int
	}{
		{
			name:   "three parameters in two regions",
			config: "region: eu-central-1\nparams:\n  - name: /app/a\n  - name: /app/b\n    region: us-east-1\n  - name: /app/c\n",
			want:   map[string]int{"eu-central-1": 1, "us-east-1": 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AWS_REGION", "")
			writeHomeConfig(t, home, tt.config)

			value := "v"
			mockClient := &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value}}, nil
				},
			}
			clientsPerRegion := map[string]int{}
			origNewClient := aws.NewClient
			defer func() { aws.NewClient = origNewClient }()
			aws.NewClient = func(_ context.Context, region, _ string) (*aws.Client, error) {
				clientsPerRegion[region]++
				return &aws.Client{SSMClient: mockClient}, nil
			}

			root := &cobra.Command{Use: "params2env", SilenceUsage: true, SilenceErrors: true}
			root.AddCommand(resetAndRegisterFlags("read"))
			root.SetArgs([]string{"read"})

			var execErr error
			_ = captureOutput(func() {
				execErr = root.Execute()
			})

			if execErr != nil {
				t.Fatalf("Execute() error = %v", execErr)
			}
			if !maps.Equal(clientsPerRegion, tt.want) {
				t.Errorf("clients per region = %v, want %v", clientsPerRegion, tt.want)
			}
		})
	}
}
