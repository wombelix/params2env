// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"testing"

	"github.com/wombelix/params2env/internal/config"
)

func TestShellQuote(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "plain", value: "test-value", want: `'test-value'`},
		{name: "empty", value: "", want: `''`},
		{name: "variable", value: "$HOME", want: `'$HOME'`},
		{name: "command_substitution", value: "$(echo INJECTED)", want: `'$(echo INJECTED)'`},
		{name: "backticks", value: "`echo INJECTED`", want: "'`echo INJECTED`'"},
		{name: "single_quote", value: "it's", want: `'it'\''s'`},
		{name: "double_quote", value: `say "hi"`, want: `'say "hi"'`},
		{name: "backslash", value: `a\nb`, want: `'a\nb'`},
		{name: "newline", value: "line1\nline2", want: "'line1\nline2'"},
		{name: "non_ascii", value: "gruesse aus Muenchen \u00fc\u4e16", want: "'gruesse aus Muenchen \u00fc\u4e16'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shellQuote(tt.value)
			if got != tt.want {
				t.Errorf("shellQuote(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestMaskValue(t *testing.T) {
	tests := []struct {
		name          string
		githubActions string
		value         string
		want          string
	}{
		{name: "in_github_actions", githubActions: "true", value: "secret", want: "::add-mask::secret\n"},
		{name: "in_github_actions_multi_line", githubActions: "true", value: "a\n\nb", want: "::add-mask::a\n::add-mask::b\n"},
		{name: "outside_github_actions", githubActions: "", value: "secret", want: ""},
		{name: "github_actions_false", githubActions: "false", value: "secret", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GITHUB_ACTIONS", tt.githubActions)
			got := captureOutput(func() {
				maskValue(tt.value)
			})
			if got != tt.want {
				t.Errorf("maskValue(%q) with GITHUB_ACTIONS=%q printed %q, want %q", tt.value, tt.githubActions, got, tt.want)
			}
		})
	}
}

func TestGithubEnvEntry(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "single_line", value: "test-value", want: "PARAM=test-value"},
		{name: "multi_line_without_trailing_newline", value: "a\nb", want: "PARAM<<DELIM\na\nb\nDELIM"},
		{name: "multi_line_with_trailing_newline", value: "a\nb\n", want: "PARAM<<DELIM\na\nb\nDELIM"},
		{name: "injection_attempt", value: "a\nEOF\nBASH_ENV=/tmp/x", want: "PARAM<<DELIM\na\nEOF\nBASH_ENV=/tmp/x\nDELIM"},
		{name: "value_contains_delimiter", value: "a\nDELIM\nBASH_ENV=/tmp/x", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := githubEnvEntry("PARAM", tt.value, "DELIM")
			if tt.wantErr {
				if err == nil {
					t.Errorf("githubEnvEntry(%q) expected error, got %q", tt.value, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("githubEnvEntry(%q) unexpected error: %v", tt.value, err)
			}
			if got != tt.want {
				t.Errorf("githubEnvEntry(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestFormatEnvName(t *testing.T) {
	tests := []struct {
		name      string
		paramPath string
		envName   string
		prefix    string
		cfg       *config.Config
		upper     bool
		want      string
		wantErr   bool
	}{
		{name: "derived_dash", paramPath: "/app/db-password", upper: true, want: "DB_PASSWORD"},
		{name: "derived_dot", paramPath: "/app/db.host", upper: false, want: "db_host"},
		{name: "derived_leading_digit", paramPath: "/app/1password", wantErr: true},
		{name: "explicit_valid", paramPath: "/app/x", envName: "MY_VAR", want: "MY_VAR"},
		{name: "explicit_dash_not_mapped", paramPath: "/app/x", envName: "MY-VAR", wantErr: true},
		{name: "explicit_semicolon", paramPath: "/app/x", envName: "A;rm -rf /", wantErr: true},
		{name: "explicit_newline", paramPath: "/app/x", envName: "A\nBASH_ENV", wantErr: true},
		{name: "flag_prefix_valid", paramPath: "/app/db-password", prefix: "MYAPP", upper: true, want: "MYAPP_DB_PASSWORD"},
		{name: "flag_prefix_invalid", paramPath: "/app/x", prefix: "MY-APP", wantErr: true},
		{name: "config_prefix_invalid", paramPath: "/app/x", cfg: &config.Config{EnvPrefix: "A=B"}, wantErr: true},
		{name: "explicit_ignores_flag_prefix", paramPath: "/app/x", envName: "LEGACY_KEY", prefix: "APP", want: "LEGACY_KEY"},
		{name: "explicit_ignores_config_prefix", paramPath: "/app/x", envName: "LEGACY_KEY", cfg: &config.Config{EnvPrefix: "APP"}, want: "LEGACY_KEY"},
	}

	origPrefix := readPrefix
	origUpper := readUpper
	defer func() {
		readPrefix = origPrefix
		readUpper = origUpper
	}()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readPrefix = tt.prefix
			readUpper = tt.upper

			got, err := formatEnvName(tt.paramPath, tt.envName, tt.cfg)
			if tt.wantErr {
				if err == nil {
					t.Errorf("formatEnvName(%q, %q) expected error, got %q", tt.paramPath, tt.envName, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("formatEnvName(%q, %q) unexpected error: %v", tt.paramPath, tt.envName, err)
			}
			if got != tt.want {
				t.Errorf("formatEnvName(%q, %q) = %q, want %q", tt.paramPath, tt.envName, got, tt.want)
			}
		})
	}
}
