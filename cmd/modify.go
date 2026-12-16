// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/config"
	"github.com/wombelix/params2env/internal/validation"
	"golang.org/x/term"
)

var (
	modifyPath    string
	modifyValue   string
	modifyDesc    string
	modifyRegion  string
	modifyRole    string
	modifyReplica string
)

var modifyCmd = &cobra.Command{
	Use:   "modify",
	Args:  cobra.NoArgs,
	Short: "Modify an existing parameter in SSM Parameter Store",
	Long: `Modify an existing parameter in SSM Parameter Store.

The parameter will be updated with the specified value.
Value can be provided via --value flag, piped stdin, or interactive prompt.

Examples:
  # Modify a parameter's value
  params2env modify --path /myapp/config/url --value https://newexample.com

  # Modify with interactive prompt
  params2env modify --path /myapp/config/url

  # Pipe new value
  echo "newvalue" | params2env modify --path /myapp/config/url

  # Modify a parameter and its replica
  params2env modify --path /myapp/config/url --value https://newexample.com --replica us-west-2`,
	PreRunE: validateModifyFlags,
	RunE:    runModify,
}

func validateModifyFlags(cmd *cobra.Command, args []string) error {
	if modifyPath == "" {
		return fmt.Errorf("required flag \"path\" not set")
	}
	if err := validation.ValidateParameterPath(modifyPath); err != nil {
		return err
	}

	return nil
}

// validateModifyValues checks the values from flags and config after the merge.
func validateModifyValues() error {
	err := validation.ValidateRegion(modifyRegion)
	if err != nil {
		return err
	}

	err = validation.ValidateRegion(modifyReplica)
	if err != nil {
		return fmt.Errorf("invalid replica region: %w", err)
	}

	err = validation.ValidateRoleARN(modifyRole)
	if err != nil {
		return err
	}

	return nil
}

func runModify(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	mergeModifyConfig(cfg)

	err = validateModifyValues()
	if err != nil {
		return err
	}

	modifyRegion, err = resolveRegion(modifyRegion)
	if err != nil {
		return err
	}

	if err := validation.ValidateRegions(modifyRegion, modifyReplica); err != nil {
		return err
	}

	valueProvided := cmd.Flags().Changed("value")
	if valueProvided && modifyValue == "" {
		return fmt.Errorf("value cannot be empty")
	}

	if !valueProvided {
		value, err := readModifyValueInteractive()
		if err != nil {
			return fmt.Errorf("failed to read value: %w", err)
		}
		modifyValue = value
		if modifyValue == "" {
			return fmt.Errorf("value cannot be empty")
		}
	}

	ctx := cmd.Context()
	err = modifyInPrimaryRegion(ctx)
	if err != nil {
		return err
	}

	if modifyReplica != "" {
		err := modifyInReplicaRegion(ctx)
		if err != nil {
			return fmt.Errorf("parameter '%s' was modified in region '%s' but not in replica region '%s': %w", modifyPath, modifyRegion, modifyReplica, err)
		}
	}

	return nil
}

func readModifyValueInteractive() (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return readAllFromStdin()
	}

	fmt.Fprint(os.Stderr, "Enter parameter value: ")
	value, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("failed to read value: %w", err)
	}
	return string(value), nil
}

func mergeModifyConfig(cfg *config.Config) {
	if cfg == nil {
		return
	}
	if modifyRegion == "" {
		modifyRegion = cfg.Region
	}
	if modifyReplica == "" {
		modifyReplica = cfg.Replica
	}
	if modifyRole == "" {
		modifyRole = cfg.Role
	}
}

func modifyInPrimaryRegion(ctx context.Context) error {
	client, err := aws.NewClient(ctx, modifyRegion, modifyRole)
	if err != nil {
		return fmt.Errorf("failed to create AWS client: %w", err)
	}

	if err := client.ModifyParameter(ctx, modifyPath, modifyValue, modifyDesc); err != nil {
		if errors.Is(err, aws.ErrNotFound) {
			return fmt.Errorf("parameter '%s' not found in region '%s'", modifyPath, modifyRegion)
		}
		return fmt.Errorf("failed to modify parameter: %w", err)
	}

	fmt.Printf("Successfully modified parameter '%s' in region '%s'\n", modifyPath, modifyRegion)
	return nil
}

func modifyInReplicaRegion(ctx context.Context) error {
	replicaClient, err := aws.NewClient(ctx, modifyReplica, modifyRole)
	if err != nil {
		return fmt.Errorf("failed to create AWS client for replica region: %w", err)
	}

	if err := replicaClient.ModifyParameter(ctx, modifyPath, modifyValue, modifyDesc); err != nil {
		if errors.Is(err, aws.ErrNotFound) {
			return fmt.Errorf("parameter '%s' not found in replica region '%s'", modifyPath, modifyReplica)
		}
		return fmt.Errorf("failed to modify parameter in replica region: %w", err)
	}

	fmt.Printf("Successfully modified parameter '%s' in replica region '%s'\n", modifyPath, modifyReplica)
	return nil
}

func init() {
	registerModifyFlags()
}

// registerModifyFlags registers the flags of the modify command.
func registerModifyFlags() {
	modifyCmd.Flags().StringVar(&modifyPath, "path", "", "Parameter path (required)")
	modifyCmd.Flags().StringVar(&modifyValue, "value", "", "Parameter value (optional, can be provided via stdin or interactive prompt)")
	modifyCmd.Flags().StringVar(&modifyDesc, "description", "", "Parameter description")
	modifyCmd.Flags().StringVar(&modifyRegion, "region", "", "AWS region (default: region from config file, then AWS_REGION)")
	modifyCmd.Flags().StringVar(&modifyRole, "role", "", "AWS role ARN to assume (optional)")
	modifyCmd.Flags().StringVar(&modifyReplica, "replica", "", "Region to replicate the parameter to")
	if err := modifyCmd.MarkFlagRequired("path"); err != nil {
		panic(err)
	}
}
