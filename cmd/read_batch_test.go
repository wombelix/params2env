// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

func TestReadBatchUsesMergedConfig(t *testing.T) {
	cfgRole := "arn:aws:iam::123456789012:role/cfg"
	flagRole := "arn:aws:iam::123456789012:role/flag"
	baseConfig := "region: eu-central-1\nrole: " + cfgRole + "\nparams:\n  - name: /app/a\n"
	paramRegionConfig := "region: eu-central-1\nrole: " + cfgRole + "\nparams:\n  - name: /app/a\n    region: eu-west-1\n"

	tests := []struct {
		name       string
		config     string
		addFile    bool
		envRegion  string
		args       []string
		wantRegion string
		wantRole   string
		wantFile   string
		wantStderr string
	}{
		{
			name:       "config role is used",
			config:     baseConfig,
			wantRegion: "eu-central-1",
			wantRole:   cfgRole,
		},
		{
			name:       "role flag wins over config",
			config:     baseConfig,
			args:       []string{"--role", flagRole},
			wantRegion: "eu-central-1",
			wantRole:   flagRole,
		},
		{
			name:       "region flag wins over config",
			config:     baseConfig,
			args:       []string{"--region", "us-east-1"},
			wantRegion: "us-east-1",
			wantRole:   cfgRole,
		},
		{
			name:       "param region wins over region flag",
			config:     paramRegionConfig,
			args:       []string{"--region", "us-east-1"},
			wantRegion: "eu-west-1",
			wantRole:   cfgRole,
		},
		{
			name:       "config file is used for github-env",
			config:     baseConfig + "format: github-env\n",
			addFile:    true,
			wantRegion: "eu-central-1",
			wantRole:   cfgRole,
			wantFile:   "A=v-/app/a\n",
		},
		{
			name:       "status line shows config region",
			config:     baseConfig,
			addFile:    true,
			wantRegion: "eu-central-1",
			wantRole:   cfgRole,
			wantFile:   "export A='v-/app/a'\n",
			wantStderr: "Reading parameter '/app/a' from region 'eu-central-1'",
		},
		{
			name:       "status line shows param region",
			config:     paramRegionConfig,
			addFile:    true,
			wantRegion: "eu-west-1",
			wantRole:   cfgRole,
			wantFile:   "export A='v-/app/a'\n",
			wantStderr: "Reading parameter '/app/a' from region 'eu-west-1'",
		},
		{
			name:       "status line shows AWS_REGION",
			config:     "role: " + cfgRole + "\nparams:\n  - name: /app/a\n",
			addFile:    true,
			envRegion:  "eu-west-1",
			wantRegion: "eu-west-1",
			wantRole:   cfgRole,
			wantFile:   "export A='v-/app/a'\n",
			wantStderr: "Reading parameter '/app/a' from region 'eu-west-1'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AWS_REGION", tt.envRegion)
			t.Setenv("GITHUB_ENV", "")
			t.Setenv("GITHUB_ACTIONS", "")

			outFile := filepath.Join(home, "out.env")
			config := tt.config
			if tt.addFile {
				config += "file: " + outFile + "\n"
			}
			writeHomeConfig(t, home, config)

			var gotRegion string
			var gotRole string
			mockClient := &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, input *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					value := "v-" + *input.Name
					return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value}}, nil
				},
			}
			origNewClient := aws.NewClient
			defer func() { aws.NewClient = origNewClient }()
			aws.NewClient = func(_ context.Context, region, role string) (*aws.Client, error) {
				gotRegion = region
				gotRole = role
				return &aws.Client{SSMClient: mockClient}, nil
			}

			testRoot := &cobra.Command{Use: "params2env"}
			setupReadFlags(t, testRoot)
			testRoot.SetArgs(append([]string{"read"}, tt.args...))

			var execErr error
			stderr := captureStderr(func() {
				_ = captureOutput(func() {
					execErr = testRoot.Execute()
				})
			})
			if execErr != nil {
				t.Fatalf("Execute() failed: %v", execErr)
			}

			if gotRegion != tt.wantRegion {
				t.Errorf("region = %q, want %q", gotRegion, tt.wantRegion)
			}
			if gotRole != tt.wantRole {
				t.Errorf("role = %q, want %q", gotRole, tt.wantRole)
			}
			if tt.wantFile != "" {
				assertFileContent(t, outFile, tt.wantFile)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestBatchReadReusesClientPerRegion(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   map[string]int
	}{
		{
			name:   "three parameters in two regions",
			config: "region: eu-central-1\nparams:\n  - name: /app/a\n  - name: /app/b\n    region: us-east-1\n  - name: /app/c\n",
			want:   map[string]int{"eu-central-1": 1, "us-east-1": 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AWS_REGION", "")
			writeHomeConfig(t, home, tt.config)

			value := "v"
			mockClient := &awstest.MockSSMClient{
				GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
					return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value}}, nil
				},
			}
			clientsPerRegion := map[string]int{}
			origNewClient := aws.NewClient
			defer func() { aws.NewClient = origNewClient }()
			aws.NewClient = func(_ context.Context, region, _ string) (*aws.Client, error) {
				clientsPerRegion[region]++
				return &aws.Client{SSMClient: mockClient}, nil
			}

			root := &cobra.Command{Use: "params2env", SilenceUsage: true, SilenceErrors: true}
			root.AddCommand(resetAndRegisterFlags("read"))
			root.SetArgs([]string{"read"})

			var execErr error
			_ = captureOutput(func() {
				execErr = root.Execute()
			})

			if execErr != nil {
				t.Fatalf("Execute() error = %v", execErr)
			}
			if !maps.Equal(clientsPerRegion, tt.want) {
				t.Errorf("clients per region = %v, want %v", clientsPerRegion, tt.want)
			}
		})
	}
}
