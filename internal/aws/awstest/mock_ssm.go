// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// Package awstest provides a mock SSM client for tests.
package awstest

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// MockSSMClient implements aws.SSMAPI. Each method calls its func field if set.
type MockSSMClient struct {
	GetParamFunc    func(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	PutParamFunc    func(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
	DeleteParamFunc func(context.Context, *ssm.DeleteParameterInput, ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error)
}

// GetParameter calls GetParamFunc or returns an error if it is nil.
func (m *MockSSMClient) GetParameter(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	if m.GetParamFunc != nil {
		return m.GetParamFunc(ctx, input, opts...)
	}
	return nil, errors.New("GetParameter not implemented")
}

// PutParameter calls PutParamFunc or returns an error if it is nil.
func (m *MockSSMClient) PutParameter(ctx context.Context, input *ssm.PutParameterInput, opts ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
	if m.PutParamFunc != nil {
		return m.PutParamFunc(ctx, input, opts...)
	}
	return nil, errors.New("PutParameter not implemented")
}

// DeleteParameter calls DeleteParamFunc or returns an error if it is nil.
func (m *MockSSMClient) DeleteParameter(ctx context.Context, input *ssm.DeleteParameterInput, opts ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
	if m.DeleteParamFunc != nil {
		return m.DeleteParamFunc(ctx, input, opts...)
	}
	return nil, errors.New("DeleteParameter not implemented")
}
