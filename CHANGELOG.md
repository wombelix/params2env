## v1.0.0 (2026-12-18)

### BREAKING CHANGE

- create with `--replica` and a KMS alias ARN uses the alias ARN of the replica Region.
- create with `--replica` and a single-Region KMS key ID or ARN fails before any write.
- create and modify read all of piped stdin, not only the first line. One trailing newline is removed.
- Positional arguments and unknown `--loglevel` values are an error.
- Unknown keys in a config file are an error.
- The config keys `prefix` and `output` and the per-param `output` key are removed.
- `--env` and the config `env` name no longer get the env prefix.
- Batch read now uses the config `role` and `file` and the `--region` flag.
- `--file` with the env format overwrites the file instead of appending to it.
- The github-env format prints `::add-mask::` commands only when `GITHUB_ACTIONS` is `true`.
- Logs and status lines go to stderr instead of stdout.
- Derived names replace `-` and `.` with `_`, for example `DB-PASSWORD` becomes `DB_PASSWORD`. A name that is no valid shell variable name is an error.
- The env format quotes values in single quotes instead of double quotes.
- Building from source needs Go 1.27.5 or later.

### Feat

- **config**: warn when local config sets file or role

### Fix

- **action**: expect the first build attestation in release 1.0.0
- **create**: use the replica Region in a KMS alias ARN with --replica
- **action**: verify build attestation for releases from 0.7.0
- **action**: pass version via env, validate it and resolve latest full release
- **cmd**: cancel AWS calls on signal or timeout and reuse clients per Region
- **cmd**: name the changed primary Region when the replica fails
- **validation**: accept eusc, multi-Region keys and flat names
- **aws**: skip empty description and decryption in write calls
- **cmd**: read all of piped stdin in create and modify
- **cmd**: match AWS error codes for throttle and KMS hints
- **cmd**: reject stray arguments and unknown log levels
- **config**: reject unknown keys in config files
- **cmd**: validate merged config values in all commands
- **read**: apply env prefix only to names derived from the path
- **read**: let explicit upper flag win over config
- **read**: merge config before batch and single read
- **read**: overwrite env output file instead of appending
- **read**: print mask commands only inside GitHub Actions
- **read**: write logs and status lines to stderr
- **read**: map and validate environment variable names
- **read**: use random delimiter for multi-line github-env values
- **read**: quote env output with POSIX single quotes
- **action**: Missing GH_TOKEN env var, required by gh cli

### Refactor

- **lint**: fix gocognit and nestif in tests
- **lint**: fix nestif in LoadConfig
- **lint**: fix modernize issues
- **lint**: fix govet shadow and gocognit in runCreate
- **lint**: fix gocritic exitAfterDefer in main
- **lint**: fix revive and perfsprint issues
- **lint**: split inline error checks for noinlineerr
- **test**: split read and create tests to reduce file length
- **cmd**: share region and stdin helpers across commands
- **config**: remove unused prefix and output fields
- **cmd**: register flags in one function per command
- **test**: move test helpers and SSM mock out of the release binary
- **cmd**: remove unused osExit and document intended G304 file paths
- replace 'git.sr.ht/~wombelix' references with 'github.com/wombelix'

## v0.6.0 (2026-01-18)

### Feat

- **action**: Add resuable GHA to install params2env as a workflow step

## v0.5.0 (2026-01-17)

### Feat

- **read**: Support multi-line values for env and github-env

### Fix

- **read**: Additional new line after GITHUB_ENV multi-line value
- **read**: Per line add-mask output inclusive test coverage

## v0.4.1 (2026-01-14)

### Fix

- **read**: wrong precedence of config over cli arg
- **modify**: Read values as Password without echo to shell

## v0.4.0 (2026-01-11)

### Feat

- new --format flag and github-env support

## v0.3.0 (2026-01-01)

### Feat

- stdin and interactive input for create/modify

## v0.2.0 (2025-12-30)

### Feat

- shell completion added

### Fix

- validate inputs, prevent modify from creating params

## v0.1.5 (2025-08-07)

### Fix

- remove duplicate setupModifyFlags function
- improve error handling in getParameterValue
- require KMS key for SecureString parameters
- add same region validation for replica operations
- consistent error handling for replica deletion
- validate KMS ARN parsing to prevent wrong key usage
- implement fail-fast for invalid YAML configuration
- use JSON output for reliable parameter parsing

### Refactor

- reduce test code duplication
- remove redundant conditional checks

## v0.1.4 (2025-08-05)

### Fix

- Add suppression comments for false positive security warnings
- security vulnerabilities and code quality issues

## v0.1.3 (2025-08-05)

### Fix

- **goreleaser**: adjust main path to find compiled params2env

## v0.1.2 (2025-08-05)

### Fix

- **gha**: bump goreleaser action to support v2 config

## v0.1.1 (2025-08-05)

### Fix

- update .goreleaser.yaml to v2 format

## v0.1.0 (2025-08-05)

### Feat

- add GitHub Actions automated release workflow
- complete command validation and refactoring documentation
- add AWS resource validation package
- Add version, commit, and build date to version output
- First working params2env version

### Fix

- improve error handling in SSM parameter operations
- improve error handling in read command validation
- improve error handling in test cleanup
- prevent nil pointer dereference in config merging
- prevent path traversal and log injection in config loading
- improve code readability in delete_test.go
- prevent log injection in config loading (CWE-117)
- prevent path traversal in config loading (CWE-22,23)
- improve error handling across command modules
- **config**: prevent log injection in loadFile errors
- **config**: prevent log injection in validation errors
- **config**: prevent path traversal in home config loading
- **test**: secure file permissions for test config files
- **read**: secure file permissions for parameter output
- **ci**: prevent script injection in release workflow
- **config**: prevent log injection in config loading
- unit test issue in cmd/read.go
- readability and maintainability issues in the delete_test.go file
- resolve test failures and improve test reliability

### Refactor

- simplify KMS ARN construction in getReplicaKMSKeyID
- extract common test setup logic in config_test.go for better maintainability
- use more descriptive variable name for overwrite flag in ModifyParameter
- simplify prefix logic in formatEnvName for better readability
- extract common test setup logic in read_test.go for better maintainability
- extract common test logic in modify_test.go for better maintainability
- **validation**: simplify ValidateKMSKey function
- **config**: simplify mergeConfig function
- **test**: simplify mock SSM client tests
- **test**: split TestExecute into focused test functions
- **test**: extract duplicate flag setup in modify tests
- **test**: simplify runDeleteTest function signature
- **create**: improve readability of getReplicaKMSKeyID function
- **cmd**: improve read command documentation and organization
- **cmd**: improve modify command documentation and error handling
- **cmd**: improve delete command documentation and error handling
- **cmd**: improve create command documentation and organization
- **aws**: improve error handling and test coverage
- **config**: enhance configuration package with validation and documentation

### Perf

- avoid string allocation in logger level parsing
