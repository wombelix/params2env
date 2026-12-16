// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type testEnv struct {
	tmpDir   string
	origHome string
	origWd   string
}

func setupTestEnv(t *testing.T, prefix string) *testEnv {
	tmpDir, err := os.MkdirTemp("", prefix)
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	origHome := os.Getenv("HOME")
	os.Setenv("HOME", tmpDir)

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}

	return &testEnv{
		tmpDir:   tmpDir,
		origHome: origHome,
		origWd:   origWd,
	}
}

func (te *testEnv) cleanup(t *testing.T) {
	if err := os.RemoveAll(te.tmpDir); err != nil {
		t.Errorf("Failed to remove temp directory: %v", err)
	}
	if err := os.Setenv("HOME", te.origHome); err != nil {
		t.Errorf("Failed to restore HOME environment variable: %v", err)
	}
	if err := os.Chdir(te.origWd); err != nil {
		t.Errorf("Failed to change back to original directory: %v", err)
	}
}

func TestLoadConfig(t *testing.T) {
	te := setupTestEnv(t, "params2env-test")
	t.Cleanup(func() { te.cleanup(t) })

	// Create test files
	homeConfig := filepath.Join(te.tmpDir, ".params2env.yaml")
	localConfig := filepath.Join(te.tmpDir, "work", ".params2env.yaml")

	// Create home config
	homeContent := []byte(`
region: eu-central-1
replica: eu-west-1
file: ~/.secrets
upper: true
env_prefix: HOME_
role: arn:aws:iam::123:role/home
kms: alias/myapp-key
format: env
params:
  - name: /home/secret
    env: HOME_SECRET
    region: us-east-1
`)
	if err := os.WriteFile(homeConfig, homeContent, 0644); err != nil {
		t.Fatalf("Failed to write home config: %v", err)
	}

	// Create local config directory and file
	if err := os.MkdirAll(filepath.Join(te.tmpDir, "work"), 0755); err != nil {
		t.Fatalf("Failed to create work dir: %v", err)
	}

	localContent := []byte(`
region: us-west-2
env_prefix: LOCAL_
role: arn:aws:iam::123:role/local
kms: alias/local-key
format: github-env
params:
  - name: /local/secret
    env: LOCAL_SECRET
`)
	if err := os.WriteFile(localConfig, localContent, 0644); err != nil {
		t.Fatalf("Failed to write local config: %v", err)
	}

	// Change to work directory for test
	if err := os.Chdir(filepath.Join(te.tmpDir, "work")); err != nil {
		t.Fatalf("Failed to change to work directory: %v", err)
	}

	// Test configuration loading
	tests := []struct {
		name    string
		want    *Config
		wantErr bool
	}{
		{
			name: "load and merge configs",
			want: &Config{
				Region:    "us-west-2",                   // From local config
				Replica:   "eu-west-1",                   // From home config
				File:      "~/.secrets",                  // From home config
				Upper:     boolPtr(true),                 // From home config
				EnvPrefix: "LOCAL_",                      // From local config
				Role:      "arn:aws:iam::123:role/local", // From local config
				KMS:       "alias/local-key",             // From local config
				Format:    "github-env",                  // From local config
				Params: []ParamConfig{
					{
						Name: "/local/secret",
						Env:  "LOCAL_SECRET",
					},
				},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadConfig()
			if (err != nil) != tt.wantErr {
				t.Errorf("LoadConfig() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("LoadConfig() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoadConfigNoFiles(t *testing.T) {
	te := setupTestEnv(t, "params2env-test-nofiles")
	defer te.cleanup(t)

	// Change to temp directory
	if err := os.Chdir(te.tmpDir); err != nil {
		t.Fatalf("Failed to change to temp directory: %v", err)
	}

	// Test loading with no config files
	cfg, err := LoadConfig()
	if err != nil {
		t.Errorf("LoadConfig() error = %v, want no error", err)
	}
	if cfg == nil {
		t.Error("LoadConfig() returned nil, want empty config")
	}
}

func TestLoadConfigInvalidYAML(t *testing.T) {
	te := setupTestEnv(t, "params2env-test-invalid")
	defer te.cleanup(t)

	// Create invalid config files
	homeConfig := filepath.Join(te.tmpDir, ".params2env.yaml")

	invalidContent := []byte(`
region: [invalid yaml
`)
	if err := os.WriteFile(homeConfig, invalidContent, 0644); err != nil {
		t.Fatalf("Failed to write invalid home config: %v", err)
	}

	// Create work directory and local config
	if err := os.MkdirAll(filepath.Join(te.tmpDir, "work"), 0755); err != nil {
		t.Fatalf("Failed to create work directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(te.tmpDir, "work", ".params2env.yaml"), invalidContent, 0644); err != nil {
		t.Fatalf("Failed to write invalid local config: %v", err)
	}

	// Change to work directory
	if err := os.Chdir(filepath.Join(te.tmpDir, "work")); err != nil {
		t.Fatalf("Failed to change to work directory: %v", err)
	}

	// Test loading invalid config - should now fail fast
	cfg, err := LoadConfig()
	if err == nil {
		t.Error("LoadConfig() error = nil, want error for invalid YAML")
	}
	if cfg != nil {
		t.Error("LoadConfig() returned config, want nil for invalid YAML")
	}
}

func TestLoadConfigHomeError(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)
	os.Unsetenv("HOME")

	// Test loading config without HOME set
	cfg, err := LoadConfig()
	if err != nil {
		t.Errorf("LoadConfig() error = %v, want no error when HOME is not set", err)
	}
	if cfg == nil {
		t.Error("LoadConfig() returned nil, want empty config")
	}
}

func TestLoadConfigFilePermissionError(t *testing.T) {
	te := setupTestEnv(t, "params2env-test-perms")
	defer te.cleanup(t)

	// Create config file with no read permissions
	configPath := filepath.Join(te.tmpDir, ".params2env.yaml")
	if err := os.WriteFile(configPath, []byte("region: us-west-2"), 0000); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}

	// Test loading config with unreadable file - should now fail fast
	cfg, err := LoadConfig()
	if err == nil {
		t.Error("LoadConfig() error = nil, want error when config file is unreadable")
	}
	if cfg != nil {
		t.Error("LoadConfig() returned config, want nil when config file is unreadable")
	}
}

func TestMergeConfig(t *testing.T) {
	tests := []struct {
		name   string
		global *Config
		local  *Config
		want   *Config
	}{
		{
			name: "merge all fields",
			global: &Config{
				Region:    "us-west-2",
				Replica:   "us-east-1",
				File:      "~/.env",
				Upper:     boolPtr(false),
				EnvPrefix: "GLOBAL_",
				Role:      "arn:aws:iam::123:role/global",
				KMS:       "alias/global-key",
				Format:    "env",
				Params: []ParamConfig{
					{Name: "/global/param"},
				},
			},
			local: &Config{
				Region:    "eu-central-1",
				Replica:   "eu-west-1",
				File:      "./local.env",
				Upper:     boolPtr(true),
				EnvPrefix: "LOCAL_",
				Role:      "arn:aws:iam::123:role/local",
				KMS:       "alias/local-key",
				Format:    "github-env",
				Params: []ParamConfig{
					{Name: "/local/param"},
				},
			},
			want: &Config{
				Region:    "eu-central-1",
				Replica:   "eu-west-1",
				File:      "./local.env",
				Upper:     boolPtr(true),
				EnvPrefix: "LOCAL_",
				Role:      "arn:aws:iam::123:role/local",
				KMS:       "alias/local-key",
				Format:    "github-env",
				Params: []ParamConfig{
					{Name: "/local/param"},
				},
			},
		},
		{
			name: "merge empty local",
			global: &Config{
				Region:    "us-west-2",
				Replica:   "us-east-1",
				File:      "~/.env",
				Upper:     boolPtr(false),
				EnvPrefix: "GLOBAL_",
				Role:      "arn:aws:iam::123:role/global",
				KMS:       "alias/global-key",
				Format:    "env",
				Params: []ParamConfig{
					{Name: "/global/param"},
				},
			},
			local: &Config{},
			want: &Config{
				Region:    "us-west-2",
				Replica:   "us-east-1",
				File:      "~/.env",
				Upper:     boolPtr(false),
				EnvPrefix: "GLOBAL_",
				Role:      "arn:aws:iam::123:role/global",
				KMS:       "alias/global-key",
				Format:    "env",
				Params: []ParamConfig{
					{Name: "/global/param"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mergeConfig(tt.global, tt.local)
			if !reflect.DeepEqual(tt.global, tt.want) {
				t.Errorf("mergeConfig() = %v, want %v", tt.global, tt.want)
			}
		})
	}
}

func TestConfigFormatValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  *Config
		wantErr bool
	}{
		{
			name: "valid env format",
			config: &Config{
				Format: "env",
			},
			wantErr: false,
		},
		{
			name: "valid github-env format",
			config: &Config{
				Format: "github-env",
			},
			wantErr: false,
		},
		{
			name: "empty format is valid",
			config: &Config{
				Format: "",
			},
			wantErr: false,
		},
		{
			name: "invalid format",
			config: &Config{
				Format: "invalid",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Config.Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLoadFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Config
		wantErr bool
	}{
		{
			name:    "known keys",
			content: "region: eu-central-1\nparams:\n  - name: /app/key\n    env: KEY\n",
			want: Config{
				Region: "eu-central-1",
				Params: []ParamConfig{{Name: "/app/key", Env: "KEY"}},
			},
		},
		{
			name:    "empty file",
			content: "",
			want:    Config{},
		},
		{
			name:    "unknown top-level key prefix",
			content: "prefix: APP\n",
			wantErr: true,
		},
		{
			name:    "unknown top-level key output",
			content: "output: stdout\n",
			wantErr: true,
		},
		{
			name:    "unknown param key tags",
			content: "params:\n  - name: /app/key\n    tags:\n      Purpose: test\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".params2env.yaml")
			err := os.WriteFile(path, []byte(tt.content), 0o600)
			if err != nil {
				t.Fatalf("Failed to write config: %v", err)
			}

			var got Config
			err = loadFile(path, &got)
			if (err != nil) != tt.wantErr {
				t.Fatalf("loadFile() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("loadFile() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLocalConfigWarning(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{
			name: "no file and no role",
			cfg:  Config{Region: "eu-west-1"},
			want: "",
		},
		{
			name: "file only",
			cfg:  Config{File: ".env"},
			want: "warning: local config .params2env.yaml sets file, use it only if you trust it",
		},
		{
			name: "role only",
			cfg:  Config{Role: "arn:aws:iam::123456789012:role/test"},
			want: "warning: local config .params2env.yaml sets role, use it only if you trust it",
		},
		{
			name: "file and role",
			cfg:  Config{File: ".env", Role: "arn:aws:iam::123456789012:role/test"},
			want: "warning: local config .params2env.yaml sets file and role, use it only if you trust it",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := localConfigWarning(".params2env.yaml", &tt.cfg)
			if got != tt.want {
				t.Errorf("localConfigWarning() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadConfigLocalWarning(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "local config with role",
			content: "role: arn:aws:iam::123456789012:role/test\n",
			want:    "warning: local config .params2env.yaml sets role, use it only if you trust it\n",
		},
		{
			name:    "local config without file and role",
			content: "region: eu-west-1\n",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			workDir := t.TempDir()
			t.Chdir(workDir)
			err := os.WriteFile(".params2env.yaml", []byte(tt.content), 0o600)
			if err != nil {
				t.Fatalf("Failed to write config: %v", err)
			}

			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("os.Pipe() failed: %v", err)
			}
			origStderr := os.Stderr
			os.Stderr = w
			_, loadErr := LoadConfig()
			os.Stderr = origStderr
			err = w.Close()
			if err != nil {
				t.Fatalf("Failed to close pipe: %v", err)
			}
			output, err := io.ReadAll(r)
			if err != nil {
				t.Fatalf("Failed to read stderr: %v", err)
			}

			if loadErr != nil {
				t.Fatalf("LoadConfig() error = %v", loadErr)
			}
			if string(output) != tt.want {
				t.Errorf("stderr = %q, want %q", string(output), tt.want)
			}
		})
	}
}

func boolPtr(b bool) *bool {
	return &b
}
