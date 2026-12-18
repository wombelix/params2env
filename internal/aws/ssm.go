// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// Package aws wraps AWS SSM Parameter Store operations.
package aws

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

// Errors returned by the client methods.
var (
	ErrEmptyRegion     = errors.New("region is required")
	ErrEmptyName       = errors.New("parameter name is required")
	ErrEmptyValue      = errors.New("parameter value is required")
	ErrInvalidType     = errors.New("invalid parameter type")
	ErrParameterExists = errors.New("parameter already exists")
	ErrNoAccess        = errors.New("insufficient permissions")
	ErrNotFound        = errors.New("parameter not found")
)

// SSM parameter types supported by this tool.
const (
	ParameterTypeString       = "String"
	ParameterTypeSecureString = "SecureString"
)

// SSMAPI is the subset of the SSM client used here. Tests replace it with a mock.
type SSMAPI interface {
	GetParameter(ctx context.Context, params *ssm.GetParameterInput, optFns ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	PutParameter(ctx context.Context, params *ssm.PutParameterInput, optFns ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
	DeleteParameter(ctx context.Context, params *ssm.DeleteParameterInput, optFns ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error)
}

// Client runs SSM parameter operations in one Region.
type Client struct {
	SSMClient SSMAPI
}

// NewClientFunc creates a Client for a Region and an optional role ARN.
type NewClientFunc func(context.Context, string, string) (*Client, error)

// DefaultNewClient creates an SSM client. If role is provided, it assumes it via STS first.
var DefaultNewClient NewClientFunc = func(ctx context.Context, region, role string) (*Client, error) {
	if region == "" {
		return nil, ErrEmptyRegion
	}

	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	if role != "" {
		stsClient := sts.NewFromConfig(cfg)
		provider := stscreds.NewAssumeRoleProvider(stsClient, role)
		cfg.Credentials = aws.NewCredentialsCache(provider)
	}

	return &Client{
		SSMClient: ssm.NewFromConfig(cfg),
	}, nil
}

// NewClient creates the Client used by the commands. Tests override it.
var NewClient = DefaultNewClient

// GetParameter returns the decrypted value of a parameter.
func (c *Client) GetParameter(ctx context.Context, name string) (string, error) {
	return c.getParameter(ctx, name, true)
}

// Without decryption, a SecureString value stays encrypted and needs no kms:Decrypt.
func (c *Client) getParameter(ctx context.Context, name string, withDecryption bool) (string, error) {
	if name == "" {
		return "", ErrEmptyName
	}

	input := &ssm.GetParameterInput{
		Name:           &name,
		WithDecryption: &withDecryption,
	}

	output, err := c.SSMClient.GetParameter(ctx, input)
	if err != nil {
		_, isNotFound := errors.AsType[*ssmtypes.ParameterNotFound](err)
		if isNotFound {
			return "", fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		ae, isAPIError := errors.AsType[smithy.APIError](err)
		if isAPIError {
			if ae.ErrorCode() == "AccessDeniedException" {
				return "", fmt.Errorf("%w to get parameter %s", ErrNoAccess, name)
			}
		}
		return "", fmt.Errorf("failed to get parameter %s: %w", name, err)
	}

	if output.Parameter == nil || output.Parameter.Value == nil {
		return "", fmt.Errorf("parameter %s has no value", name)
	}

	return *output.Parameter.Value, nil
}

// CreateParameter writes a new parameter, or replaces an existing one if overwrite is true.
func (c *Client) CreateParameter(ctx context.Context, name, value, description string, paramType string, kmsKeyID *string, overwrite bool) error {
	if name == "" {
		return ErrEmptyName
	}
	if value == "" {
		return ErrEmptyValue
	}
	if paramType != ParameterTypeString && paramType != ParameterTypeSecureString {
		return fmt.Errorf("%w: %s (must be %s or %s)", ErrInvalidType, paramType, ParameterTypeString, ParameterTypeSecureString)
	}

	input := &ssm.PutParameterInput{
		Name:      &name,
		Value:     &value,
		Type:      ssmtypes.ParameterType(paramType),
		Overwrite: &overwrite,
	}

	// An empty description is not sent, so an overwrite does not clear the stored one
	if description != "" {
		input.Description = &description
	}

	if kmsKeyID != nil && paramType == ParameterTypeSecureString {
		input.KeyId = kmsKeyID
	}

	output, err := c.SSMClient.PutParameter(ctx, input)
	if err != nil {
		_, isExists := errors.AsType[*ssmtypes.ParameterAlreadyExists](err)
		if isExists {
			return fmt.Errorf("%w: %s", ErrParameterExists, name)
		}
		ae, isAPIError := errors.AsType[smithy.APIError](err)
		if isAPIError {
			if ae.ErrorCode() == "AccessDeniedException" {
				return fmt.Errorf("%w to create parameter %s", ErrNoAccess, name)
			}
		}
		return fmt.Errorf("failed to create parameter %s: %w", name, err)
	}
	if output == nil {
		return fmt.Errorf("received nil output when creating parameter %s", name)
	}

	return nil
}

// ModifyParameter changes the value of a parameter. It checks that the parameter exists first, to avoid accidental creation.
func (c *Client) ModifyParameter(ctx context.Context, name, value, description string) error {
	if name == "" {
		return ErrEmptyName
	}
	if value == "" {
		return ErrEmptyValue
	}

	_, err := c.getParameter(ctx, name, false)
	if err != nil {
		return err
	}

	allowOverwrite := true
	input := &ssm.PutParameterInput{
		Name:      &name,
		Value:     &value,
		Overwrite: &allowOverwrite,
	}

	if description != "" {
		input.Description = &description
	}

	output, err := c.SSMClient.PutParameter(ctx, input)
	if err != nil {
		ae, isAPIError := errors.AsType[smithy.APIError](err)
		if isAPIError {
			if ae.ErrorCode() == "AccessDeniedException" {
				return fmt.Errorf("%w to modify parameter %s", ErrNoAccess, name)
			}
		}
		return fmt.Errorf("failed to modify parameter %s: %w", name, err)
	}
	if output == nil {
		return fmt.Errorf("received nil output when modifying parameter %s", name)
	}

	return nil
}

// DeleteParameter deletes a parameter.
func (c *Client) DeleteParameter(ctx context.Context, name string) error {
	if name == "" {
		return ErrEmptyName
	}

	input := &ssm.DeleteParameterInput{
		Name: &name,
	}

	_, err := c.SSMClient.DeleteParameter(ctx, input)
	if err != nil {
		_, isNotFound := errors.AsType[*ssmtypes.ParameterNotFound](err)
		if isNotFound {
			return fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		ae, isAPIError := errors.AsType[smithy.APIError](err)
		if isAPIError {
			if ae.ErrorCode() == "AccessDeniedException" {
				return fmt.Errorf("%w to delete parameter %s", ErrNoAccess, name)
			}
		}
		return fmt.Errorf("failed to delete parameter %s: %w", name, err)
	}

	return nil
}
