// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

// Package config loads and merges YAML configs from ~/.params2env.yaml and ./.params2env.yaml.
// Local config takes precedence over global.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrInvalidConfig wraps all errors from Validate.
var ErrInvalidConfig = errors.New("invalid configuration")

// Config holds the settings of a config file.
type Config struct {
	Region    string        `yaml:"region,omitempty"`
	Replica   string        `yaml:"replica,omitempty"`
	File      string        `yaml:"file,omitempty"`
	Upper     *bool         `yaml:"upper,omitempty"`
	EnvPrefix string        `yaml:"env_prefix,omitempty"`
	Role      string        `yaml:"role,omitempty"`
	KMS       string        `yaml:"kms,omitempty"`
	Format    string        `yaml:"format,omitempty"`
	Params    []ParamConfig `yaml:"params,omitempty"`
}

// ParamConfig is one entry of the params list in a config file.
type ParamConfig struct {
	Name   string `yaml:"name"`
	Env    string `yaml:"env,omitempty"`
	Region string `yaml:"region,omitempty"`
}

// Validate checks that each param has a name and that format is empty, env or github-env.
func (c *Config) Validate() error {
	for i, param := range c.Params {
		if param.Name == "" {
			return fmt.Errorf("%w: parameter at index %d missing name", ErrInvalidConfig, i)
		}
	}

	if c.Format != "" && c.Format != "env" && c.Format != "github-env" {
		return fmt.Errorf("%w: invalid format %q (must be 'env' or 'github-env')", ErrInvalidConfig, c.Format)
	}

	return nil
}

// LoadConfig loads ~/.params2env.yaml, then ./.params2env.yaml. Local values win.
func LoadConfig() (*Config, error) {
	var cfg Config

	home, err := os.UserHomeDir()
	if err == nil {
		err = loadGlobalConfig(filepath.Join(home, ".params2env.yaml"), &cfg)
		if err != nil {
			return nil, err
		}
	}

	cwdConfig := ".params2env.yaml"
	if fileExists(cwdConfig) {
		localCfg := Config{}
		err = loadFile(cwdConfig, &localCfg)
		if err != nil {
			return nil, fmt.Errorf("failed to load local config %s: %w", cwdConfig, err)
		}
		err = localCfg.Validate()
		if err != nil {
			return nil, fmt.Errorf("invalid local config %s: %w", cwdConfig, err)
		}
		warning := localConfigWarning(cwdConfig, &localCfg)
		if warning != "" {
			fmt.Fprintln(os.Stderr, warning)
		}
		mergeConfig(&cfg, &localCfg)
	}

	return &cfg, nil
}

// Skips without error when the file is missing.
func loadGlobalConfig(filename string, cfg *Config) error {
	if !fileExists(filename) {
		return nil
	}
	err := loadFile(filename, cfg)
	if err != nil {
		return fmt.Errorf("failed to load global config %s: %w", filename, err)
	}
	err = cfg.Validate()
	if err != nil {
		return fmt.Errorf("invalid global config %s: %w", filename, err)
	}
	return nil
}

// A local config in an untrusted checkout can redirect output or assume a role.
func localConfigWarning(filename string, cfg *Config) string {
	var keys []string
	if cfg.File != "" {
		keys = append(keys, "file")
	}
	if cfg.Role != "" {
		keys = append(keys, "role")
	}
	if len(keys) == 0 {
		return ""
	}
	return fmt.Sprintf("warning: local config %s sets %s, use it only if you trust it", filename, strings.Join(keys, " and "))
}

func fileExists(filename string) bool {
	info, err := os.Stat(filename)
	return err == nil && !info.IsDir()
}

func loadFile(filename string, cfg *Config) error {
	data, err := os.ReadFile(filename) //nolint:gosec // G304: config path is chosen by the user
	if err != nil {
		return fmt.Errorf("failed to read config file %s: %w", sanitizeForLog(filename), err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	err = decoder.Decode(cfg)
	if errors.Is(err, io.EOF) {
		return nil // empty file
	}
	if err != nil {
		return fmt.Errorf("failed to parse YAML in %s: %w", sanitizeForLog(filename), err)
	}
	return nil
}

// Local wins. Params slice is replaced, not merged.
func mergeConfig(global, local *Config) {
	if local.Region != "" {
		global.Region = local.Region
	}
	if local.Replica != "" {
		global.Replica = local.Replica
	}
	if local.File != "" {
		global.File = local.File
	}
	if local.EnvPrefix != "" {
		global.EnvPrefix = local.EnvPrefix
	}
	if local.Role != "" {
		global.Role = local.Role
	}
	if local.KMS != "" {
		global.KMS = local.KMS
	}
	if local.Format != "" {
		global.Format = local.Format
	}
	if local.Upper != nil {
		global.Upper = local.Upper
	}
	if len(local.Params) > 0 {
		global.Params = local.Params
	}
}

// Strips control chars to prevent log injection.
func sanitizeForLog(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\t", "")
	return strings.ReplaceAll(s, "\x1b", "") // Remove escape sequences
}
