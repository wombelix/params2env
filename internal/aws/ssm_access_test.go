// SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/aws/smithy-go"

	"github.com/wombelix/params2env/internal/aws/awstest"
)

// errAccessDenied is the error SSM returns when IAM denies the call.
var errAccessDenied = &smithy.GenericAPIError{Code: "AccessDeniedException", Message: "not authorized"}

func TestGetParameterAccessDenied(t *testing.T) {
	tests := []struct {
		name      string
		paramName string
	}{
		{name: "access_denied", paramName: "/test/param"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return nil, errAccessDenied
				},
			}
			client := &Client{SSMClient: mock}

			_, err := client.GetParameter(context.Background(), tt.paramName)
			if !errors.Is(err, ErrNoAccess) {
				t.Errorf("GetParameter() error = %v, want %v", err, ErrNoAccess)
			}
		})
	}
}

func TestCreateParameterAccessDenied(t *testing.T) {
	tests := []struct {
		name      string
		paramName string
	}{
		{name: "access_denied", paramName: "/test/param"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &awstest.MockSSMClient{
				PutParamFunc: func(_ context.Context, _ *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					return nil, errAccessDenied
				},
			}
			client := &Client{SSMClient: mock}

			err := client.CreateParameter(context.Background(), tt.paramName, "value", "", ParameterTypeString, nil, false)
			if !errors.Is(err, ErrNoAccess) {
				t.Errorf("CreateParameter() error = %v, want %v", err, ErrNoAccess)
			}
		})
	}
}

func TestModifyParameterAccessDenied(t *testing.T) {
	tests := []struct {
		name      string
		paramName string
	}{
		{name: "access_denied_on_put", paramName: "/test/param"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existing := "existing-value"
			mock := &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &existing}}, nil
				},
				PutParamFunc: func(_ context.Context, _ *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
					return nil, errAccessDenied
				},
			}
			client := &Client{SSMClient: mock}

			err := client.ModifyParameter(context.Background(), tt.paramName, "new-value", "")
			if !errors.Is(err, ErrNoAccess) {
				t.Errorf("ModifyParameter() error = %v, want %v", err, ErrNoAccess)
			}
		})
	}
}

func TestDeleteParameterAccessDenied(t *testing.T) {
	tests := []struct {
		name      string
		paramName string
	}{
		{name: "access_denied", paramName: "/test/param"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &awstest.MockSSMClient{
				DeleteParamFunc: func(_ context.Context, _ *ssm.DeleteParameterInput, _ ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
					return nil, errAccessDenied
				},
			}
			client := &Client{SSMClient: mock}

			err := client.DeleteParameter(context.Background(), tt.paramName)
			if !errors.Is(err, ErrNoAccess) {
				t.Errorf("DeleteParameter() error = %v, want %v", err, ErrNoAccess)
			}
		})
	}
}
