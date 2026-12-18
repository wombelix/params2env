// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// Package validation checks AWS resource names and inputs.
package validation

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Parts of the patterns below. Partitions aws-cn and aws-us-gov are left out on purpose.
const (
	partitionPattern = `aws(-eusc)?`
	regionPattern    = `[a-z]{2,4}(-[a-z]+)+-\d`
	keyIDPattern     = `([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|mrk-[0-9a-f]{32})`
	aliasPattern     = `alias/[a-zA-Z0-9/_-]+`
)

var (
	parameterPathRegex = regexp.MustCompile(`^/[a-zA-Z0-9_.-]+(/[a-zA-Z0-9_.-]+)*$`)
	flatNameRegex      = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
	regionRegex        = regexp.MustCompile(`^` + regionPattern + `$`)
	kmsKeyIDRegex      = regexp.MustCompile(`^` + keyIDPattern + `$`)
	kmsAliasRegex      = regexp.MustCompile(`^` + aliasPattern + `$`)
	kmsArnRegex        = regexp.MustCompile(`^arn:` + partitionPattern + `:kms:` + regionPattern + `:\d{12}:(key/` + keyIDPattern + `|` + aliasPattern + `)$`)
	roleArnRegex       = regexp.MustCompile(`^arn:` + partitionPattern + `:iam::\d{12}:role/[a-zA-Z0-9+=,.@_-]+(/[a-zA-Z0-9+=,.@_-]+)*$`)
)

// ValidateParameterPath checks an SSM parameter name, flat or in a hierarchy.
func ValidateParameterPath(path string) error {
	if path == "" {
		return errors.New("parameter path cannot be empty")
	}
	// SSM needs a leading '/' only for names in a hierarchy.
	if !strings.Contains(path, "/") {
		if !flatNameRegex.MatchString(path) {
			return fmt.Errorf("invalid parameter path format: %s", path)
		}
		return nil
	}
	if !strings.HasPrefix(path, "/") {
		return errors.New("parameter path with '/' must start with '/'")
	}
	if strings.HasSuffix(path, "/") {
		return errors.New("parameter path must not end with '/'")
	}
	if strings.Contains(path, "//") {
		return errors.New("parameter path must not contain consecutive '/'")
	}
	if !parameterPathRegex.MatchString(path) {
		return fmt.Errorf("invalid parameter path format: %s", path)
	}
	return nil
}

// ValidateRegion checks the format of a Region name. Empty is ok (optional fields).
func ValidateRegion(region string) error {
	if region == "" {
		return nil
	}
	if !regionRegex.MatchString(region) {
		return fmt.Errorf("invalid region format: %s", region)
	}
	return nil
}

// ValidateKMSKey accepts a key ID, multi-Region key ID, alias, key ARN or alias ARN. Empty is ok.
func ValidateKMSKey(key string) error {
	if key == "" {
		return nil
	}

	if kmsKeyIDRegex.MatchString(key) || kmsAliasRegex.MatchString(key) || kmsArnRegex.MatchString(key) {
		return nil
	}

	return fmt.Errorf("invalid KMS key format: %s", key)
}

// ValidateRoleARN checks the format of an IAM role ARN. Empty is ok.
func ValidateRoleARN(arn string) error {
	if arn == "" {
		return nil
	}
	if !roleArnRegex.MatchString(arn) {
		return fmt.Errorf("invalid role ARN format: %s", arn)
	}
	return nil
}

// ValidateRegions fails if replica is set and equals primary.
func ValidateRegions(primary, replica string) error {
	if replica != "" && primary == replica {
		return fmt.Errorf("replica region '%s' cannot be the same as primary region '%s'", replica, primary)
	}
	return nil
}

// ValidateSecureStringRequirements fails if a SecureString parameter has no KMS key.
func ValidateSecureStringRequirements(paramType, kmsKey string) error {
	if paramType == "SecureString" && kmsKey == "" {
		return errors.New("KMS key is required for SecureString parameters")
	}
	return nil
}
