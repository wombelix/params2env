// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/aws/awstest"
)

func TestSecureFilePermissions(t *testing.T) {
	tmpDir := t.TempDir() // Automatically cleaned up

	tests := []struct {
		name     string
		filePath string
	}{
		{
			name:     "file_in_existing_dir",
			filePath: filepath.Join(tmpDir, "test.env"),
		},
		{
			name:     "file_in_nested_dir",
			filePath: filepath.Join(tmpDir, "nested", "dir", "test.env"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outputs := []paramOutput{{name: "TEST_PARAM", value: "secret-value"}}
			origReadFile := readFile
			readFile = tt.filePath
			defer func() { readFile = origReadFile }()

			err := writeOutput(outputs, nil)
			if err != nil {
				t.Fatalf("writeOutput failed: %v", err)
			}

			content, err := os.ReadFile(tt.filePath)
			if err != nil {
				t.Fatalf("Failed to read created file: %v", err)
			}
			expectedOutput := "export TEST_PARAM='secret-value'\n"
			if string(content) != expectedOutput {
				t.Errorf("File content = %q, want %q", string(content), expectedOutput)
			}

			fileInfo, err := os.Stat(tt.filePath)
			if err != nil {
				t.Fatalf("Failed to stat file: %v", err)
			}
			fileMode := fileInfo.Mode().Perm()
			expectedFileMode := os.FileMode(0600)
			if fileMode != expectedFileMode {
				t.Errorf("File permissions = %o, want %o (owner read/write only)", fileMode, expectedFileMode)
			}

			dir := filepath.Dir(tt.filePath)
			if dir != tmpDir {
				dirInfo, err := os.Stat(dir)
				if err != nil {
					t.Fatalf("Failed to stat directory: %v", err)
				}
				dirMode := dirInfo.Mode().Perm()
				expectedDirMode := os.FileMode(0700)
				if dirMode != expectedDirMode {
					t.Errorf("Directory permissions = %o, want %o (owner access only)", dirMode, expectedDirMode)
				}
			}
		})
	}
}

// Format validation tests
func TestReadFormatValidation(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()

	testRoot := &cobra.Command{Use: "params2env"}
	setupReadFlags(t, testRoot)

	args := []string{"read", "--path", "/test/param", "--format", "invalid"}
	testRoot.SetArgs(args)
	err := testRoot.Execute()

	if err == nil {
		t.Error("Expected error for invalid format, got none")
	}
	if !containsString(err.Error(), "invalid format") {
		t.Errorf("Error should contain 'invalid format', got: %v", err)
	}
}

func TestReadFormatGithubEnv(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()
	t.Setenv("GITHUB_ACTIONS", "true")

	testFile := filepath.Join(rts.tmpDir, "test.env")

	testRoot := &cobra.Command{Use: "params2env"}
	setupReadFlags(t, testRoot)

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	args := []string{"read", "--path", "/test/param", "--region", "us-west-2", "--format", "github-env", "--file", testFile}
	testRoot.SetArgs(args)
	err := testRoot.Execute()

	_ = w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Errorf("GitHub env format test failed: %v", err)
	}

	if !containsString(buf.String(), "::add-mask::test-value") {
		t.Errorf("Expected masking command in stdout, got: %q", buf.String())
	}

	// Should write KEY=value to file
	content, _ := os.ReadFile(testFile) //nolint:gosec // G304: path is a test temp file
	if string(content) != "PARAM=test-value\n" {
		t.Errorf("Expected 'PARAM=test-value\n' in file, got: %q", string(content))
	}
}

func TestReadFileWriteMode(t *testing.T) {
	tests := []struct {
		name   string
		format string
		want   string
	}{
		{
			name:   "env_overwrites",
			format: "env",
			want:   "export PARAM='test-value'\n",
		},
		{
			name:   "github_env_appends",
			format: "github-env",
			want:   "EXISTING=value\nPARAM=test-value\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rts := setupReadTest(t)
			defer rts.cleanup()

			testFile := filepath.Join(rts.tmpDir, "existing.env")
			err := os.WriteFile(testFile, []byte("EXISTING=value\n"), 0600)
			if err != nil {
				t.Fatalf("Failed to write existing file: %v", err)
			}

			testRoot := &cobra.Command{Use: "params2env"}
			setupReadFlags(t, testRoot)

			args := []string{"read", "--path", "/test/param", "--region", "us-west-2", "--format", tt.format, "--file", testFile}
			testRoot.SetArgs(args)
			err = testRoot.Execute()
			if err != nil {
				t.Fatalf("Execute() failed: %v", err)
			}

			content, err := os.ReadFile(testFile) //nolint:gosec // G304: path is a test temp file
			if err != nil {
				t.Fatalf("Failed to read output file: %v", err)
			}
			if string(content) != tt.want {
				t.Errorf("File content = %q, want %q", string(content), tt.want)
			}
		})
	}
}

func TestReadSingleLineGithubEnv(t *testing.T) {
	cleanup := setupExecuteTest(t)
	defer cleanup()
	setupRootCmd()

	tmpEnvFile := t.TempDir() + "/GITHUB_ENV"
	t.Setenv("GITHUB_ENV", tmpEnvFile)
	readFormat = "github-env"

	rootCmd.SetArgs([]string{"read", "--path", "/test/singleline"})
	err := Execute(context.Background())
	if err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	data, err := os.ReadFile(tmpEnvFile) //nolint:gosec // G304: path is a test temp file
	if err != nil {
		t.Fatalf("failed to read github env file: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, "test-value") {
		t.Errorf("Expected value 'test-value' in env file, got:\n%s", content)
	}
	if strings.Contains(content, "<<") {
		t.Errorf("Single-line value should not use a delimiter, got:\n%s", content)
	}
}

func TestReadMultiLineGithubEnv(t *testing.T) {
	cleanup := setupExecuteTest(t)
	defer cleanup()
	setupRootCmd()
	t.Setenv("GITHUB_ACTIONS", "true")

	multiLineValue := `line1
line2
line3`

	mockClient := &awstest.MockSSMClient{
		GetParamFunc: func(ctx context.Context, input *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			return &ssm.GetParameterOutput{
				Parameter: &types.Parameter{Value: &multiLineValue},
			}, nil
		},
	}
	origNewClient := aws.NewClient
	aws.NewClient = func(ctx context.Context, region, role string) (*aws.Client, error) {
		return &aws.Client{SSMClient: mockClient}, nil
	}
	defer func() { aws.NewClient = origNewClient }()

	tmpEnvFile := t.TempDir() + "/GITHUB_ENV"
	t.Setenv("GITHUB_ENV", tmpEnvFile)
	readFormat = "github-env"

	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"read", "--path", "/test/multiline"})
		err := Execute(context.Background())
		if err != nil {
			t.Fatalf("Execute() failed: %v", err)
		}
	})

	// Env file should contain a random delimiter block
	data, err := os.ReadFile(tmpEnvFile) //nolint:gosec // G304: path is a test temp file
	if err != nil {
		t.Fatalf("failed to read github env file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "<<ghadelimiter_") {
		t.Errorf("Expected random delimiter syntax for multi-line value, got:\n%s", content)
	}

	// All lines preserved
	for _, line := range []string{"line1", "line2", "line3"} {
		if !strings.Contains(content, line) {
			t.Errorf("Expected line '%s' in env file, got:\n%s", line, content)
		}
	}

	// Each line should be masked separately
	expectedMasks := []string{
		"::add-mask::line1",
		"::add-mask::line2",
		"::add-mask::line3",
	}
	for _, mask := range expectedMasks {
		if !strings.Contains(out, mask) {
			t.Errorf("Expected mask %q in output, got:\n%s", mask, out)
		}
	}
}

func TestReadEnvShellFormat(t *testing.T) {
	cleanup := setupExecuteTest(t)
	defer cleanup()
	setupRootCmd()

	readFormat = "env"
	tmpFile := t.TempDir() + "/.env"
	readFile = tmpFile

	rootCmd.SetArgs([]string{"read", "--path", "/test/env"})
	err := Execute(context.Background())
	if err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	data, err := os.ReadFile(tmpFile) //nolint:gosec // G304: path is a test temp file
	if err != nil {
		t.Fatalf("failed to read env file: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, `export`) {
		t.Errorf("Expected export line, got:\n%s", content)
	}
	if !strings.Contains(content, "test-value") {
		t.Errorf("Expected value 'test-value', got:\n%s", content)
	}
}

func TestGithubEnvRequiresFileDestination(t *testing.T) {
	rts := setupReadTest(t)
	defer rts.cleanup()

	t.Setenv("GITHUB_ENV", "") // restores the old value after the test
	err := os.Unsetenv("GITHUB_ENV")
	if err != nil {
		t.Fatalf("Failed to unset GITHUB_ENV: %v", err)
	}

	testRoot := &cobra.Command{Use: "params2env"}
	setupReadFlags(t, testRoot)

	args := []string{"read", "--path", "/test/param", "--region", "us-west-2", "--format", "github-env"}
	testRoot.SetArgs(args)
	err = testRoot.Execute()

	if err == nil {
		t.Error("Expected error when using github-env format without file destination, got none")
	}

	expectedError := "github-env format requires --file or GITHUB_ENV environment variable"
	if !containsString(err.Error(), expectedError) {
		t.Errorf("Expected error containing %q, got: %v", expectedError, err)
	}
}
