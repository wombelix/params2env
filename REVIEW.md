<!--
SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>

SPDX-License-Identifier: Apache-2.0
-->

# Code and Security Review with Improvement Plan

Full review of this repository, done on 2026-12-15. This file lists every
finding, how it was verified, the recommended fix and the order of work.
Nothing in the code was changed during the review.

## Table of Contents

* [Scope and baseline](#scope-and-baseline)
* [How to read the findings](#how-to-read-the-findings)
* [How to reproduce](#how-to-reproduce)
* [Check results at baseline](#check-results-at-baseline)
* [Findings](#findings)
* [Decisions needed](#decisions-needed)
* [Improvement plan](#improvement-plan)
* [Deferred tasks](#deferred-tasks)
* [Sources](#sources)

## Scope and baseline

* Baseline commit: `0cbe9c8` on branch `review`. All `file:line`
  references are valid for this commit. Use
  `git show 0cbe9c8:<file>` to see the reviewed state.
* Latest release at review time: `v0.6.0` (commit `bb5e9f2`).
* In scope: all tracked files. Go code, tests, GitHub workflows, the
  composite action, the integration script, build config and README.
* Not done: a run against real AWS. See
  [Deferred tasks](#deferred-tasks).
* Tool versions used: go 1.27.4, golangci-lint 2.15.0 (CLI) and 2.16.0
  (hook), govulncheck, shellcheck, actionlint 1.7.12, markdownlint-cli2
  0.24.2, gitleaks 8.30.0, reuse 6.3.0.

## How to read the findings

Each finding has an ID, a severity, an evidence tag and a fix.

Severity:

* High: an attacker or a normal input can cause code execution, secret
  exposure or broken output.
* Medium: wrong behavior, a missing control or a supply chain weakness.
* Low: quality, docs or hardening.

Evidence tags:

* `[run]`: reproduced with the built binary or a tool run.
* `[src]`: confirmed by reading this repo or library source.
* `[doc]`: confirmed in vendor docs. See [Sources](#sources).
* `[open]`: not confirmed yet. Listed in
  [Deferred tasks](#deferred-tasks).

Totals: 62 findings. 3 High, 19 Medium, 40 Low.

## How to reproduce

Static checks, run from the repo root:

```bash
gofmt -l .
go vet ./...
go test -race -cover ./...
golangci-lint run ./...
govulncheck ./...
go list -m -u all
pre-commit run --all-files
```

`pre-commit run --all-files` rewrites Go files (import order). Discard
the changes with `git restore .` if you only want the report.

The `[run]` behavior findings were reproduced without AWS access. The
binary talked to a local fake endpoint. To rebuild this setup:

1. Write a small HTTP server on `127.0.0.1:18089`. It logs every
   request. The log line needs the `X-Amz-Target` header, the JSON
   fields `Name` and `Value`, and the Region from the `Authorization`
   header (third and fourth part when split at `/`).
2. A request without `X-Amz-Target` is an STS call. Answer with status
   403. Its presence in the log shows that a role was assumed.
3. For `AmazonSSM.GetParameter` answer with
   `{"Parameter":{"Name":"...","Type":"String","Value":"..."}}` and
   content type `application/x-amz-json-1.1`. For errors answer with
   status 400 and `{"__type":"ParameterNotFound","message":"x"}` or
   `{"__type":"ThrottlingException","message":"Rate exceeded"}`.
4. For `AmazonSSM.PutParameter` answer with
   `{"Version":1,"Tier":"Standard"}`.
5. Run the binary with this environment, from an empty directory:

```bash
export HOME=/path/to/empty/dir
export AWS_ACCESS_KEY_ID=fake AWS_SECRET_ACCESS_KEY=fake
export AWS_ENDPOINT_URL=http://127.0.0.1:18089
export AWS_EC2_METADATA_DISABLED=true AWS_MAX_ATTEMPTS=1
unset AWS_REGION AWS_DEFAULT_REGION AWS_PROFILE GITHUB_ENV
```

Each `[run]` finding below names the command that shows it.

## Check results at baseline

* `gofmt -l .`: 12 files fail (D1).
* `go vet ./...`: clean.
* `go mod verify`: all modules verified.
* `go test -race -cover ./...`: all pass. Coverage: `cmd` 77.3%,
  `internal/aws` 83.9%, `internal/config` 91.7%, `internal/logger`
  100%, `internal/validation` 100%.
* `golangci-lint run ./...`: 18 issues. 7 errcheck, 8 gosec, 3 gofmt
  (A9, D1, D4).
* `govulncheck ./...`: 4 reachable standard library issues in go 1.27.4,
  1 unreachable issue in `golang.org/x/sys` (E1, E2).
* `pre-commit run --all-files`: `golangci-lint-fmt` fails (D1),
  `actionlint` fails (F9). All other hooks pass, including gitleaks,
  reuse, markdownlint and shellcheck.
* Git history: no credentials. The only pattern match is a fake private
  key header in an old test fixture.

## Findings

### A. Read output and secrets

* **A1** High `[run]` `cmd/read.go:319`. The `env` format prints
  `export NAME=%q`. `%q` is Go quoting. A shell still expands `$(...)`,
  backticks and `$VAR` inside double quotes. The value
  `$(echo INJECTED)` runs when the output goes through `eval` or
  `source`, which the README recommends. Values with `$` get corrupted
  and a newline becomes a literal `\n`. Anyone who can write a
  parameter gets code execution on every reader.
  Show it: `eval "$(params2env read --path /app/inject)"`.
  Fix: quote with POSIX single quotes and replace each `'` with
  `'\''`. Add table-driven tests for `$`, backticks, quotes, backslash,
  newline and non-ASCII text.
* **A2** High `[src]` `[doc]` `cmd/read.go:293`. The `github-env` format
  uses the fixed delimiter `EOF`. A value with a line `EOF` followed by
  `BASH_ENV=/tmp/x` sets extra variables for the rest of the job.
  GitHub blocks only `NODE_OPTIONS`, `GITHUB_*` and `RUNNER_*`.
  Fix: create a random delimiter per value with `crypto/rand`. Return
  an error if a line of the value equals the delimiter.
* **A3** High `[run]` `cmd/read.go:293`. For the value `a\nb` the file
  ends with `bEOF`. The delimiter is never on its own line, so GitHub
  cannot parse the file.
  Show it: `read --path /app/multi --format github-env --file gh.env`.
  Fix: write a newline before the delimiter when the value does not
  end with one. Test values with and without a trailing newline.
* **A4** Medium `[run]` `cmd/read.go:261`. The env name is the last path
  segment. `/app/db-password` gives `export DB-PASSWORD=...`, which
  bash rejects. The README uses this exact path. Names from `--env`,
  `--env-prefix` and the config fields `env` and `env_prefix` reach
  the output unchecked, so a config file can inject shell code or
  extra `GITHUB_ENV` lines.
  Fix: validate the final name against `^[A-Za-z_][A-Za-z0-9_]*$` and
  fail with a clear error. See decision A4 for the mapping of `-` and
  `.`.
* **A5** Medium `[run]` `cmd/read.go:177`. `--format github-env --file x`
  prints `::add-mask::<secret>` to stdout on any machine. Outside
  GitHub Actions this shows the secret in clear text.
  Fix: print mask commands only when `GITHUB_ACTIONS` is `true`.
* **A6** Medium `[run]` `internal/logger/logger.go:30`. Logs and the
  final error go to stdout. A failed read inside `eval $(...)` sets
  the shell variables `time`, `level`, `msg` and `error`.
  Show it: `read --path /app/missing 2>/dev/null` still prints.
  Fix: log to stderr. Also print status lines such as
  `Reading parameter ...` (`cmd/read.go:330`) to stderr.
* **A7** Low `[src]` `cmd/read.go:341`. File output always appends. Old
  values stay in the file and repeat runs add duplicates. Mode 0600 is
  applied only when the file is created.
  Fix: see decision A7.
* **A8** Medium `[src]` `internal/config/config.go:77`. A
  `.params2env.yaml` in the current directory is loaded without any
  check. In an untrusted checkout it controls the role, the parameter
  list and the output file path.
  Fix: see decision A8.
* **A9** Low `[run]` gosec G304 at `cmd/read.go:341` and
  `internal/config/config.go:98`. Both file paths come from the user
  by design.
  Fix: add `//nolint:gosec` with a one line reason.

### B. Read behavior and config handling

* **B1** Medium `[run]` `cmd/read.go:129-150`. Batch read (no `--path`,
  `params` in config) never calls `mergeReadConfig`. Effects:
  config `role` is ignored (no STS call in the log), `--region` is
  ignored (request signed for the config Region), config `file` is
  ignored for `github-env` (exit code 0 and no file), and the status
  line prints an empty Region.
  Fix: resolve flags and config once, in one function, before both
  code paths. Flags win over config. Load the config once per run
  instead of twice.
* **B2** Medium `[run]` `cmd/read.go:204`. The check
  `cfg.Upper != nil && !readUpper` is wrong. Config `upper: false`
  never applies because the flag default is true. `--upper=false`
  loses against config `upper: true`.
  Fix: use `cmd.Flags().Changed("upper")`.
* **B3** Low `[run]` `cmd/read.go:267`. `env: LEGACY_KEY` with
  `env_prefix: APP` gives `APP_LEGACY_KEY`. The README batch example
  says `LEGACY_KEY`.
  Fix: see decision B3.
* **B4** Low `[src]` `internal/config/config.go:22-40`. The fields
  `prefix`, `output` and per-param `output` are parsed, validated and
  documented but never used.
  Fix: see decision B4.
* **B5** Medium `[run]` `cmd/read.go:69`, same in create, modify and
  delete. Only flags are validated in `PreRunE`. Config values are
  merged later and never validated. `region: not_a_region` and
  `role: not-an-arn` were sent to STS.
  Fix: validate the merged values, not the raw flags.
* **B6** Low `[run]` `internal/config/config.go:102`. Unknown YAML keys
  are accepted, so typos have no effect and no error.
  Fix: decode with `yaml.NewDecoder` and `KnownFields(true)`.
  Depends on G8.
* **B7** Low `[run]` `[src]` all four commands. Stray positional
  arguments are accepted (cobra `args.go:30`). This hides flag
  mistakes such as `--upper "false"`.
  Fix: set `Args: cobra.NoArgs`.
* **B8** Low `[run]` `[src]` `cmd/read.go:209`, same in the other
  commands. Only `--region`, config and `AWS_REGION` are used. Flag
  help and README promise `AWS_PROFILE` and the AWS config file.
  `AWS_DEFAULT_REGION` alone fails. The SDK supports all of these
  (`config@v1.29.6/env_config.go:36`).
  Fix: see decision B8.
* **B9** Low `[run]` `internal/logger/logger.go:21`. An unknown
  `--loglevel` falls back to `info` without an error.
  Fix: return an error that lists the valid levels.
* **B10** Low `[run]` `cmd/read.go:252`. The throttle check looks for
  the lowercase text `throttl` in the error string. A real
  `ThrottlingException` does not match. A parameter named
  `/app/throttle` matches on any error.
  Fix: use `errors.As` with `smithy.APIError` and compare
  `ErrorCode()`. Do the same for the `"KMS"` text check at
  `cmd/create.go:253`.

### C. Create, modify and delete

* **C1** Medium `[run]` `cmd/create.go:165`, `cmd/modify.go:138`. Piped
  input is read up to the first newline. `printf 'l1\nl2\n' |
  params2env create ...` stores `l1` and reports success. A piped PEM
  file loses everything after the header line.
  Fix: read all of stdin with `io.ReadAll`, then remove one trailing
  newline.
* **C2** Low `[src]` `[open]` `internal/aws/ssm.go:122`. Create always
  sends `Description`, also when it is empty. With `--overwrite` this
  may clear the stored description.
  Fix: set the field only when a description was given.
* **C3** Low `[src]` `[doc]` `internal/aws/ssm.go:159`. Modify calls
  `GetParameter` with decryption only to test that the parameter
  exists. This needs `kms:Decrypt` and pulls the secret into memory.
  Fix: call it without decryption.
* **C4** Low `[src]` `cmd/create.go:126-134`, same in modify and
  delete. If the replica call fails, the primary Region is already
  changed. The error does not say so.
  Fix: name in the error what succeeded and what failed. No rollback.
* **C5** Medium `[src]` `[doc]` `internal/validation/aws.go:17-19`,
  `cmd/create.go:264`. Three linked problems:
  the ARN patterns accept only the `aws` partition, the KMS ID
  patterns reject multi-Region IDs (`mrk-...`), and alias ARNs are
  rejected. With `--replica`, the code rewrites the Region inside a
  key ARN. That only works for multi-Region keys, which the flag
  validation rejects.
  Fix: see decision C5.
* **C6** Low `[src]` all commands. AWS calls use
  `context.Background()` without timeout or signal handling. Batch
  read creates a new client, and a new AssumeRole call, per parameter.
  Fix: use `signal.NotifyContext` plus a timeout. Create one client
  per Region and reuse it.
* **C7** Low `[src]` `README.md`. Examples pass a SecureString with
  `--value`, which exposes it in shell history and the process list.
  Fix: show stdin first and add a short warning.
* **C8** Low `[src]` `cmd/`. Four copies of `ensure*RegionIsSet` and
  two stdin readers.
  Fix: one shared function each.
* **C9** Low `[src]` `[doc]` `internal/validation/aws.go:25`. A leading
  `/` is required. SSM requires it only for hierarchies, so root-level
  names such as `MyParam` are rejected.
  Fix: see decision C9.

### D. Code hygiene and tests

* **D1** Low `[run]`. 12 files fail `gofmt`. The import order broke in
  commit `6707dde`.
  Fix: `gofmt -w .`.
* **D2** Low `[src]` `cmd/test_common.go`,
  `internal/aws/mock_ssm.go`. Both are not `_test.go` files. The
  release binary links the `testing` package and the mock.
  Fix: rename the first to `common_test.go`. Move the mock to a
  test-only package, for example `internal/aws/awstest`.
* **D3** Low `[src]` `cmd/root.go:42`. `osExit` is unused.
  Fix: remove it.
* **D4** Low `[run]`. golangci-lint reports 7 errcheck issues in tests
  and 5 gosec issues (G306, G301) in
  `internal/config/config_test.go`.
  Fix: check the errors, use `t.Setenv` and `t.TempDir`, use 0600 and
  0750.
* **D5** Low `[src]` `cmd/read_test.go`. No test covers batch read
  with role, Region or file. That is why B1 passed.
  Fix: add the tests together with each fix.
* **D6** Low `[src]` `cmd/test_common.go:93-114`. Test helpers repeat
  the flag definitions of create and modify.
  Fix: see decision D6.
* **D7** Low `[doc]` `.pre-commit-config.yaml`. The `golangci-lint`
  hook runs `golangci-lint run --new-from-rev HEAD --fix`. It checks
  only changed code, so the 18 existing issues pass.
  Fix: run the full `golangci-lint run` in CI (F1). Optional: switch
  the hook to `golangci-lint-full`.

### E. Dependencies and toolchain

* **E1** Medium `[run]`. The `v0.6.0` binaries were built with go
  1.25.6 (`go version -m` on the release binary). Go supports a
  major release until two newer ones exist, so 1.25 is out of
  support. `go.mod` says `go 1.24.0`. govulncheck also reports 4
  reachable standard library issues in go 1.27.4, fixed in 1.27.5:
  GO-2026-7052, GO-2026-7051, GO-2026-7049, GO-2026-7038.
  Fix: set `go 1.27.5` in `go.mod`, build with it in CI (F2), publish
  a new release.
* **E2** Low `[run]`. `golang.org/x/sys` v0.39.0 has GO-2026-5024,
  fixed in v0.44.0. The code does not reach it.
  Fix: update with E3.
* **E3** Low `[run]`. Modules are far behind. aws-sdk-go-v2 v1.36.1
  (latest v1.50.0), service/ssm v1.56.12 (v1.86.0), service/sts
  v1.33.14 (v1.57.0), smithy-go v1.22.2 (v1.31.0), cobra v1.8.1
  (v1.10.2), pflag v1.0.6 (v1.1.0), x/term v0.38.0 (v0.49.0).
  Fix: `go get -u ./... && go mod tidy`, then all checks.
* **E4** Low `[doc]`. No automated updates.
  Fix: add `.github/dependabot.yml` for `gomod` and `github-actions`.
  Dependabot also updates SHA pins and the version comment on the
  same line.
* **E5** Medium `[src]`. The tag `v0.6.0` declares the module path
  `git.sr.ht/~wombelix/params2env`. The README tells users to run
  `go install github.com/wombelix/params2env@latest`. That path does
  not match the tagged module, so the command is expected to fail
  until a release after commit `6707dde` exists. GitHub is the
  primary location of the repo and the module. The sr.ht mirror
  still exists but will be removed within the next months. After
  that, `v0.6.0` has no working `go install` path.
  Fix: publish a new release before the sr.ht mirror is removed.
  Verify `go install` afterwards.

### F. CI, release and the GitHub action

* **F1** Medium `[src]` `.github/workflows/`. No workflow runs tests or
  linters. Only mirror, release and test-install exist.
  Fix: add `ci.yml` on push and pull request with gofmt, `go vet`,
  `golangci-lint run`, `go test -race`, govulncheck, shellcheck and
  actionlint.
* **F2** Medium `[src]` `.github/workflows/release.yml`. The release
  builds without running tests. `go-version: stable` and goreleaser
  `~> v2` float. `contents: write` is set for the whole workflow.
  Fix: run the tests first, use `go-version-file: go.mod`, move the
  permission to the job, set `persist-credentials: false` on
  checkout.
* **F3** Medium `[src]` `[doc]` `action.yml:37`. The input is expanded
  inside the script with `${{ inputs.version }}`. This allows script
  injection by whoever sets the input. The value is not validated.
  Fix: pass it through `env:` and accept only `latest` or
  `^[0-9]+\.[0-9]+\.[0-9]+$`.
* **F4** Medium `[src]` `[doc]`
  `.github/workflows/test-install.yml:17-20`. The matrix value `arch`
  is never used. Both jobs run on `ubuntu-latest`, so ARM64 is not
  tested.
  Fix: use a matrix of runners, `ubuntu-latest` and
  `ubuntu-24.04-arm`.
* **F5** Medium `[src]` `[doc]` all workflows. Actions are pinned to
  tags (`checkout@v4`, `setup-go@v5`, `goreleaser-action@v6`).
  `mirror.yml:13` calls a reusable workflow at `@main` with
  `id-token: write`. The current majors are v7 for all three actions.
  Fix: update to the current majors and pin each to a full commit SHA
  with the version as a comment.
* **F6** Low `[doc]` `action.yml:50-59`. The archive is verified
  against a checksum file from the same release. That detects
  corruption, but a replaced release passes.
  Fix: see decision F6.
* **F7** Low `[doc]` `action.yml:40`,
  `.github/workflows/test-install.yml:32`. `gh release list --limit 1`
  can return a draft or prerelease.
  Fix: use `gh release view --repo ... --json tagName`. Without a tag
  it returns the latest full release.
* **F8** Low `[doc]` `Taskfile.yml:33-37`. The comment mentions sr.ht.
  `git push -o skip-ci` is not a GitHub mechanism.
  Fix: remove both. Add `lint`, `fmt` and `vuln` tasks.
* **F9** Low `[run]` `.github/workflows/test-install.yml:31`.
  actionlint reports SC1007 (`GH_PAGER= gh`) and SC2086 twice
  (unquoted `$GITHUB_ENV`).
  Fix: write `GH_PAGER=''` or drop it, and quote `"$GITHUB_ENV"`.

### G. Integration script

All in `tests/integration-tests.sh`.

* **G1** Medium `[src]` lines 450 and 618. `setup_kms_keys` and
  `create_kms_keys` are called but not defined. Answering yes to key
  creation aborts the script.
  Fix: write one function that creates both keys and sets
  `KMS_KEYS_CREATED=true`, or remove the option.
* **G2** Medium `[src]` lines 773, 883, 891. `USE_CUSTOM_KMS` holds
  `true` or `false`, but the tests match `^[Yy]$`. The custom key
  tests and their cleanup never run.
  Fix: compare with `true`.
* **G3** Low `[src]` line 156. `cleanup_kms` is called without its
  Region argument.
  Fix: call it once per Region.
* **G4** Low `[src]`. Five functions are unused: `check_var`,
  `prompt_yes_no`, `check_existing_kms_keys`, `get_kms_config`,
  `validate_iam_principal`.
  Fix: remove them.
* **G5** Low `[src]` line 776. `PRIMARY_KEY_ID` and `REPLICA_KEY_ID`
  reach `eval` without validation.
  Fix: validate both against the KMS ID pattern at start.
* **G6** Low `[src]` lines 352 and 507. The test policy allows KMS
  actions on every customer managed KMS key in the account. For SSO
  roles the trust policy falls back to the account root.
  Fix: limit the statement to the two test keys and `alias/aws/ssm`.
  Document the root fallback.
* **G7** Medium `[src]`. Read tests check only the exit code. Wrong
  output passes.
  Fix: compare the output with the expected value. Add values with
  `$`, backticks, quotes and newlines, for both formats.
* **G8** Low `[src]` lines 701-713. The config template contains
  `tags:` keys that the tool does not know.
  Fix: remove them. Needed before B6.

### H. README

* **H1** Low `[src]`. `make build` and `make tests` are documented.
  The repo has a Taskfile with `build`, `test` and `clean`.
* **H2** Low `[run]`. The read example is wrong in three places.
  `--file "~/.my-secret"` in quotes creates a directory named `~`.
  `--upper "false"` does not set the flag, bool flags need
  `--upper=false` (pflag `bool.go:56`). The result is `MY__SECRET`,
  the README shows `my_secret`.
* **H3** Low `[src]`. Log levels `fatal` and `panic` do not exist.
* **H4** Low `[src]`. Action examples pin `@v0.5.0`.
* **H5** Low `[src]`. The Region text and the `env` override text must
  follow decisions B8 and B3.

Fix for all: correct the text in one docs step after the code fixes.

## Decisions needed

Each row needs a yes or a different choice before its step starts.

| ID | Question | Recommendation |
| -- | -------- | -------------- |
| A4 | Map `-` and `.` in derived env names to `_`, or fail? | Map, then validate. Explicit names are only validated. |
| A7 | Append or overwrite `--file` output? | Overwrite for `env`. Keep append for `github-env`. |
| A8 | Warn or refuse when a local config sets `file` or `role`? | Document the trust model only. |
| B3 | Does `env_prefix` apply to an explicit `env` name? | No. An explicit name is final. Fix the CLI example. |
| B4 | Remove or implement `prefix`, `output`? | Remove. |
| B8 | Use the AWS SDK default Region chain? | Yes, when no flag and no config Region is set. |
| C5 | Which KMS identifiers to accept? | All partitions, `mrk-` IDs, alias ARNs. Rewrite the Region only for `mrk-` ARNs, else fail early with a hint. |
| C9 | Allow root-level parameter names? | Yes. |
| D6 | Refactor flag setup to remove test duplicates? | No, leave it. |
| E1 | Go version in `go.mod`? | `go 1.27.5`, CI reads it from `go.mod`. |
| F6 | Add build attestations? | Yes. Free for public repos. Keep the checksum file name. |

Notes on F6: GoReleaser documents `actions/attest@v4` with
`subject-checksums` after the release step. It needs the permissions
`id-token: write` and `attestations: write`. The action then runs
`gh attestation verify <archive> -R wombelix/params2env`. Do not rename
the checksum file. Older action versions download it by its current
name.

## Improvement plan

Rules for every step:

* One step has one purpose and changes as few files as possible.
* Code changes use TDD: failing test first, then the minimal fix.
  Go tests are table-driven.
* After each step run: `gofmt -l .`, `go vet ./...`,
  `golangci-lint run ./...`, `go test -race ./...`. A step is done
  when it adds no new failure.
* Workflow and action changes can only be proven on GitHub. See
  [Deferred tasks](#deferred-tasks).

### Phase 1: baseline

1. D1: format all Go files.
2. D3, D4, A9: clean the remaining lint findings.
3. D2: move test helpers out of the release binary.
4. F1, F9, D7: add the CI workflow and fix the actionlint findings.

### Phase 2: output security

1. A1: shell quoting for the `env` format.
2. A2, A3: delimiter handling for the `github-env` format.
3. A4: env name mapping and validation.
4. A6: logs and status lines to stderr.
5. A5: mask commands only inside GitHub Actions.
6. A7: file write mode.

### Phase 3: config and behavior

1. B1, D5: one merge path for single and batch read.
2. B2: `upper` precedence.
3. B3, B4: prefix rule and unused fields.
4. B5: validate merged values in all four commands.
5. B8, C8: Region resolution, shared helper.
6. G8, then B6: strict YAML keys.
7. B7, B9: reject stray arguments and unknown log levels.
8. B10: error code checks.

### Phase 4: write commands

1. C1: read all of stdin.
2. C2, C3: description handling and existence check.
3. C5, C9: KMS and name validation.
4. C4: clearer replica errors.
5. C6: context, timeout and client reuse.

### Phase 5: toolchain and supply chain

1. E1: Go version in `go.mod`.
2. E2, E3: module updates.
3. F2, F5: release workflow hardening and SHA pins.
4. F3, F7: action input handling and latest release lookup.
5. F4: ARM64 test runner.
6. F6: attestations in release and action.
7. E4: Dependabot.
8. F8: Taskfile cleanup.

### Phase 6: integration script and docs

1. G1, G2, G3: KMS path of the script.
2. G4, G5, G6: cleanup, validation and policy scope.
3. G7: value checks in the script.
4. H1 to H5, C7, A8: README.
5. Publish a release (fixes E5), then work through the deferred tasks.

## Deferred tasks

These could not be done in the review environment.

1. **Real AWS run.** Run `tests/integration-tests.sh` after phase 6
   step 3. It needs AWS credentials, two Regions and the variables
   named in the README. It must also answer:
   * C2: does an empty `Description` on overwrite clear the stored
     one? AWS docs do not say.
   * Does modify keep the SecureString type and its KMS key ID when
     neither is sent? AWS docs do not say.
   * A1 to A3: do values with `$`, backticks, quotes and newlines
     survive create, read, `eval` and a `GITHUB_ENV` file unchanged?
2. **GitHub run of the workflows.** After phase 5, check on GitHub
   that CI passes, the ARM64 job runs on an ARM runner, the action
   rejects a bad `version` input, and `gh attestation verify` passes
   for a release archive.
3. **E5 check.** After the next release, run
   `go install github.com/wombelix/params2env@latest` on a clean
   machine.
4. **Workflow lockfiles.** GitHub documents a lockfile
   (`.github/workflows/actions.lock`, `gh actions-lock`) as stronger
   than SHA pins. Its release status was not stated. Evaluate it
   after F5.

## Sources

Library source, in the Go module cache (`go env GOMODCACHE`):

* pflag v1.0.6: `bool.go:56`, `flag.go:994` (bool flags take no
  separate value).
* cobra v1.8.1: `args.go:30` (subcommands accept any arguments),
  `command.go:954` (persistent hooks).
* aws-sdk-go-v2 config v1.29.6: `env_config.go:36`
  (`AWS_DEFAULT_REGION`).
* aws-sdk-go-v2 v1.36.1: `aws/retry/standard.go:60` (throttle error
  codes).

Vendor docs, read on 2026-12-15:

* GitHub workflow commands, multiline strings and masking:
  <https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands>
* GitHub secure use, SHA pins and script injection:
  <https://docs.github.com/en/actions/reference/security/secure-use>
* GitHub-hosted runners, ARM labels:
  <https://docs.github.com/en/actions/reference/runners/github-hosted-runners>
* Skipping workflow runs:
  <https://docs.github.com/en/actions/how-tos/manage-workflow-runs/skip-workflow-runs>
* Latest release definition:
  <https://docs.github.com/en/rest/releases/releases>
* gh CLI: <https://cli.github.com/manual/gh_release_list>,
  <https://cli.github.com/manual/gh_release_view>
* Attestations: <https://github.com/actions/attest>,
  <https://goreleaser.com/customization/attestations/>
* golangci-lint hooks:
  <https://raw.githubusercontent.com/golangci/golangci-lint/v2.16.0/.pre-commit-hooks.yaml>
* SSM PutParameter:
  <https://docs.aws.amazon.com/systems-manager/latest/APIReference/API_PutParameter.html>
* SSM common errors:
  <https://docs.aws.amazon.com/systems-manager/latest/APIReference/CommonErrors.html>
* KMS identifiers:
  <https://docs.aws.amazon.com/kms/latest/developerguide/concepts.html>
* KMS multi-Region keys:
  <https://docs.aws.amazon.com/kms/latest/developerguide/multi-region-keys-overview.html>
* ARN partitions:
  <https://docs.aws.amazon.com/IAM/latest/UserGuide/reference-arns.html>
* Go release policy: <https://go.dev/doc/devel/release>
