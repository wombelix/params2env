// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func TestReadValueFromStdin(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantValue string
		wantErr   bool
	}{
		{
			name:      "simple value",
			input:     "mysecret\n",
			wantValue: "mysecret",
			wantErr:   false,
		},
		{
			name:      "value with spaces preserved",
			input:     "my secret value\n",
			wantValue: "my secret value",
			wantErr:   false,
		},
		{
			name:      "empty value",
			input:     "\n",
			wantValue: "",
			wantErr:   true,
		},
		{
			name:      "value without newline",
			input:     "mysecret",
			wantValue: "mysecret",
			wantErr:   false,
		},
		{
			name:      "leading spaces preserved",
			input:     "  leadingspaces\n",
			wantValue: "  leadingspaces",
			wantErr:   false,
		},
		{
			name:      "trailing spaces preserved",
			input:     "trailingspaces  \n",
			wantValue: "trailingspaces  ",
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := bytes.NewBufferString(tt.input)
			value, err := readValueFromReader(reader)

			if (err != nil) != tt.wantErr {
				t.Errorf("readValueFromReader() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if !tt.wantErr && value != tt.wantValue {
				t.Errorf("readValueFromReader() = %q, want %q", value, tt.wantValue)
			}
		})
	}
}

func TestReadValueInteractive(t *testing.T) {
	tests := []struct {
		name      string
		paramType string
		input     string
		wantValue string
	}{
		{
			name:      "string type from stdin",
			paramType: "String",
			input:     "regular-value\n",
			wantValue: "regular-value",
		},
		{
			name:      "securestring type from stdin",
			paramType: "SecureString",
			input:     "secret-value\n",
			wantValue: "secret-value",
		},
		{
			name:      "multi-line value from stdin",
			paramType: "SecureString",
			input:     "line1\nline2\n",
			wantValue: "line1\nline2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("Failed to create pipe: %v", err)
			}
			_, err = w.WriteString(tt.input)
			if err != nil {
				t.Fatalf("Failed to write to pipe: %v", err)
			}
			err = w.Close()
			if err != nil {
				t.Fatalf("Failed to close pipe: %v", err)
			}

			oldStdin := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = oldStdin }()

			value, err := readValueInteractive(tt.paramType)
			if err != nil {
				t.Errorf("readValueInteractive() error = %v", err)
				return
			}

			if value != tt.wantValue {
				t.Errorf("readValueInteractive() = %q, want %q", value, tt.wantValue)
			}
		})
	}
}

func readValueFromReader(r io.Reader) (string, error) {
	buf := make([]byte, 4096)
	n, err := r.Read(buf)
	if err != nil && err != io.EOF {
		return "", err
	}

	value := string(buf[:n])
	if len(value) > 0 && value[len(value)-1] == '\n' {
		value = value[:len(value)-1]
	}

	if value == "" {
		return "", io.EOF
	}

	return value, nil
}
