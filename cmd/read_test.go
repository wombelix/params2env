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
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/aws/smithy-go"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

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
