// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/smithy-go"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

func TestGetReplicaKMSKeyID(t *testing.T) {
	tests := []struct {
		name        string
		kmsKeyID    string
		region      string
		expected    string
		expectError bool
		errMsg      string
	}{
		{
			name:     "multi_region_arn",
			kmsKeyID: "arn:aws:kms:us-east-1:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
			region:   "us-west-2",
			expected: "arn:aws:kms:us-west-2:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
		},
		{
			name:     "multi_region_arn_keeps_partition",
			kmsKeyID: "arn:aws-eusc:kms:eusc-de-east-1:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
			region:   "eusc-de-west-1",
			expected: "arn:aws-eusc:kms:eusc-de-west-1:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
		},
		{
			name:     "multi_region_key_id",
			kmsKeyID: "mrk-1234abcd12ab34cd56ef1234567890ab",
			region:   "us-west-2",
			expected: "mrk-1234abcd12ab34cd56ef1234567890ab",
		},
		{
			name:     "alias",
			kmsKeyID: "alias/my-key",
			region:   "us-west-2",
			expected: "alias/my-key",
		},
		{
			name:     "alias_arn",
			kmsKeyID: "arn:aws:kms:us-east-1:123456789012:alias/my-key",
			region:   "us-west-2",
			expected: "arn:aws:kms:us-west-2:123456789012:alias/my-key",
		},
		{
			name:        "single_region_key_id",
			kmsKeyID:    "12345678-1234-1234-1234-123456789012",
			region:      "us-west-2",
			expectError: true,
			errMsg:      "use an alias or a multi-Region key (mrk-)",
		},
		{
			name:        "single_region_arn",
			kmsKeyID:    "arn:aws:kms:us-east-1:123456789012:key/12345678-1234-1234-1234-123456789012",
			region:      "us-west-2",
			expectError: true,
			errMsg:      "use an alias or a multi-Region key (mrk-)",
		},
		{
			name:        "invalid_arn_too_few_parts",
			kmsKeyID:    "arn:aws:kms:us-east-1",
			region:      "us-west-2",
			expectError: true,
			errMsg:      "invalid KMS ARN format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := getReplicaKMSKeyID(tt.kmsKeyID, tt.region)

			if (err != nil) != tt.expectError {
				t.Errorf("getReplicaKMSKeyID() error = %v, expectError %v", err, tt.expectError)
				return
			}

			if tt.expectError {
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("getReplicaKMSKeyID() error = %v, want error containing %q", err, tt.errMsg)
				}
				return
			}

			if result == nil {
				t.Error("getReplicaKMSKeyID() returned nil result for valid input")
				return
			}
			if *result != tt.expected {
				t.Errorf("getReplicaKMSKeyID() = %q, want %q", *result, tt.expected)
			}
		})
	}
}

func TestRunCreateChecksReplicaKMSBeforeWrite(t *testing.T) {
	ts := setupTest(t)
	defer ts.cleanup()

	tests := []struct {
		name       string
		kms        string
		wantErr    bool
		wantKeyIDs []string
	}{
		{
			name:       "single_region_arn_fails_before_write",
			kms:        "arn:aws:kms:us-west-2:123456789012:key/12345678-1234-1234-1234-123456789012",
			wantErr:    true,
			wantKeyIDs: nil,
		},
		{
			name:    "multi_region_arn_writes_both_regions",
			kms:     "arn:aws:kms:us-west-2:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
			wantErr: false,
			wantKeyIDs: []string{
				"arn:aws:kms:us-west-2:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
				"arn:aws:kms:eu-west-1:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotKeyIDs []string
			ts.setupMockClient(&awstest.MockSSMClient{
				PutParamFunc: func(_ context.Context, input *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					gotKeyIDs = append(gotKeyIDs, *input.KeyId)
					return &ssm.PutParameterOutput{}, nil
				},
			})

			setupCreateFlags()
			testRoot.AddCommand(createCmd)
			testRoot.SetArgs([]string{
				"create",
				"--path", "/test/param",
				"--value", "secret",
				"--type", "SecureString",
				"--kms", tt.kms,
				"--region", "us-west-2",
				"--replica", "eu-west-1",
			})

			err := testRoot.Execute()
			if (err != nil) != tt.wantErr {
				t.Fatalf("runCreate() error = %v, wantErr %v", err, tt.wantErr)
			}

			if len(gotKeyIDs) != len(tt.wantKeyIDs) {
				t.Fatalf("PutParameter calls = %v, want %v", gotKeyIDs, tt.wantKeyIDs)
			}
			for i := range tt.wantKeyIDs {
				if gotKeyIDs[i] != tt.wantKeyIDs[i] {
					t.Errorf("KeyId of call %d = %q, want %q", i, gotKeyIDs[i], tt.wantKeyIDs[i])
				}
			}
		})
	}
}

func TestCreateInReplicaRegionKMSHint(t *testing.T) {
	ts := setupTest(t)
	defer ts.cleanup()

	tests := []struct {
		name     string
		apiErr   error
		wantHint bool
	}{
		{
			name:     "invalid_key_id",
			apiErr:   &smithy.GenericAPIError{Code: "InvalidKeyId", Message: "The query key ID isn't valid."},
			wantHint: true,
		},
		{
			name:     "other_error_mentions_kms",
			apiErr:   &smithy.GenericAPIError{Code: "ValidationException", Message: "KMS value too long"},
			wantHint: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts.setupMockClient(&awstest.MockSSMClient{
				PutParamFunc: func(_ context.Context, _ *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					return nil, tt.apiErr
				},
			})
			createPath = "/test/param"
			createValue = "test"
			createType = "SecureString"
			createReplica = "eu-west-1"
			t.Cleanup(func() {
				createReplica = ""
			})
			replicaKMSKeyID := "alias/test"

			err := createInReplicaRegion(context.Background(), &replicaKMSKeyID)
			if err == nil {
				t.Fatal("expected error, got none")
			}

			gotHint := strings.Contains(err.Error(), "Hint:")
			if gotHint != tt.wantHint {
				t.Errorf("hint in error = %v, want %v, error: %v", gotHint, tt.wantHint, err)
			}
		})
	}
}

func TestRunCreateReplicaFailure(t *testing.T) {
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
			errorContains: "parameter '/test/param' was created in region 'us-west-2' but not in replica region 'eu-west-1'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			callCount := 0
			ts.setupMockClient(&awstest.MockSSMClient{
				PutParamFunc: func(_ context.Context, _ *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					callCount++
					if callCount == 1 {
						return &ssm.PutParameterOutput{}, nil
					}
					return nil, tt.replicaErr
				},
			})

			setupCreateFlags()
			testRoot.AddCommand(createCmd)
			testRoot.SetArgs([]string{"create", "--path", "/test/param", "--value", "test", "--region", "us-west-2", "--replica", "eu-west-1"})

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
