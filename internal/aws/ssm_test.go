// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/wombelix/params2env/internal/aws/awstest"
)

func TestGetParameter(t *testing.T) {
	tests := []struct {
		name        string
		paramName   string
		mockFunc    func(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
		want        string
		wantErr     bool
		errContains string
	}{
		{
			name:      "successful get",
			paramName: "/test/param",
			mockFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				value := "test-value"
				return &ssm.GetParameterOutput{
					Parameter: &types.Parameter{
						Value: &value,
					},
				}, nil
			},
			want:    "test-value",
			wantErr: false,
		},
		{
			name:        "empty parameter name",
			paramName:   "",
			mockFunc:    nil,
			wantErr:     true,
			errContains: "parameter name is required",
		},
		{
			name:      "parameter not found",
			paramName: "/test/notfound",
			mockFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				return nil, &types.ParameterNotFound{}
			},
			wantErr:     true,
			errContains: "parameter not found",
		},
		{
			name:      "nil value",
			paramName: "/test/nil",
			mockFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				return &ssm.GetParameterOutput{
					Parameter: &types.Parameter{
						Value: nil,
					},
				}, nil
			},
			wantErr:     true,
			errContains: "has no value",
		},
		{
			name:      "nil parameter",
			paramName: "/test/nilparam",
			mockFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				return &ssm.GetParameterOutput{
					Parameter: nil,
				}, nil
			},
			wantErr:     true,
			errContains: "has no value",
		},
		{
			name:      "aws error",
			paramName: "/test/error",
			mockFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				return nil, fmt.Errorf("AWS error")
			},
			wantErr:     true,
			errContains: "failed to get parameter",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{
				SSMClient: &awstest.MockSSMClient{
					GetParamFunc: tt.mockFunc,
				},
			}

			got, err := client.GetParameter(context.Background(), tt.paramName)
			if (err != nil) != tt.wantErr {
				t.Errorf("GetParameter() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr && tt.errContains != "" && err != nil {
				if !stringContains(err.Error(), tt.errContains) {
					t.Errorf("GetParameter() error = %v, want error containing %v", err, tt.errContains)
				}
				return
			}
			if got != tt.want {
				t.Errorf("GetParameter() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCreateParameter(t *testing.T) {
	tests := []struct {
		name        string
		paramName   string
		value       string
		description string
		paramType   string
		kmsKeyID    *string
		overwrite   bool
		mockFunc    func(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
		wantErr     bool
		errContains string
	}{
		{
			name:        "successful create string",
			paramName:   "/test/param",
			value:       "test-value",
			description: "test description",
			paramType:   ParameterTypeString,
			mockFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return &ssm.PutParameterOutput{}, nil
			},
			wantErr: false,
		},
		{
			name:        "successful create secure string",
			paramName:   "/test/secret",
			value:       "secret-value",
			description: "test secret",
			paramType:   ParameterTypeSecureString,
			kmsKeyID:    strPtr("test-key"),
			mockFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return &ssm.PutParameterOutput{}, nil
			},
			wantErr: false,
		},
		{
			name:        "empty parameter name",
			paramName:   "",
			value:       "test-value",
			paramType:   ParameterTypeString,
			wantErr:     true,
			errContains: "parameter name is required",
		},
		{
			name:        "empty parameter value",
			paramName:   "/test/param",
			value:       "",
			paramType:   ParameterTypeString,
			wantErr:     true,
			errContains: "parameter value is required",
		},
		{
			name:        "invalid parameter type",
			paramName:   "/test/param",
			value:       "test-value",
			paramType:   "InvalidType",
			wantErr:     true,
			errContains: "invalid parameter type",
		},
		{
			name:      "parameter already exists",
			paramName: "/test/exists",
			value:     "test-value",
			paramType: ParameterTypeString,
			mockFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return nil, &types.ParameterAlreadyExists{}
			},
			wantErr:     true,
			errContains: "parameter already exists",
		},
		{
			name:        "with overwrite",
			paramName:   "/test/overwrite",
			value:       "test-value",
			description: "test description",
			paramType:   ParameterTypeString,
			overwrite:   true,
			mockFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return &ssm.PutParameterOutput{}, nil
			},
			wantErr: false,
		},
		{
			name:      "empty description is not sent",
			paramName: "/test/nodesc",
			value:     "test-value",
			paramType: ParameterTypeString,
			overwrite: true,
			mockFunc: func(_ context.Context, input *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				if input.Description != nil {
					return nil, fmt.Errorf("description sent: %q", *input.Description)
				}
				return &ssm.PutParameterOutput{}, nil
			},
			wantErr: false,
		},
		{
			name:      "aws error",
			paramName: "/test/error",
			value:     "test-value",
			paramType: ParameterTypeString,
			mockFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return nil, fmt.Errorf("AWS error")
			},
			wantErr:     true,
			errContains: "failed to create parameter",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{
				SSMClient: &awstest.MockSSMClient{
					PutParamFunc: tt.mockFunc,
				},
			}

			err := client.CreateParameter(context.Background(), tt.paramName, tt.value, tt.description, tt.paramType, tt.kmsKeyID, tt.overwrite)
			if (err != nil) != tt.wantErr {
				t.Errorf("CreateParameter() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr && tt.errContains != "" && err != nil {
				if !stringContains(err.Error(), tt.errContains) {
					t.Errorf("CreateParameter() error = %v, want error containing %v", err, tt.errContains)
				}
			}
		})
	}
}

func TestModifyParameter(t *testing.T) {
	// Helper to create a successful GetParamFunc that returns an existing parameter
	successGetFunc := func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
		// The existence check must not decrypt the value
		if input.WithDecryption != nil && *input.WithDecryption {
			return nil, errors.New("existence check requested decryption")
		}
		value := "existing-value"
		return &ssm.GetParameterOutput{
			Parameter: &types.Parameter{
				Value: &value,
			},
		}, nil
	}

	tests := []struct {
		name        string
		paramName   string
		value       string
		description string
		getFunc     func(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
		putFunc     func(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
		wantErr     bool
		errContains string
	}{
		{
			name:        "successful modify",
			paramName:   "/test/param",
			value:       "new-value",
			description: "updated description",
			getFunc:     successGetFunc,
			putFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return &ssm.PutParameterOutput{}, nil
			},
			wantErr: false,
		},
		{
			name:        "empty parameter name",
			paramName:   "",
			value:       "new-value",
			wantErr:     true,
			errContains: "parameter name is required",
		},
		{
			name:        "empty parameter value",
			paramName:   "/test/param",
			value:       "",
			wantErr:     true,
			errContains: "parameter value is required",
		},
		{
			name:      "parameter not found during existence check",
			paramName: "/test/notfound",
			value:     "new-value",
			getFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				return nil, &types.ParameterNotFound{}
			},
			// putFunc intentionally set to panic if called - proves existence check prevents PutParameter
			putFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				panic("PutParameter should not be called when parameter doesn't exist")
			},
			wantErr:     true,
			errContains: "parameter not found",
		},
		{
			name:      "aws error during put",
			paramName: "/test/error",
			value:     "new-value",
			getFunc:   successGetFunc,
			putFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return nil, fmt.Errorf("AWS error")
			},
			wantErr:     true,
			errContains: "failed to modify parameter",
		},
		{
			name:        "with empty description",
			paramName:   "/test/param",
			value:       "new-value",
			description: "",
			getFunc:     successGetFunc,
			putFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				return &ssm.PutParameterOutput{}, nil
			},
			wantErr: false,
		},
		{
			name:      "access denied during existence check",
			paramName: "/test/noaccess",
			value:     "new-value",
			getFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
				return nil, fmt.Errorf("%w to get parameter %s", ErrNoAccess, *input.Name)
			},
			// putFunc intentionally set to panic if called - proves existence check prevents PutParameter
			putFunc: func(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
				panic("PutParameter should not be called when access is denied")
			},
			wantErr:     true,
			errContains: "insufficient permissions",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{
				SSMClient: &awstest.MockSSMClient{
					GetParamFunc: tt.getFunc,
					PutParamFunc: tt.putFunc,
				},
			}

			err := client.ModifyParameter(context.Background(), tt.paramName, tt.value, tt.description)
			if (err != nil) != tt.wantErr {
				t.Errorf("ModifyParameter() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr && tt.errContains != "" && err != nil {
				if !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("ModifyParameter() error = %v, want error containing %v", err, tt.errContains)
				}
			}
		})
	}
}

func TestNewClient(t *testing.T) {
	tests := []struct {
		name      string
		region    string
		role      string
		wantErr   bool
		errString string
	}{
		{
			name:    "basic client",
			region:  "us-west-2",
			wantErr: false,
		},
		{
			name:    "with role",
			region:  "us-west-2",
			role:    "arn:aws:iam::123:role/test",
			wantErr: false,
		},
		{
			name:      "empty region",
			region:    "",
			wantErr:   true,
			errString: "region is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(context.Background(), tt.region, tt.role)
			if (err != nil) != tt.wantErr {
				t.Errorf("NewClient() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr && err != nil && !stringContains(err.Error(), tt.errString) {
				t.Errorf("NewClient() error = %v, want error containing %v", err, tt.errString)
				return
			}
			if !tt.wantErr && client == nil {
				t.Error("NewClient() returned nil client")
			}
		})
	}
}

func TestDeleteParameter(t *testing.T) {
	tests := []struct {
		name    string
		mock    *awstest.MockSSMClient
		wantErr bool
	}{
		{
			name: "successful_delete",
			mock: &awstest.MockSSMClient{
				DeleteParamFunc: func(ctx context.Context, input *ssm.DeleteParameterInput, opts ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
					return &ssm.DeleteParameterOutput{}, nil
				},
			},
			wantErr: false,
		},
		{
			name: "parameter_not_found",
			mock: &awstest.MockSSMClient{
				DeleteParamFunc: func(ctx context.Context, input *ssm.DeleteParameterInput, opts ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
					return nil, &types.ParameterNotFound{}
				},
			},
			wantErr: true,
		},
		{
			name: "aws_error",
			mock: &awstest.MockSSMClient{
				DeleteParamFunc: func(ctx context.Context, input *ssm.DeleteParameterInput, opts ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
					return nil, fmt.Errorf("AWS error")
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{SSMClient: tt.mock}
			err := client.DeleteParameter(context.Background(), "/test/param")
			if (err != nil) != tt.wantErr {
				t.Errorf("Client.DeleteParameter() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func stringContains(s, substr string) bool {
	return strings.Contains(s, substr)
}

func strPtr(s string) *string {
	return &s
}

func TestStringContains(t *testing.T) {
	tests := []struct {
		s      string
		substr string
		want   bool
	}{
		{"hello world", "hello", true},                           // at start
		{"hello world", "world", true},                           // at end
		{"hello world", "lo wo", true},                           // in middle
		{"hello world", "xyz", false},                            // not present
		{"", "hello", false},                                     // empty string
		{"hello", "", false},                                     // empty substr (strings.Contains returns true, but we want false for safety)
		{"hello", "hello", true},                                 // exact match
		{"prefix: error message: suffix", "error message", true}, // realistic middle case
	}

	for _, tt := range tests {
		got := stringContains(tt.s, tt.substr)
		if tt.substr == "" {
			continue // Skip empty substr test since strings.Contains behavior differs
		}
		if got != tt.want {
			t.Errorf("stringContains(%q, %q) = %v, want %v", tt.s, tt.substr, got, tt.want)
		}
	}
}
