// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wombelix/params2env/internal/aws"
	"github.com/wombelix/params2env/internal/config"
	"github.com/wombelix/params2env/internal/validation"
)

var (
	readPath              string
	readRegion            string
	readRole              string
	readFile              string
	readUpper             bool
	readPrefix            string
	readEnvName           string
	readFormat            string
	readFormatExplicitSet bool
	readUpperExplicitSet  bool
)

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type paramOutput struct {
	name  string
	value string
}

var readCmd = &cobra.Command{
	Use:   "read",
	Short: "Read a parameter from SSM Parameter Store",
	Long: `Read a parameter from SSM Parameter Store.

The parameter value will be printed to stdout in the format:
export PARAM='value'

Output formats:
  env (default): export KEY='value' - for shell sourcing
  github-env:    KEY=value - for GitHub Actions with automatic masking

Examples:
  # Read a single parameter
  params2env read --path /myapp/config/url

  # Read a parameter and write to a file
  params2env read --path /myapp/config/url --file /etc/env.d/myapp

  # GitHub Actions format (auto-detects $GITHUB_ENV)
  params2env read --path /myapp/secret --format github-env

  # Read a parameter with custom environment variable name
  params2env read --path /myapp/config/url --env MY_URL

  # Read a parameter with prefix and uppercase name
  params2env read --path /myapp/config/url --env-prefix MYAPP --upper`,
	PreRunE: validateReadFlags,
	RunE:    runRead,
}

func validateReadFlags(cmd *cobra.Command, args []string) error {
	if readPath != "" {
		if err := validation.ValidateParameterPath(readPath); err != nil {
			return err
		}
	}

	if readFormat != "env" && readFormat != "github-env" {
		return fmt.Errorf("invalid format %q (must be 'env' or 'github-env')", readFormat)
	}

	readFormatExplicitSet = cmd.Flags().Changed("format")
	readUpperExplicitSet = cmd.Flags().Changed("upper")

	return nil
}

func runRead(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	// Both read paths use the merged values. Flags win over config.
	mergeReadConfig(cfg)

	err = validateReadValues(cfg)
	if err != nil {
		return err
	}

	if readPath == "" && (cfg == nil || len(cfg.Params) == 0) {
		return errors.New("required flag \"path\" not set")
	}

	if readFormat == "github-env" && readFile == "" && os.Getenv("GITHUB_ENV") == "" {
		return errors.New("github-env format requires --file or GITHUB_ENV environment variable")
	}

	if readPath == "" {
		return handleConfigParameters(cfg)
	}

	return handleSingleParameter(cfg)
}

// validateReadValues checks the values from flags and config after the merge.
func validateReadValues(cfg *config.Config) error {
	err := validation.ValidateRegion(readRegion)
	if err != nil {
		return err
	}

	err = validation.ValidateRoleARN(readRole)
	if err != nil {
		return err
	}

	if cfg == nil {
		return nil
	}
	for _, param := range cfg.Params {
		err = validation.ValidateRegion(param.Region)
		if err != nil {
			return fmt.Errorf("parameter %s: %w", param.Name, err)
		}
	}
	return nil
}

func handleConfigParameters(cfg *config.Config) error {
	var outputs []paramOutput
	for _, param := range cfg.Params {
		value, err := getParameterValue(param.Name, param.Region, readRegion)
		if err != nil {
			return err
		}

		if readFormat == "github-env" {
			maskValue(value)
		}

		name, err := formatEnvName(param.Name, param.Env, cfg)
		if err != nil {
			return err
		}
		outputs = append(outputs, paramOutput{name: name, value: value})
	}

	return writeOutput(outputs, cfg.Params, cfg)
}

func handleSingleParameter(cfg *config.Config) error {
	if err := ensureReadRegionIsSet(); err != nil {
		return err
	}

	value, err := getParameterValue(readPath, readRegion, "")
	if err != nil {
		return err
	}

	if readFormat == "github-env" {
		maskValue(value)
	}

	name, err := formatEnvName(readPath, readEnvName, cfg)
	if err != nil {
		return err
	}
	outputs := []paramOutput{{name: name, value: value}}

	return writeOutput(outputs, []config.ParamConfig{{Name: readPath}}, cfg)
}

// maskValue prints ::add-mask:: commands for GitHub Actions.
// Outside GitHub Actions it prints nothing, because the command would show the secret.
// For multi-line values, each line is masked separately.
// https://docs.github.com/en/actions/writing-workflows/choosing-what-your-workflow-does/workflow-commands-for-github-actions#masking-a-value-in-a-log
func maskValue(value string) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return
	}
	for _, line := range strings.Split(value, "\n") {
		if line != "" {
			fmt.Printf("::add-mask::%s\n", line)
		}
	}
}

func mergeReadConfig(cfg *config.Config) {
	if cfg == nil {
		return
	}
	if readRegion == "" {
		readRegion = cfg.Region
	}
	if readRole == "" {
		readRole = cfg.Role
	}
	if readPrefix == "" {
		readPrefix = cfg.EnvPrefix
	}
	if readFile == "" {
		readFile = cfg.File
	}
	if !readFormatExplicitSet && cfg.Format != "" {
		readFormat = cfg.Format
	}
	if !readUpperExplicitSet && cfg.Upper != nil {
		readUpper = *cfg.Upper
	}
}

func ensureReadRegionIsSet() error {
	if readRegion == "" {
		if readRegion = os.Getenv("AWS_REGION"); readRegion == "" {
			return fmt.Errorf("AWS region must be specified via --region, config file, or AWS_REGION environment variable")
		}
		if err := validation.ValidateRegion(readRegion); err != nil {
			return fmt.Errorf("invalid AWS_REGION environment variable: %w", err)
		}
	}
	return nil
}

func getParameterValue(paramName, paramRegion, defaultRegion string) (string, error) {
	region := paramRegion
	if region == "" {
		region = defaultRegion
	}
	if region == "" {
		region = os.Getenv("AWS_REGION")
		if region != "" {
			if err := validation.ValidateRegion(region); err != nil {
				return "", fmt.Errorf("invalid AWS_REGION environment variable: %w", err)
			}
		}
	}
	if region == "" {
		return "", fmt.Errorf("AWS region must be specified via config, --region, or AWS_REGION environment variable")
	}

	ctx := context.Background()
	client, err := aws.NewClient(ctx, region, readRole)
	if err != nil {
		return "", fmt.Errorf("failed to create AWS client: %w", err)
	}

	value, err := client.GetParameter(ctx, paramName)
	if err != nil {
		if errors.Is(err, aws.ErrNotFound) {
			return "", fmt.Errorf("parameter '%s' not found in region '%s'", paramName, region)
		}
		if errors.Is(err, aws.ErrNoAccess) {
			return "", fmt.Errorf("access denied to parameter '%s' in region '%s': check IAM permissions", paramName, region)
		}
		if strings.Contains(err.Error(), "throttl") {
			return "", fmt.Errorf("request throttled for parameter '%s' in region '%s': try again later", paramName, region)
		}
		return "", fmt.Errorf("failed to get parameter '%s' from region '%s': %w", paramName, region, err)
	}

	return value, nil
}

func formatEnvName(paramPath, envName string, cfg *config.Config) (string, error) {
	name := envName
	if name == "" {
		// Derived names may contain characters a shell rejects.
		name = filepath.Base(paramPath)
		name = strings.NewReplacer("-", "_", ".", "_").Replace(name)

		// An explicit name is final, so only derived names get the prefix.
		if readPrefix != "" {
			name = readPrefix + "_" + name
		} else if cfg != nil && cfg.EnvPrefix != "" {
			name = cfg.EnvPrefix + "_" + name
		}
	}

	if readUpper {
		name = strings.ToUpper(name)
	}

	if !envNamePattern.MatchString(name) {
		return "", fmt.Errorf("invalid environment variable name %q: must match %s", name, envNamePattern)
	}
	return name, nil
}

func writeOutput(outputs []paramOutput, params []config.ParamConfig, cfg *config.Config) error {
	if readFormat == "github-env" {
		return writeGithubEnvOutput(outputs, cfg)
	}
	return writeEnvOutput(outputs, params)
}

func writeGithubEnvOutput(outputs []paramOutput, cfg *config.Config) error {
	var fileContent []string

	for _, out := range outputs {
		delimiter := "ghadelimiter_" + rand.Text()
		entry, err := githubEnvEntry(out.name, out.value, delimiter)
		if err != nil {
			return err
		}
		fileContent = append(fileContent, entry)
	}

	outputFile := readFile
	if outputFile == "" {
		outputFile = os.Getenv("GITHUB_ENV")
	}

	if outputFile != "" {
		return appendToFile(outputFile, strings.Join(fileContent, "\n")+"\n")
	}
	return nil
}

// githubEnvEntry formats one GITHUB_ENV entry. Multi-line values use the
// delimiter syntax, which needs the delimiter on its own line.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands#multiline-strings
func githubEnvEntry(name, value, delimiter string) (string, error) {
	if !strings.Contains(value, "\n") {
		return name + "=" + value, nil
	}

	// Same check as actions/toolkit, so a value cannot end the block early.
	if strings.Contains(value, delimiter) {
		return "", fmt.Errorf("value of %s contains the delimiter %q", name, delimiter)
	}

	if !strings.HasSuffix(value, "\n") {
		value += "\n"
	}
	return name + "<<" + delimiter + "\n" + value + delimiter, nil
}

func writeEnvOutput(outputs []paramOutput, params []config.ParamConfig) error {
	// Build output in shell export format
	var lines []string
	for _, out := range outputs {
		lines = append(lines, fmt.Sprintf("export %s=%s", out.name, shellQuote(out.value)))
	}
	output := strings.Join(lines, "\n") + "\n"

	if readFile != "" {
		dir := filepath.Dir(readFile)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}

		for _, param := range params {
			region := param.Region
			if region == "" {
				region = readRegion
			}
			fmt.Fprintf(os.Stderr, "Reading parameter '%s' from region '%s'\n", param.Name, region)
		}

		return overwriteFile(readFile, output)
	}

	fmt.Print(output)
	return nil
}

// shellQuote wraps value in POSIX single quotes, so a shell does not expand it.
func shellQuote(value string) string {
	escaped := strings.ReplaceAll(value, "'", `'\''`)
	return "'" + escaped + "'"
}

func overwriteFile(filename, content string) error {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600) //nolint:gosec // G304: output path is chosen by the user
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}
	defer func() { _ = file.Close() }()

	_, err = file.WriteString(content)
	if err != nil {
		return fmt.Errorf("failed to write to file: %w", err)
	}
	return nil
}

func appendToFile(filename, content string) error {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600) //nolint:gosec // G304: output path is chosen by the user
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}
	defer func() { _ = file.Close() }()

	_, err = file.WriteString(content)
	if err != nil {
		return fmt.Errorf("failed to write to file: %w", err)
	}
	return nil
}

func init() {
	registerReadFlags()
}

// registerReadFlags registers the flags of the read command.
func registerReadFlags() {
	readCmd.Flags().StringVar(&readPath, "path", "", "Parameter path (required if no parameters defined in config)")
	readCmd.Flags().StringVar(&readRegion, "region", "", "AWS region (optional, default: from AWS config or environment)")
	readCmd.Flags().StringVar(&readRole, "role", "", "AWS role ARN to assume (optional)")
	readCmd.Flags().StringVar(&readFile, "file", "", "File to write to (optional)")
	readCmd.Flags().BoolVar(&readUpper, "upper", true, "Convert env var name to uppercase")
	readCmd.Flags().StringVar(&readPrefix, "env-prefix", "", "Prefix for env var names derived from the path")
	readCmd.Flags().StringVar(&readEnvName, "env", "", "Environment variable name")
	readCmd.Flags().StringVar(&readFormat, "format", "env", "Output format: 'env' or 'github-env'")
}
