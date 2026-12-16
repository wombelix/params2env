// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

type readTestSetup struct {
	tmpDir        string
	origNewClient aws.NewClientFunc
}

func setupReadTest(t *testing.T) *readTestSetup {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("AWS_REGION", "eu-central-1")

	origNewClient := aws.NewClient
	mockClient := &awstest.MockSSMClient{
		GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			value := "test-value"
			return &ssm.GetParameterOutput{
				Parameter: &types.Parameter{
					Value: &value,
				},
			}, nil
		},
	}
	aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
		return &aws.Client{SSMClient: mockClient}, nil
	}

	return &readTestSetup{
		tmpDir:        tmpDir,
		origNewClient: origNewClient,
	}
}

func (rts *readTestSetup) cleanup() {
	aws.NewClient = rts.origNewClient
}

func setupReadFlags(t *testing.T, testRoot *cobra.Command) {
	readCmd.ResetFlags()
	registerReadFlags()
	testRoot.AddCommand(readCmd)
}

// assertFileContent fails the test if the file at path does not hold want.
func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path) //nolint:gosec // G304: path is in the test's temp dir
	if err != nil {
		t.Fatalf("Failed to read output file: %v", err)
	}
	if string(content) != want {
		t.Errorf("file content = %q, want %q", string(content), want)
	}
}

// writeHomeConfig writes content as the global config in home.
func writeHomeConfig(t *testing.T, home, content string) {
	t.Helper()
	err := os.WriteFile(filepath.Join(home, ".params2env.yaml"), []byte(content), 0600)
	if err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}
}
