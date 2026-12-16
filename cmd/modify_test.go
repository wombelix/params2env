// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

type modifyFlags struct {
	path        string
	value       string
	region      string
	role        string
	replica     string
	description string
}

func TestRunModify(t *testing.T) {
	ts := setupTest(t)
	t.Cleanup(ts.cleanup)

	tests := []struct {
		name       string
		flags      modifyFlags
		stdinValue string
		wantErr    bool
	}{
		{
			name:    "missing path",
			flags:   modifyFlags{},
			wantErr: true,
		},
		{
			name:    "basic_modify_with_value_flag",
			flags:   modifyFlags{path: "/test/param", value: "test"},
			wantErr: false,
		},
		{
			name:       "modify_via_stdin",
			flags:      modifyFlags{path: "/test/param"},
			stdinValue: "value-from-stdin",
			wantErr:    false,
		},
		{
			name:       "no_value_no_stdin",
			flags:      modifyFlags{path: "/test/param"},
			stdinValue: "",
			wantErr:    true,
		},
		{
			name:    "aws_client_error",
			flags:   modifyFlags{path: "/test/param", value: "test", region: "invalid-region"},
			wantErr: true,
		},
		{
			name:    "same_region_validation",
			flags:   modifyFlags{path: "/test/param", value: "test", region: "us-west-2", replica: "us-west-2"},
			wantErr: true,
		},
		{
			name:    "invalid_path_format",
			flags:   modifyFlags{path: "invalid/path", value: "test"},
			wantErr: true,
		},
		{
			name:    "invalid_role_arn",
			flags:   modifyFlags{path: "/test/param", value: "test", role: "invalid-role"},
			wantErr: true,
		},
		{
			name:       "value_with_spaces_preserved",
			flags:      modifyFlags{path: "/test/param"},
			stdinValue: "  value with spaces  ",
			wantErr:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts.output.Reset()

			existingValue := "existing-value"
			mockClient := &awstest.MockSSMClient{
				GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return &ssm.GetParameterOutput{
						Parameter: &ssmtypes.Parameter{
							Value: &existingValue,
						},
					}, nil
				},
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

			setupModifyFlags()
			testRoot.AddCommand(modifyCmd)

			args := buildArgs("modify", map[string]string{
				"path":        tt.flags.path,
				"value":       tt.flags.value,
				"region":      tt.flags.region,
				"role":        tt.flags.role,
				"replica":     tt.flags.replica,
				"description": tt.flags.description,
			})

			testRoot.SetArgs(args)
			err := testRoot.Execute()

			if (err != nil) != tt.wantErr {
				t.Errorf("runModify() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestReadModifyValueInteractive(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantValue string
	}{
		{name: "single line from stdin", input: "value\n", wantValue: "value"},
		{name: "multi-line value from stdin", input: "line1\nline2\n", wantValue: "line1\nline2"},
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

			value, err := readModifyValueInteractive()
			if err != nil {
				t.Fatalf("readModifyValueInteractive() error = %v", err)
			}
			if value != tt.wantValue {
				t.Errorf("readModifyValueInteractive() = %q, want %q", value, tt.wantValue)
			}
		})
	}
}

func TestRunModifyReplicaFailure(t *testing.T) {
	ts := setupTest(t)
	t.Cleanup(ts.cleanup)

	tests := []struct {
		name          string
		replicaErr    error
		errorContains string
	}{
		{
			name:          "replica_write_fails_after_primary",
			replicaErr:    errors.New("replica write failed"),
			errorContains: "parameter '/test/param' was modified in region 'us-west-2' but not in replica region 'eu-west-1'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existingValue := "existing-value"
			callCount := 0
			ts.setupMockClient(&awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Value: &existingValue}}, nil
				},
				PutParamFunc: func(_ context.Context, _ *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					callCount++
					if callCount == 1 {
						return &ssm.PutParameterOutput{}, nil
					}
					return nil, tt.replicaErr
				},
			})

			setupModifyFlags()
			testRoot.AddCommand(modifyCmd)
			testRoot.SetArgs([]string{"modify", "--path", "/test/param", "--value", "test", "--region", "us-west-2", "--replica", "eu-west-1"})

			err := testRoot.Execute()
			if err == nil {
				t.Fatal("expected error, got none")
			}
			if !strings.Contains(err.Error(), tt.errorContains) {
				t.Errorf("error = %v, should contain %q", err, tt.errorContains)
			}
			if !strings.Contains(err.Error(), tt.replicaErr.Error()) {
				t.Errorf("error = %v, should contain the replica error %q", err, tt.replicaErr)
			}
		})
	}
}
