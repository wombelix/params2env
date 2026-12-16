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
)

var (
	deletePath    string
	deleteRegion  string
	deleteRole    string
	deleteReplica string
)

var deleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete a parameter from SSM Parameter Store",
	Long: `Delete a parameter from SSM Parameter Store.

The parameter will be deleted from the specified region and optionally from a replica region.
If the parameter doesn't exist, the command will fail with an appropriate error message.

Examples:
  # Delete a parameter from the default region
  params2env delete --path /myapp/config/url

  # Delete a parameter from a specific region
  params2env delete --path /myapp/config/url --region us-west-2

  # Delete a parameter and its replica
  params2env delete --path /myapp/config/url --replica us-west-2`,
	PreRunE: validateDeleteFlags,
	RunE:    runDelete,
}

func validateDeleteFlags(cmd *cobra.Command, args []string) error {
	if deletePath == "" {
		return fmt.Errorf("required flag \"path\" not set")
	}
	if err := validation.ValidateParameterPath(deletePath); err != nil {
		return err
	}

	return nil
}

// validateDeleteValues checks the values from flags and config after the merge.
func validateDeleteValues() error {
	err := validation.ValidateRegion(deleteRegion)
	if err != nil {
		return err
	}

	err = validation.ValidateRegion(deleteReplica)
	if err != nil {
		return fmt.Errorf("invalid replica region: %w", err)
	}

	err = validation.ValidateRoleARN(deleteRole)
	if err != nil {
		return err
	}

	return nil
}

func runDelete(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	mergeDeleteConfig(cfg)

	err = validateDeleteValues()
	if err != nil {
		return err
	}

	if err := ensureDeleteRegionIsSet(); err != nil {
		return err
	}

	if err := validation.ValidateRegions(deleteRegion, deleteReplica); err != nil {
		return err
	}

	if err := deleteInPrimaryRegion(); err != nil {
		return err
	}

	if deleteReplica != "" {
		if err := deleteInReplicaRegion(); err != nil {
			return err
		}
	}

	return nil
}

func mergeDeleteConfig(cfg *config.Config) {
	if cfg == nil {
		return
	}
	if deleteRegion == "" {
		deleteRegion = cfg.Region
	}
	if deleteReplica == "" {
		deleteReplica = cfg.Replica
	}
	if deleteRole == "" {
		deleteRole = cfg.Role
	}
}

func ensureDeleteRegionIsSet() error {
	if deleteRegion == "" {
		if deleteRegion = os.Getenv("AWS_REGION"); deleteRegion == "" {
			return fmt.Errorf("AWS region must be specified via --region, config file, or AWS_REGION environment variable")
		}
		if err := validation.ValidateRegion(deleteRegion); err != nil {
			return fmt.Errorf("invalid AWS_REGION environment variable: %w", err)
		}
	}
	return nil
}

func deleteInPrimaryRegion() error {
	ctx := context.Background()
	client, err := aws.NewClient(ctx, deleteRegion, deleteRole)
	if err != nil {
		return fmt.Errorf("failed to create AWS client: %w", err)
	}

	fmt.Printf("Deleting parameter '%s' in region '%s'...\n", deletePath, deleteRegion)
	if err := client.DeleteParameter(ctx, deletePath); err != nil {
		if errors.Is(err, aws.ErrNotFound) {
			return fmt.Errorf("parameter '%s' not found in region '%s'", deletePath, deleteRegion)
		}
		return fmt.Errorf("failed to delete parameter in region '%s': %w", deleteRegion, err)
	}

	fmt.Printf("Successfully deleted parameter '%s' in region '%s'\n", deletePath, deleteRegion)
	return nil
}

func deleteInReplicaRegion() error {
	ctx := context.Background()
	replicaClient, err := aws.NewClient(ctx, deleteReplica, deleteRole)
	if err != nil {
		return fmt.Errorf("failed to create AWS client for replica region: %w", err)
	}

	fmt.Printf("Deleting parameter '%s' in replica region '%s'...\n", deletePath, deleteReplica)
	if err := replicaClient.DeleteParameter(ctx, deletePath); err != nil {
		if errors.Is(err, aws.ErrNotFound) {
			return fmt.Errorf("parameter '%s' not found in replica region '%s'", deletePath, deleteReplica)
		}
		return fmt.Errorf("failed to delete parameter in replica region '%s': %w", deleteReplica, err)
	}

	fmt.Printf("Successfully deleted parameter '%s' in replica region '%s'\n", deletePath, deleteReplica)
	return nil
}

func init() {
	registerDeleteFlags()
}

// registerDeleteFlags registers the flags of the delete command.
func registerDeleteFlags() {
	deleteCmd.Flags().StringVar(&deletePath, "path", "", "Parameter path (required)")
	deleteCmd.Flags().StringVar(&deleteRegion, "region", "", "AWS region (optional, default: from AWS config or environment)")
	deleteCmd.Flags().StringVar(&deleteRole, "role", "", "AWS role ARN to assume (optional)")
	deleteCmd.Flags().StringVar(&deleteReplica, "replica", "", "Region to delete the replica from")
	if err := deleteCmd.MarkFlagRequired("path"); err != nil {
		panic(err)
	}
}
