<!--
SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>

SPDX-License-Identifier: Apache-2.0
-->

# AWS SSM Parameter Store to Environment variables

<!-- markdownlint-disable MD013 -->
[![REUSE status](https://api.reuse.software/badge/github.com/wombelix/params2env)](https://api.reuse.software/info/github.com/wombelix/params2env)
[![Mirror](https://github.com/wombelix/params2env/actions/workflows/mirror.yml/badge.svg)](https://github.com/wombelix/params2env/actions/workflows/mirror.yml)
[![Release](https://github.com/wombelix/params2env/actions/workflows/release.yml/badge.svg)](https://github.com/wombelix/params2env/actions/workflows/release.yml)
<!-- markdownlint-enable MD013 -->

## Table of Contents

* [Installation](#installation)
  * [GitHub Action](#github-action)
  * [Go Install](#go-install)
  * [Verify a release](#verify-a-release)
* [Shell Completion](#shell-completion)
* [CLI](#cli)
  * [Technical details](#technical-details)
* [Usage](#usage)
  * [Subcommand: read](#subcommand-read)
  * [Subcommand: create](#subcommand-create)
  * [Subcommand: modify](#subcommand-modify)
  * [Subcommand: delete](#subcommand-delete)
  * [YAML configuration file reference](#yaml-configuration-file-reference)
    * [Trust model](#trust-model)
* [Build and Test](#build-and-test)
  * [Taskfile](#taskfile)
  * [Integration Tests](#integration-tests)
* [Source](#source)
* [Contribute](#contribute)
* [License](#license)

## Installation

Binaries for Linux, macOS, and Windows on
[GitHub Releases](https://github.com/wombelix/params2env/releases).
Download and add to PATH.

### GitHub Action

Use the reusable action to install params2env in your
workflows (Linux runners only):

```yaml
- uses: wombelix/params2env@v1.0.0
```

This installs the latest released version of the CLI.
To pin a specific CLI version:

```yaml
- uses: wombelix/params2env@v1.0.0
  with:
    version: 0.4.0
```

The action version (e.g., `@v1.0.0`) and CLI version
can differ, allowing you to use a newer action while
pinning the CLI.

### Go Install

Or install via Go:

```bash
go install github.com/wombelix/params2env@latest
```

### Verify a release

Releases from 1.0.0 on have a build attestation. The GitHub Action
verifies the checksum and the attestation before it installs the
binary. For older releases it verifies only the checksum.

To verify a downloaded archive yourself:

```bash
gh attestation verify params2env_1.0.0_linux_amd64.tar.gz \
  --repo wombelix/params2env \
  --signer-workflow wombelix/params2env/.github/workflows/release.yml
```

Without the GitHub CLI, check the archive against the checksums file
of the same release. This detects a broken download, but not a
changed release, because both files come from the same place.

```bash
sha256sum --ignore-missing -c params2env_1.0.0_checksums.txt
```

## Shell Completion

Generate shell completion scripts.

```bash
# Bash (add to ~/.bashrc)
source <(params2env completion bash)

# Zsh (add to ~/.zshrc)
source <(params2env completion zsh)

# Fish (add to ~/.config/fish/config.fish)
params2env completion fish | source

# PowerShell (add to $PROFILE)
params2env completion powershell | Out-String | Invoke-Expression
```

## CLI

`params2env` reads AWS SSM Parameter Store parameters
and writes them as environment variables. Also supports
create, modify, and delete.

### Technical details

Uses AWS Go SDK. Minimal dependencies, prefers Go
standard library (slog, testing) where possible.

Config via YAML file (`~/.params2env.yaml` or
`.params2env.yaml`) or CLI args. CLI args override
config. Local config takes precedence over home
directory.

## Usage

Global flags:

| Flag | Description |
| ------------ | ----------------------------------------------------------------- |
| `--loglevel` | `debug`, `info`, `warn`, `error` (default: `info`) |
| `--version` | Print version |
| `--help` | Print help |

The AWS Region comes from `--region`, then the config file `region`,
then the `AWS_REGION` env var. `AWS_DEFAULT_REGION` and the Region of
an AWS profile are not used.

### Subcommand: read

| Flag | Description |
| -------------- | ------------------------------------------------------- |
| `--region` | AWS region (or config file region, or `AWS_REGION` env var) |
| `--path` | Parameter path (required) |
| `--role` | IAM role ARN to assume |
| `--file` | Output file (default: stdout). `env` overwrites the file, `github-env` appends |
| `--format` | Output format: `env` or `github-env` (default: `env`) |
| `--upper` | Uppercase env var names (default: `true`) |
| `--env-prefix` | Prefix for env var names derived from the path |
| `--env` | Custom env var name (overrides auto-generated name) |

**Environment variable naming:**

By default, the env var name is the last segment of the
parameter path, with `-` and `.` replaced by `_`. The prefix is
added with `_` between. With `--upper` (enabled by default), it
gets uppercased.

| Parameter Path | `--env-prefix` | `--upper` | Result |
| ------------------ | -------------- | --------- | ---------------- |
| `/app/db_password` | - | true | `DB_PASSWORD` |
| `/app/db_password` | `APP` | true | `APP_DB_PASSWORD` |
| `/app/db_password` | - | false | `db_password` |

Use `--env` to set a fully custom name when
auto-generation doesn't fit. A custom name gets no prefix,
but `--upper` still applies.

Every final name must match `^[A-Za-z_][A-Za-z0-9_]*$`,
otherwise params2env stops with an error.

**Output formats:**

| Format | Output | Use case |
| ----------------- | -------------------- | ------------------------------------- |
| `env` (default) | `export KEY='value'` | Shell sourcing |
| `github-env` | `KEY<<delimiter` block | GitHub Actions with automatic masking |

The `env` format quotes values in single quotes, so `eval` and
`source` never expand `$`, backticks or `$(...)` in a value.
The `github-env` format writes each value between a random
delimiter, so multi-line values work.

**GitHub Actions usage:**

The `github-env` format appends each value to the
`$GITHUB_ENV` file, or to `--file`. Inside GitHub Actions
(`GITHUB_ACTIONS=true`) it also prints masking commands
(`::add-mask::value`) to stdout. Outside GitHub Actions it
prints no masking commands, so the value never shows on
the terminal.

```bash
# GitHub Actions workflow
- name: Load secrets
  run: |
    params2env read --path "/app/db-password" --format github-env
    # Automatically writes to $GITHUB_ENV and masks the value

# Manual file specification
params2env read --path "/app/secret" --format github-env --file secrets.env
```

Example:

```bash
params2env read --region "eu-central-1" --path "/my/secret" \
  --role "arn:aws:iam::111122223333:role/my-role" \
  --file ~/.my-secret --upper=false --env "my_secret"

# GitHub Actions format
params2env read --path "/app/db-password" --format github-env

# Traditional shell format
params2env read --path "/app/config" --format env
```

Result in `~/.my-secret`:

```bash
export my_secret='<secret-value>'
```

To set env vars in your shell:

```bash
# Using eval
eval $(params2env read --path "/my/secret")

# Using source
source <(params2env read --path "/my/secret")
```

### Subcommand: create

| Flag | Description |
| --------------- | ------------------------------------------------------------------------- |
| `--region` | AWS region (or config file region, or `AWS_REGION` env var) |
| `--replica` | Replica region |
| `--path` | Parameter path (required) |
| `--description` | Parameter description |
| `--value` | Parameter value (optional, see below) |
| `--type` | `String` or `SecureString` (default: `String`) |
| `--kms` | KMS key for SecureString: key ID, `mrk-` ID, alias, key ARN or alias ARN (see below) |
| `--role` | IAM role ARN to assume |
| `--overwrite` | Overwrite existing (default: `false`) |

**Value input methods (in order of precedence):**

1. `--value` flag
1. Piped stdin (e.g., `echo "secret" | params2env create ...`)
1. Interactive prompt (SecureString: hidden, String: visible)

Piped input is read completely, one trailing newline is removed.
`--value` shows the value in the shell history and the process
list. Use stdin or the prompt for secrets.

**KMS key with `--replica`:** the key must exist in both Regions.
Use an alias that exists in both Regions or a multi-Region key
(`mrk-` ID or ARN). The Region of an alias ARN or a
multi-Region key ARN is replaced with the replica Region.
A single-Region key ID or ARN fails before any write.

Example:

```bash
# Pipe value to avoid shell history
echo "S3cr3t" | params2env create --region "eu-central-1" --replica "eu-west-1" \
  --path "/my/secret" \
  --description "Secret stored as SecureString" \
  --type "SecureString" \
  --kms "alias/myapp-key" \
  --role "arn:aws:iam::111122223333:role/my-role"

# Value as flag, only for values that are not secret
params2env create --path "/my/config" --value "some-value"

# AWS managed key
params2env create --path "/my/secret" --type "SecureString" --kms "alias/aws/ssm"

# Interactive (prompts for value, hidden for SecureString)
params2env create --path "/my/secret" --type "SecureString" --kms "alias/myapp-key"
```

### Subcommand: modify

| Flag | Description |
| --------------- | ---------------------------------------- |
| `--region` | AWS region (or config file region, or `AWS_REGION` env var) |
| `--replica` | Replica region |
| `--path` | Parameter path (required) |
| `--description` | Parameter description |
| `--value` | New value (optional, see below) |
| `--role` | IAM role ARN to assume |

**Value input methods (in order of precedence):**

1. `--value` flag
1. Piped stdin (e.g., `echo "newvalue" | params2env modify ...`)
1. Interactive prompt

Modify keeps the type and the KMS key. Without
`--description` the stored description stays.

Example:

```bash
# Pipe value to avoid shell history
echo "NewS3cr3t" | params2env modify --region "eu-central-1" --replica "eu-west-1" \
  --path "/my/secret" \
  --description "Secret stored as SecureString" \
  --role "arn:aws:iam::111122223333:role/my-role"

# Interactive
params2env modify --path "/my/secret"
```

### Subcommand: delete

| Flag | Description |
| ------------ | ---------------------------------------- |
| `--region` | AWS region (or config file region, or `AWS_REGION` env var) |
| `--replica` | Replica region to delete from |
| `--path` | Parameter path (required) |
| `--role` | IAM role ARN to assume |

Example:

```bash
params2env delete --region "eu-central-1" --replica "eu-west-1" \
  --path "/my/secret" \
  --role "arn:aws:iam::111122223333:role/my-role"
```

### YAML configuration file reference

Config file locations (local overrides global):
Global: `~/.params2env.yaml`.
Local: `.params2env.yaml`.

Unknown keys are an error. `env_prefix` applies only to
names derived from the path, a param `env` name is final.

```yaml
region: <aws region>
replica: <replica region>
file: <output file>
format: <output format: env or github-env>
upper: <uppercase env names, default true>
env_prefix: <env var prefix>
role: <iam role to assume>
kms: <kms key for SecureString>
params:
  - name: <param path>
    env: <custom env var name>
    region: <region override>
```

#### Trust model

The local config is read from the current directory. It can set the
output file, the IAM role and the parameter list. Run params2env only
in directories you trust, for example not in an unreviewed checkout.
When the local config sets `file` or `role`, params2env prints a
warning to stderr. It never refuses such a config, because a path
outside the directory can be a valid choice.

#### Config fields by command

| Config Field | `create` | `modify` | `delete` | `read` |
| ------------ | -------- | -------- | -------- | ------ |
| `region` | ✓ | ✓ | ✓ | ✓ |
| `replica` | ✓ | ✓ | ✓ | - |
| `role` | ✓ | ✓ | ✓ | ✓ |
| `kms` | ✓ | - | - | - |
| `format` | - | - | - | ✓ |
| `env_prefix` | - | - | - | ✓ |
| `file` | - | - | - | ✓ |
| `upper` | - | - | - | ✓ |
| `params` | - | - | - | ✓ |

`kms` is only needed for `create` with SecureString.
Modify and delete don't change encryption.

`replica` keeps parameters in sync across regions
during write operations.

`read` fetches from one region only. Use per-param
`region` override for multi-region reads.

#### Example: Simplify commands with config

Without config, creating a SecureString requires many
flags:

```bash
echo "s3cr3t" | params2env create --path /app/secret --type SecureString \
  --region eu-central-1 --replica eu-west-1 \
  --role arn:aws:iam::123456789012:role/my-role --kms alias/my-key
```

With this config file:

```yaml
region: eu-central-1
replica: eu-west-1
role: arn:aws:iam::123456789012:role/my-role
kms: alias/my-key
```

Commands simplify to:

```bash
echo "s3cr3t" | params2env create --path /app/secret --type SecureString
params2env create --path /app/secret --type SecureString  # prompts for value
echo "new-value" | params2env modify --path /app/secret
params2env modify --path /app/secret                      # prompts for value
params2env delete --path /app/secret
```

#### Example: Batch read with config

```yaml
region: eu-central-1
role: arn:aws:iam::123456789012:role/my-role
env_prefix: APP
format: github-env
upper: true
params:
  - name: /app/db_password              # → APP_DB_PASSWORD (auto)
  - name: /app/api_token                # → APP_API_TOKEN (auto)
  - name: /legacy/weird-name.v2
    env: LEGACY_KEY                     # → LEGACY_KEY (override)
  - name: /other/endpoint
    region: us-east-1                   # → APP_ENDPOINT (different region)
```

```bash
params2env read                       # Read all from config (github-env format)
params2env read --file ~/.env         # Write to file (github-env format)
params2env read --format env          # Override to traditional shell format
params2env read --path /custom/param  # Single param (ignores params list)
```

## Build and Test

### Taskfile

The repo uses [Task](https://taskfile.dev). `task` lists all tasks.

```bash
task build      # Build the binary
task test       # Run tests with coverage
task test-race  # Run tests with the race detector
task lint       # Run golangci-lint
task vuln       # Run govulncheck
task check      # Run go vet, test-race, lint and vuln
task clean      # Remove the binary and coverage files
```

### Integration Tests

`tests/integration-tests.sh` tests against real AWS. It creates
no KMS keys and costs nothing extra.

Requirements: AWS credentials, the AWS CLI and `jq`. The run
stops if `~/.params2env.yaml` or `./.params2env.yaml` exists,
because the tests write their own config file.

```bash
export PRIMARY_REGION="eu-central-1"
export SECONDARY_REGION="eu-west-1"

# Optional: test with a customer managed key instead of aws/ssm
export PRIMARY_KEY_ID="mrk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
export REPLICA_KEY_ID="mrk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

./tests/integration-tests.sh
```

Variables:

* `PRIMARY_REGION`, `SECONDARY_REGION`: required.
* `AWS_ACCOUNT_ID`: optional. Read from
  `aws sts get-caller-identity`. If set, it must match the account
  of the credentials, otherwise the run stops.
* `AWS_IAM_PRINCIPAL`: optional. Read from the current identity.
  An assumed-role session ARN is turned into its role ARN. An IAM
  Identity Center role is trusted through the account root with an
  `ArnLike` condition on `aws:PrincipalArn`.
* `PRIMARY_KEY_ID`, `REPLICA_KEY_ID`: optional, set both or none.
  Plain key IDs (UUID or `mrk-...`), not ARNs or aliases. For a
  multi-Region key both have the same value.
* `ASSUME_YES=true`: answer yes to all prompts.

The script creates the IAM role `params2env-test-role`, the
policy `params2env-test-policy` and parameters under
`/params2env-test/` in both Regions. The policy allows SSM only on
`/params2env-test/*` and KMS only on the given keys. Leftovers of
an old run are removed at the start, everything is removed at
the end.

The tasks build the binary and run the script with the defaults
of the maintainer's test account. Values set in the shell win
over the task defaults.

```bash
task integration             # AWS managed key
task integration:custom-key  # customer managed key
task integration:all         # both runs
```

## Source

The primary location is:
[github.com/wombelix/params2env](https://github.com/wombelix/params2env)

Mirrors are available on
[Codeberg](https://codeberg.org/wombelix/params2env) and
[Gitlab](https://gitlab.com/wombelix/params2env).

## Contribute

Pick the platform you prefer and are most comfortable
with. Provide feedback, open an issue or create a
pull / merge request.

## License

Unless otherwise stated: `Apache 2.0`

All files contain license information either as a
`header comment` or a `corresponding .license` file.

[REUSE](https://reuse.software) from the
[FSFE](https://fsfe.org/) is implemented to verify
license and copyright compliance.
