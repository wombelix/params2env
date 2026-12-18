// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/aws/smithy-go"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/config"
	"github.com/wombelix/params2env/internal/validation"
	"golang.org/x/term"
)

var (
	createPath      string
	createValue     string
	createType      string
	createDesc      string
	createKMS       string
	createRegion    string
	createRole      string
	createReplica   string
	createOverwrite bool
)

var createCmd = &cobra.Command{
	Use:   "create",
	Args:  cobra.NoArgs,
	Short: "Create a new parameter in SSM Parameter Store",
	Long: `Create a new parameter in SSM Parameter Store.

The parameter will be created with the specified value and type.
Value can be provided via --value flag, piped stdin, or interactive prompt.
SecureString prompts use hidden input; String prompts are visible.

Examples:
  # Create a String parameter
  params2env create --path /myapp/config/url --value https://example.com

  # Create a SecureString parameter (prompts for value)
  params2env create --path /myapp/secrets/api-key --type SecureString --kms alias/mykey

  # Pipe value from another command
  echo "mysecret" | params2env create --path /myapp/secrets/token --type SecureString --kms alias/mykey

  # Create and replicate to another region
  params2env create --path /myapp/config/shared --value myvalue --replica us-west-2`,
	PreRunE: validateCreateFlags,
	RunE:    runCreate,
}

func validateCreateFlags(_ *cobra.Command, _ []string) error {
	if createPath == "" {
		return errors.New("required flag \"path\" not set")
	}
	err := validation.ValidateParameterPath(createPath)
	if err != nil {
		return err
	}

	return nil
}

// validateCreateValues checks the values from flags and config after the merge.
func validateCreateValues() error {
	err := validation.ValidateRegion(createRegion)
	if err != nil {
		return err
	}

	err = validation.ValidateRegion(createReplica)
	if err != nil {
		return fmt.Errorf("invalid replica region: %w", err)
	}

	err = validation.ValidateRoleARN(createRole)
	if err != nil {
		return err
	}

	err = validation.ValidateKMSKey(createKMS)
	if err != nil {
		return err
	}

	return nil
}

func runCreate(cmd *cobra.Command, _ []string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	mergeCreateConfig(cfg)

	err = validateCreateValues()
	if err != nil {
		return err
	}

	err = validateParameterType()
	if err != nil {
		return err
	}

	createRegion, err = resolveRegion(createRegion)
	if err != nil {
		return err
	}

	err = validation.ValidateRegions(createRegion, createReplica)
	if err != nil {
		return err
	}

	err = validation.ValidateSecureStringRequirements(createType, createKMS)
	if err != nil {
		return err
	}

	err = resolveCreateValue(cmd)
	if err != nil {
		return err
	}

	// Check the replica key before the first write.
	var replicaKMSKeyID *string
	if createReplica != "" && createKMS != "" {
		replicaKMSKeyID, err = getReplicaKMSKeyID(createKMS, createReplica)
		if err != nil {
			return fmt.Errorf("failed to process KMS key for replica region: %w", err)
		}
	}

	ctx := cmd.Context()
	err = createInPrimaryRegion(ctx)
	if err != nil {
		return err
	}

	if createReplica != "" {
		err = createInReplicaRegion(ctx, replicaKMSKeyID)
		if err != nil {
			return fmt.Errorf("parameter '%s' was created in region '%s' but not in replica region '%s': %w", createPath, createRegion, createReplica, err)
		}
	}

	return nil
}

// resolveCreateValue reads the value from stdin if the flag is not set.
func resolveCreateValue(cmd *cobra.Command) error {
	valueProvided := cmd.Flags().Changed("value")
	if valueProvided && createValue == "" {
		return errors.New("value cannot be empty")
	}

	if valueProvided {
		return nil
	}

	var err error
	createValue, err = readValueInteractive(createType)
	if err != nil {
		return fmt.Errorf("failed to read value: %w", err)
	}
	if createValue == "" {
		return errors.New("value cannot be empty")
	}

	return nil
}

func readValueInteractive(paramType string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return readAllFromStdin()
	}

	if paramType == aws.ParameterTypeSecureString {
		fmt.Fprint(os.Stderr, "Enter parameter value: ")
		value, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", fmt.Errorf("failed to read value: %w", err)
		}
		return string(value), nil
	}

	fmt.Fprint(os.Stderr, "Enter parameter value: ")
	return readLineFromStdin()
}

func mergeCreateConfig(cfg *config.Config) {
	if cfg == nil {
		return
	}
	if createRegion == "" {
		createRegion = cfg.Region
	}
	if createReplica == "" {
		createReplica = cfg.Replica
	}
	if createRole == "" {
		createRole = cfg.Role
	}
	if createKMS == "" && cfg.KMS != "" {
		createKMS = cfg.KMS
	}
}

func validateParameterType() error {
	paramTypeStr := strings.TrimSpace(createType)
	if paramTypeStr != aws.ParameterTypeString && paramTypeStr != aws.ParameterTypeSecureString {
		return fmt.Errorf("invalid parameter type: %s (must be '%s' or '%s')",
			paramTypeStr, aws.ParameterTypeString, aws.ParameterTypeSecureString)
	}
	createType = paramTypeStr
	return nil
}

func createInPrimaryRegion(ctx context.Context) error {
	client, err := aws.NewClient(ctx, createRegion, createRole)
	if err != nil {
		return fmt.Errorf("failed to create AWS client: %w", err)
	}

	var kmsKeyID *string
	if createKMS != "" {
		kmsKeyID = &createKMS
	}

	err = client.CreateParameter(ctx, createPath, createValue, createDesc, createType, kmsKeyID, createOverwrite)
	if err != nil {
		return fmt.Errorf("failed to create parameter: %w", err)
	}

	fmt.Printf("Successfully created parameter '%s' in region '%s'\n", createPath, createRegion)
	return nil
}

// replicaKMSKeyID is nil when no KMS key is set.
func createInReplicaRegion(ctx context.Context, replicaKMSKeyID *string) error {
	replicaClient, err := aws.NewClient(ctx, createReplica, createRole)
	if err != nil {
		return fmt.Errorf("failed to create AWS client for replica region: %w", err)
	}

	err = replicaClient.CreateParameter(ctx, createPath, createValue, createDesc, createType, replicaKMSKeyID, createOverwrite)
	if err != nil {
		var apiErr smithy.APIError
		isAPIError := errors.As(err, &apiErr)
		if replicaKMSKeyID != nil && isAPIError && apiErr.ErrorCode() == "InvalidKeyId" {
			return fmt.Errorf("failed to create parameter in replica region: %w\nHint: if using a single-region KMS key, create a key in the replica region and run separate create commands for each region", err)
		}
		return fmt.Errorf("failed to create parameter in replica region: %w", err)
	}

	fmt.Printf("Successfully created parameter '%s' in replica region '%s'\n", createPath, createReplica)
	return nil
}

// getReplicaKMSKeyID returns the KMS key to use in the replica Region.
// Aliases and multi-Region key IDs are returned unchanged.
// An alias ARN or a multi-Region key ARN gets the replica Region.
// Single-Region keys exist in one Region only, so they return an error.
// The key format was already checked by validation.ValidateKMSKey.
func getReplicaKMSKeyID(kmsKeyID, replicaRegion string) (*string, error) {
	singleRegionErr := fmt.Errorf("KMS key %s is a single-Region key and does not exist in region %s: use an alias or a multi-Region key (mrk-)", kmsKeyID, replicaRegion)

	if !strings.HasPrefix(kmsKeyID, "arn:") {
		if strings.HasPrefix(kmsKeyID, "alias/") || strings.HasPrefix(kmsKeyID, "mrk-") {
			return &kmsKeyID, nil
		}
		return nil, singleRegionErr
	}

	// Format: arn:partition:kms:region:account:resource
	arnParts := strings.Split(kmsKeyID, ":")
	if len(arnParts) != 6 {
		return nil, fmt.Errorf("invalid KMS ARN format: %s", kmsKeyID)
	}

	// An alias exists per Region, so the replica Region needs its own alias ARN.
	resource := arnParts[5]
	isAlias := strings.HasPrefix(resource, "alias/")
	isMultiRegionKey := strings.HasPrefix(resource, "key/mrk-")
	if !isAlias && !isMultiRegionKey {
		return nil, singleRegionErr
	}

	arnParts[3] = replicaRegion
	replicaARN := strings.Join(arnParts, ":")
	return &replicaARN, nil
}

func init() {
	registerCreateFlags()
}

// registerCreateFlags registers the flags of the create command.
func registerCreateFlags() {
	createCmd.Flags().StringVar(&createPath, "path", "", "Parameter path (required)")
	createCmd.Flags().StringVar(&createValue, "value", "", "Parameter value (optional, can be provided via stdin or interactive prompt)")
	createCmd.Flags().StringVar(&createType, "type", aws.ParameterTypeString, "Parameter type (String or SecureString)")
	createCmd.Flags().StringVar(&createDesc, "description", "", "Parameter description")
	createCmd.Flags().StringVar(&createKMS, "kms", "", "KMS key ID for SecureString parameters")
	createCmd.Flags().StringVar(&createRegion, "region", "", "AWS region (default: region from config file, then AWS_REGION)")
	createCmd.Flags().StringVar(&createRole, "role", "", "AWS role ARN to assume (optional)")
	createCmd.Flags().StringVar(&createReplica, "replica", "", "Region to replicate the parameter to")
	createCmd.Flags().BoolVar(&createOverwrite, "overwrite", false, "Overwrite existing parameter")
}
