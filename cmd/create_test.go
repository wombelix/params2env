// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/wombelix/params2env/internal/aws/awstest"
	"github.com/wombelix/params2env/internal/config"
)

type createFlags struct {
	path        string
	value       string
	region      string
	role        string
	replica     string
	description string
	kms         string
	paramType   string
}

func TestRunCreate(t *testing.T) {
	ts := setupTest(t)
	defer ts.cleanup()

	tests := []struct {
		name       string
		flags      createFlags
		stdinValue string
		wantErr    bool
	}{
		{
			name:    "missing_path",
			flags:   createFlags{value: "test"},
			wantErr: true,
		},
		{
			name:    "basic_create_with_value_flag",
			flags:   createFlags{path: "/test/param", value: "test", region: "us-west-2"},
			wantErr: false,
		},
		{
			name:    "create_with_description_value_flag",
			flags:   createFlags{path: "/test/param", value: "test", description: "Test parameter", region: "us-west-2"},
			wantErr: false,
		},
		{
			name:    "create_with_replica_value_flag",
			flags:   createFlags{path: "/test/param", value: "test", region: "us-west-2", replica: "eu-west-1"},
			wantErr: false,
		},
		{
			name:       "create_string_via_stdin",
			flags:      createFlags{path: "/test/param", region: "us-west-2"},
			stdinValue: "test-from-stdin",
			wantErr:    false,
		},
		{
			name:       "create_securestring_via_stdin",
			flags:      createFlags{path: "/test/param", paramType: "SecureString", kms: "alias/aws/ssm", region: "us-west-2"},
			stdinValue: "mysecretvalue",
			wantErr:    false,
		},
		{
			name:       "no_value_no_stdin",
			flags:      createFlags{path: "/test/param", region: "us-west-2"},
			stdinValue: "",
			wantErr:    true,
		},
		{
			name:    "invalid_type",
			flags:   createFlags{path: "/test/param", value: "test", paramType: "Invalid", region: "us-west-2"},
			wantErr: true,
		},
		{
			name:    "aws_client_error",
			flags:   createFlags{path: "/test/param", value: "test", region: "invalid-region"},
			wantErr: true,
		},
		{
			name:    "same_region_validation",
			flags:   createFlags{path: "/test/param", value: "test", region: "us-west-2", replica: "us-west-2"},
			wantErr: true,
		},
		{
			name:       "secure_string_without_kms",
			flags:      createFlags{path: "/test/param", paramType: "SecureString", region: "us-west-2"},
			stdinValue: "secret",
			wantErr:    true,
		},
		{
			name:       "secure_string_with_kms",
			flags:      createFlags{path: "/test/param", paramType: "SecureString", kms: "alias/test-key", region: "us-west-2"},
			stdinValue: "mysecret",
			wantErr:    false,
		},
		{
			name:       "secure_string_empty_stdin_no_value",
			flags:      createFlags{path: "/test/param", paramType: "SecureString", kms: "alias/test-key", region: "us-west-2"},
			stdinValue: "",
			wantErr:    true,
		},
		{
			name:       "value_with_spaces_preserved",
			flags:      createFlags{path: "/test/param", region: "us-west-2"},
			stdinValue: "  value with spaces  ",
			wantErr:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts.output.Reset()

			mockClient := &awstest.MockSSMClient{
				PutParamFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					return &ssm.PutParameterOutput{}, nil
				},
			}
			ts.setupMockClient(mockClient)

			oldStdin := os.Stdin
			if tt.flags.value == "" {
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatalf("Failed to create pipe: %v", err)
				}
				if tt.stdinValue != "" {
					_, err = w.WriteString(tt.stdinValue + "\n")
					if err != nil {
						t.Fatalf("Failed to write to pipe: %v", err)
					}
				}
				err = w.Close()
				if err != nil {
					t.Fatalf("Failed to close pipe: %v", err)
				}
				os.Stdin = r
			}
			defer func() { os.Stdin = oldStdin }()

			setupCreateFlags()
			testRoot.AddCommand(createCmd)

			args := buildArgs("create", map[string]string{
				"path":        tt.flags.path,
				"value":       tt.flags.value,
				"region":      tt.flags.region,
				"role":        tt.flags.role,
				"replica":     tt.flags.replica,
				"description": tt.flags.description,
				"kms":         tt.flags.kms,
				"type":        tt.flags.paramType,
			})

			testRoot.SetArgs(args)
			err := testRoot.Execute()

			if (err != nil) != tt.wantErr {
				t.Errorf("runCreate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRunCreateWithConfig(t *testing.T) {
	ts := setupTest(t)
	defer ts.cleanup()

	configContent := []byte(`
region: us-east-1
role: arn:aws:iam::123456789012:role/test
`)
	ts.setupConfigFile(t, configContent)

	mockClient := &awstest.MockSSMClient{
		PutParamFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
			return &ssm.PutParameterOutput{}, nil
		},
	}
	ts.setupMockClient(mockClient)

	tests := []struct {
		name    string
		cfg     *config.Config
		flags   createFlags
		wantErr bool
	}{
		{
			name:    "use config defaults",
			cfg:     &config.Config{},
			flags:   createFlags{path: "/test/param", value: "test"},
			wantErr: false,
		},
		{
			name:    "override config region",
			cfg:     &config.Config{Region: "us-east-1"},
			flags:   createFlags{path: "/test/param", value: "test", region: "us-west-2"},
			wantErr: false,
		},
		{
			name: "override config role",
			cfg: &config.Config{
				Role: "arn:aws:iam::123456789012:role/other",
			},
			flags: createFlags{
				path:  "/test/param",
				value: "test-value",
				role:  "arn:aws:iam::123456789012:role/test",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts.output.Reset()

			setupCreateFlags()
			testRoot.AddCommand(createCmd)

			args := buildArgs("create", map[string]string{
				"path":    tt.flags.path,
				"value":   tt.flags.value,
				"region":  tt.flags.region,
				"role":    tt.flags.role,
				"replica": tt.flags.replica,
			})

			testRoot.SetArgs(args)
			err := testRoot.Execute()

			if (err != nil) != tt.wantErr {
				t.Errorf("runCreate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestExplicitEmptyValueFlag(t *testing.T) {
	ts := setupTest(t)
	t.Cleanup(ts.cleanup)

	mockClient := &awstest.MockSSMClient{
		PutParamFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
			return &ssm.PutParameterOutput{}, nil
		},
	}
	ts.setupMockClient(mockClient)

	setupCreateFlags()
	testRoot.AddCommand(createCmd)

	// Explicitly pass --value ''
	testRoot.SetArgs([]string{"create", "--path", "/test/param", "--value", "", "--region", "us-west-2"})
	err := testRoot.Execute()

	if err == nil {
		t.Error("expected error for explicit empty value, got nil")
	}
	if err != nil && err.Error() != "value cannot be empty" {
		t.Errorf("unexpected error: %v", err)
	}
}
