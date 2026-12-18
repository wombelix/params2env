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
		GetParamFunc: func(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
			value := "test-value"
			return &ssm.GetParameterOutput{
				Parameter: &types.Parameter{
					Value: &value,
				},
			}, nil
		},
	}
	aws.NewClient = func(_ context.Context, _, _ string) (*aws.Client, error) {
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

func setupReadFlags(testRoot *cobra.Command) {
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

// setStdinPipe replaces os.Stdin with a pipe that holds input plus a newline.
// An empty input gives an empty pipe. The old stdin comes back on cleanup.
func setStdinPipe(t *testing.T, input string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("Failed to create pipe: %v", err)
	}
	if input != "" {
		_, err = w.WriteString(input + "\n")
		if err != nil {
			t.Fatalf("Failed to write to pipe: %v", err)
		}
	}
	err = w.Close()
	if err != nil {
		t.Fatalf("Failed to close pipe: %v", err)
	}
	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin })
}

type stdoutCapture struct {
	oldStdout *os.File
	reader    *os.File
	writer    *os.File
}

// startStdoutCapture replaces os.Stdout with a pipe until stop is called.
func startStdoutCapture(t *testing.T) *stdoutCapture {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("Failed to create pipe: %v", err)
	}
	c := &stdoutCapture{oldStdout: os.Stdout, reader: r, writer: w}
	os.Stdout = w
	return c
}

// stop restores os.Stdout and returns what was written to it.
func (c *stdoutCapture) stop(t *testing.T) string {
	t.Helper()
	err := c.writer.Close()
	if err != nil {
		t.Fatalf("Failed to close pipe writer: %v", err)
	}
	os.Stdout = c.oldStdout

	var buf bytes.Buffer
	_, err = io.Copy(&buf, c.reader)
	if err != nil {
		t.Fatalf("Failed to read captured output: %v", err)
	}
	return buf.String()
}

// assertFileMode fails the test if the permission bits of path are not want.
func assertFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Failed to stat %s: %v", path, err)
	}
	got := info.Mode().Perm()
	if got != want {
		t.Errorf("permissions of %s = %o, want %o", path, got, want)
	}
}
