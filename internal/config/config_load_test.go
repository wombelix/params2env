// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigInvalidGlobal(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		wantPrefix string
	}{
		{
			name:       "invalid format",
			content:    "format: invalid\n",
			wantPrefix: "invalid global config ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := setupTestEnv(t)
			homeConfig := filepath.Join(tmpDir, ".params2env.yaml")
			err := os.WriteFile(homeConfig, []byte(tt.content), 0600)
			if err != nil {
				t.Fatalf("Failed to write home config: %v", err)
			}
			workDir := filepath.Join(tmpDir, "work")
			err = os.MkdirAll(workDir, 0750)
			if err != nil {
				t.Fatalf("Failed to create work directory: %v", err)
			}
			t.Chdir(workDir) // no local config here

			cfg, err := LoadConfig()
			if err == nil {
				t.Fatal("LoadConfig() error = nil, want error")
			}
			if !strings.HasPrefix(err.Error(), tt.wantPrefix) {
				t.Errorf("LoadConfig() error = %q, want prefix %q", err.Error(), tt.wantPrefix)
			}
			if cfg != nil {
				t.Error("LoadConfig() returned config, want nil")
			}
		})
	}
}
