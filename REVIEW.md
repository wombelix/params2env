<!--
SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>

SPDX-License-Identifier: Apache-2.0
-->

# Code and Security Review with Improvement Plan

Full review of this repository, done on 2026-12-15. This file lists every
finding, how it was verified, the recommended fix, the decisions taken and
the order of work. Nothing in the code was changed during the review.

## Table of Contents

* [Scope and baseline](#scope-and-baseline)
* [How to read the findings](#how-to-read-the-findings)
* [How to reproduce](#how-to-reproduce)
* [Check results at baseline](#check-results-at-baseline)
* [Findings](#findings)
* [Decisions](#decisions)
* [Breaking changes for users](#breaking-changes-for-users)
* [Improvement plan](#improvement-plan)
* [Status](#status)
* [Deferred tasks](#deferred-tasks)
* [Sources](#sources)

## Scope and baseline

* Baseline commit: `0cbe9c8` on branch `review`. All `file:line`
  references for this repo are valid for this commit. Use
  `git show 0cbe9c8:<file>` to see the reviewed state.
* Latest release at review time: `v0.6.0` (commit `bb5e9f2`).
* In scope: all tracked files. Go code, tests, GitHub workflows, the
  composite action, the integration script, build config and README.
* Two related repos were read as well, because they use this tool or
  define its defaults. They got a read-through and shellcheck, not a
  full review:
  * `wombelix/build-helper-scripts` at commit `7ea23bf` (sections X).
  * `wombelix/tpl` at commit `9d37aa3` (section T).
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
* `[src]`: confirmed by reading repo or library source.
* `[doc]`: confirmed in vendor docs. See [Sources](#sources).
* `[open]`: not confirmed yet. Listed in
  [Deferred tasks](#deferred-tasks).

Totals: 83 findings. 3 High, 25 Medium, 55 Low. 66 are in this repo,
12 in `build-helper-scripts`, 5 in `tpl`.

## How to reproduce

Static checks, run from the repo root:

```bash
gofmt -l .
go vet ./...
go test -race -cover ./...
golangci-lint run ./...
golangci-lint run -c ../tpl/.golangci.yml ./...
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
* `golangci-lint run ./...` with this repo's config: 18 issues shown.
  The default config hides repeats. The real counts are 12 errcheck
  and 15 gosec (A9, D1, D4).
* `golangci-lint run` with the `tpl` config: 322 issues (D8).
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
  A live consumer depends on the second case: the mirror workflow in
  `build-helper-scripts` reads a multi-line SSH key this way. It works
  today only because the stored value ends with a newline.
* **A4** Medium `[run]` `cmd/read.go:261`. The env name is the last path
  segment. `/app/db-password` gives `export DB-PASSWORD=...`, which
  bash rejects. The README uses this exact path. Names from `--env`,
  `--env-prefix` and the config fields `env` and `env_prefix` reach
  the output unchecked, so a config file can inject shell code or
  extra `GITHUB_ENV` lines.
  Fix (decided): in derived names replace `-` and `.` with `_`. Then
  validate every final name against `^[A-Za-z_][A-Za-z0-9_]*$` and
  fail with a clear error. Explicit names are validated, not changed.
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
  Fix (decided): overwrite the file for the `env` format. Keep append
  for `github-env`, because `GITHUB_ENV` is shared by all steps.
* **A8** Medium `[src]` `internal/config/config.go:77`. A
  `.params2env.yaml` in the current directory is loaded without any
  check. In an untrusted checkout it controls the role, the parameter
  list and the output file path.
  Fix (decided): print one line to stderr when the local config sets
  `file` or `role`. Add a README section on the trust model. Never
  refuse, a path outside the directory can be a valid choice.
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
  `env_prefix: APP` gives `APP_LEGACY_KEY`. The README contradicts
  itself: the batch example says `LEGACY_KEY`, the CLI example
  expects the prefix.
  Fix (decided): an explicit name is final. The prefix applies only
  to names derived from the path.
* **B4** Low `[src]` `internal/config/config.go:22-40`. The fields
  `prefix`, `output` and per-param `output` are parsed, validated and
  documented but never used. They come from the first design draft
  (`docs/DESIGN.md` in commit `69b7e26`), where `--output` selected
  between stdout and file. No commit ever read `prefix`.
  Fix (decided): remove all three, with their validation and docs.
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
  commands. Only `--region`, config and `AWS_REGION` are used. The
  flag help says "default: from AWS config or environment" and the
  README names `AWS_PROFILE`. `AWS_DEFAULT_REGION` alone fails.
  Fix (decided): keep the behavior. An explicit Region is wanted.
  Correct the help text of all four commands and the README.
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
* **C5** Medium `[src]` `[doc]` `internal/validation/aws.go:17-20`,
  `cmd/create.go:264`. Linked problems:
  the ARN patterns for KMS and roles accept only the `aws` partition,
  the KMS ID patterns reject multi-Region IDs (`mrk-...`), and alias
  ARNs are rejected. With `--replica`, the code rewrites the Region
  inside a KMS ARN. That only works for multi-Region IDs, which the
  flag validation rejects. So `--kms <ARN> --replica <region>` fails
  after the primary Region was already written.
  Fix (decided):
  * Accept the partitions `aws` and `aws-eusc`. Leave out `aws-cn`
    and `aws-us-gov` until someone needs them.
  * Accept `mrk-` IDs, ARNs with `mrk-` IDs and alias ARNs.
  * With `--replica`: an alias is used unchanged, a `mrk-` ARN gets
    the replica Region. A single-Region ID or ARN fails before any
    write, with a hint to use an alias or a multi-Region ID.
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
  `/` is required. SSM requires it only for hierarchies, so flat names
  such as `MyParam` are rejected by `--path`. Names in the config
  `params` list are not validated, so batch read accepts them today.
  Fix (decided): allow flat names in all commands.
* **C10** Medium `[src]` `[doc]` `internal/validation/aws.go:16`. The
  Region pattern `^[a-z]{2}(-[a-z]+)+-\d$` rejects `eusc-de-east-1`,
  the Region of the AWS European Sovereign Cloud. Its prefix has four
  letters. The pinned SDK v1.36.1 also has no `aws-eusc` partition.
  The integration script uses a two-letter pattern as well (lines 32
  and 39).
  Fix: widen the pattern to `^[a-z]{2,4}(-[a-z]+)+-\d$` in code and
  script. Needs E3 first.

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
* **D4** Low `[run]`. golangci-lint reports 12 errcheck and 15 gosec
  issues, most of them in tests (G306, G301 in
  `internal/config/config_test.go`).
  Fix: check the errors, use `t.Setenv` and `t.TempDir`, use 0600 and
  0750.
* **D5** Low `[src]` `cmd/read_test.go`. No test covers batch read
  with role, Region or file. That is why B1 passed.
  Fix: add the tests together with each fix.
* **D6** Low `[src]` `cmd/test_common.go:93-114`,
  `cmd/read_test.go:78`. Tests call `ResetFlags()` and register the
  flags again by hand. The copies can drift from production code.
  The modify copy already lacks the required mark on `--path`.
  Fix (decided): one function per command, for example
  `registerCreateFlags()`, called from `init()` and from the tests.
* **D7** Low `[doc]` `[run]` `.pre-commit-config.yaml`. The
  `golangci-lint` hook runs `golangci-lint run --new-from-rev HEAD
  --fix`. It compares against `HEAD`. In CI that is the commit under
  test, so nothing is reported.
  Fix (decided): use the hook `golangci-lint-full` with
  `args: [--new-from-merge-base=origin/main]`. It then reports issues
  on lines changed since the branch left `main`, locally and in a
  pull request. Tested: `origin/main` is accepted. An unknown ref
  makes the tool report all issues, without an error. Note from the
  golangci-lint FAQ: "If an issue is not reported as the same line as
  the changes then the issue will be skipped."
* **D8** Medium `[run]` `.golangci.yml`. The config here enables only
  `gosec` on top of the defaults. The `tpl` config enables about 55
  linters and removes the caps that hide repeats. It never reached
  this repo. Run against this repo it reports 322 issues: revive 90,
  noinlineerr 68, depguard 51, perfsprint 32, usetesting 19, gosec 15,
  errcheck 12, thelper 11, gofmt 7, gocognit 6, govet 6, nestif 4,
  modernize 1. The depguard hits are config only: the allow list must
  name this module, `github.com/aws/`, `github.com/spf13/cobra`,
  `golang.org/x/term` and `gopkg.in/yaml.v3`.
  Fix (decided): adopt the `tpl` config with that allow list. With
  D7 only changed lines are checked in a pull request. Phases 2 to
  6 fix old issues only where they rewrite code. Phase 7 cleans the
  rest. D8 is closed when a full `golangci-lint run ./...` reports
  nothing.
* **D9** Low `[doc]` `.markdownlint.yaml:12`. The option
  `ignore_code_blocks` belongs to the older Ruby tool. markdownlint
  (used by markdownlint-cli2) does not know it, so code blocks are
  length-checked. `tpl` already has the right option.
  Fix: replace it with `code_blocks: false`.
* **D10** Low `[src]` `cmd/read_test.go`, `cmd/create_test.go`.
  Found in step 7.1. The files have about 1300 and 660 lines, above
  the 500 line limit for code files.
  Fix (decided): split it by concern into files of at most 300 lines
  of code. Move code only, no change in behavior.

### E. Dependencies and toolchain

* **E1** Medium `[run]`. The `v0.6.0` binaries were built with go
  1.25.6 (`go version -m` on the release binary). Go supports a
  major release until two newer ones exist, so 1.25 is out of
  support. `go.mod` says `go 1.24.0`. govulncheck also reports 4
  reachable standard library issues in go 1.27.4, fixed in 1.27.5:
  GO-2026-7052, GO-2026-7051, GO-2026-7049, GO-2026-7038.
  Fix (decided): set `go 1.27.5` in `go.mod`, build with it in CI
  (F2), publish a new release.
* **E2** Low `[run]`. `golang.org/x/sys` v0.39.0 has GO-2026-5024,
  fixed in v0.44.0. The code does not reach it.
  Fix: update with E3.
* **E3** Low `[run]`. Modules are far behind. aws-sdk-go-v2 v1.36.1
  (latest v1.50.0), service/ssm v1.56.12 (v1.86.0), service/sts
  v1.33.14 (v1.57.0), smithy-go v1.22.2 (v1.31.0), cobra v1.8.1
  (v1.10.2), pflag v1.0.6 (v1.1.0), x/term v0.38.0 (v0.49.0).
  Fix: `go get -u ./... && go mod tidy`, then all checks.
* **E4** Low `[doc]`. No automated updates.
  Fix (decided): Renovate, as already used in `wombelix/k8s-mgmt`.
  One tool then covers Go modules, GitHub Actions and pre-commit
  hooks. Config points from the Renovate docs:
  * `helpers:pinGitHubActionDigests` pins actions to digests. Keep a
    version comment on the same line, bare SHA pins are skipped.
  * The pre-commit manager is off by default. Add `:enablePreCommit`.
  * `go mod tidy` runs only with `postUpdateOptions: ["gomodTidy"]`.
  * The `go` directive is not raised by default. That needs a
    package rule with `rangeStrategy: bump` for the dependency `go`.
  * Enable the `renovate-config-validator` hook from
    `renovatebot/pre-commit-hooks`. It is commented out in `tpl`.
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
  Fix (decided): add `ci.yml` for pull requests only. Checks on
  `main` stay a local duty. Two jobs:
  * `test`: `go vet`, `go test -race` with a cover profile,
    govulncheck. It writes the total from `go tool cover -func` to
    the job summary. There is no coverage threshold.
  * `pre-commit`: checkout with `fetch-depth: 0`, set up Go from
    `go.mod`, then the action
    `wombelix/build-helper-scripts/.github/actions/pre-commit@main`.
    It runs the hooks on the files the pull request changes. That
    covers gofmt, golangci-lint (D7), shellcheck, actionlint,
    markdownlint, reuse and gitleaks.
  A failing job is the signal. Nothing is pushed to the branch.
  pre-commit.ci was checked and rejected: it has no Docker hooks and
  no network when hooks run, which breaks golangci-lint.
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
* **F5** Medium `[src]` `[doc]` all workflows. Third-party actions are
  pinned to tags (`checkout@v4`, `setup-go@v5`,
  `goreleaser-action@v6`). The current majors are v7 for all three.
  Fix (decided): update to the current majors and pin each
  third-party action to a full commit SHA with the version as a
  comment. Own repos (`wombelix/...@main`) stay on `main` for now.
* **F6** Low `[doc]` `action.yml:50-59`. The archive is verified
  against a checksum file from the same release. That detects
  corruption, but a replaced release passes.
  Fix (decided): add build attestations. They are free for public
  repos. In `release.yml` add `actions/attest@v4` with
  `subject-checksums` after goreleaser, with the permissions
  `id-token: write` and `attestations: write`. In `action.yml` run
  `gh attestation verify <archive> -R wombelix/params2env`. Do not
  rename the checksum file, older action versions download it by
  its current name.
* **F7** Low `[doc]` `action.yml:40`,
  `.github/workflows/test-install.yml:32`. `gh release list --limit 1`
  can return a draft or prerelease.
  Fix: use `gh release view --repo ... --json tagName`. Without a tag
  it returns the latest full release.
* **F8** Low `[doc]` `Taskfile.yml:33-37`. The comment mentions sr.ht.
  `git push -o skip-ci` is not a GitHub mechanism.
  Fix: remove both. Add the tasks `test-race`, `lint` and `check`,
  plus `vuln`.
* **F9** Low `[run]` `.github/workflows/test-install.yml:31`.
  actionlint reports SC1007 (`GH_PAGER= gh`) and SC2086 twice
  (unquoted `$GITHUB_ENV`).
  Fix: write `GH_PAGER=''` or drop it, and quote `"$GITHUB_ENV"`.
* **F10** Medium `[src]`. `action.yml` is used from `main` by other
  repos (X4), and `test-install.yml` runs only after a release. A
  broken change to the action reaches every consumer before any test
  runs.
  Fix: also run `test-install.yml` on pull requests that change
  `action.yml`, with the action taken from the pull request branch.
  The consumers move from `main` to a release tag later (X4).

### G. Integration script

All in `tests/integration-tests.sh`. The script is a local developer
tool. It is not part of CI, by decision. It was only ever used with
existing keys or AWS default keys.

* **G1** Medium `[src]` lines 450 and 618. `setup_kms_keys` and
  `create_kms_keys` are called but not defined. Answering yes to key
  creation aborts the script.
  Fix (decided): remove the option to create keys. Support AWS
  default keys and existing keys (`PRIMARY_KEY_ID`,
  `REPLICA_KEY_ID`) only. Remove `KMS_KEYS_CREATED`, `cleanup_kms`
  and the cost warnings with it.
* **G2** Medium `[src]` lines 773, 883, 891. `USE_CUSTOM_KMS` holds
  `true` or `false`, but the tests match `^[Yy]$`. The tests with
  existing keys and their cleanup never ran. The test at line 776
  also builds a key ARN and uses `--replica`. With single-Region
  keys that cannot pass (C5).
  Fix: compare with `true`. Use separate create commands per Region
  for single-Region keys, or require multi-Region keys.
* **G3** Low `[src]` line 156. `cleanup_kms` is called without its
  Region argument.
  Fix: removed together with G1.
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
  Fix: limit the statement to the given keys and `alias/aws/ssm`.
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
  the README shows `my_secret`. After B3 the result is `SECRET`.
* **H3** Low `[src]`. Log levels `fatal` and `panic` do not exist.
* **H4** Low `[src]`. Action examples pin `@v0.5.0`.
* **H5** Low `[src]`. The Region text must follow B8: name `--region`,
  the config file and `AWS_REGION` only. The config reference must
  lose `prefix` and `output` (B4) and state the prefix rule (B3).

Fix for all: correct the text in one docs step after the code fixes.

### X. Repo build-helper-scripts

Paths are relative to `wombelix/build-helper-scripts` at `7ea23bf`.

* **X1** Medium `[src]`
  `.github/actions/load-ssm-secrets/action.yml:43`. The action runs
  `params2env read` without `--format`. The default format is `env`,
  which prints `export NAME="value"` to the job log, unmasked. The
  secrets stay hidden only if the calling repo's `.params2env.yaml`
  sets `format: github-env`. This is High for any caller without
  that line.
  Fix: first take a closer look at how the action calls params2env
  and how the calling repos are configured. Candidate fix: run
  `params2env read --format github-env`.
* **X2** Medium `[src]` `.github/actions/sftp-deploy/action.yml:51`.
  `set sftp:auto-confirm yes` accepts any SSH host key. The login
  uses a password, so a machine in the path can capture it.
  Fix: add an input with the expected host key, write it to a
  `known_hosts` file and remove the auto-confirm.
  Status: known. Handled separately, not part of this plan.
* **X3** Medium `[src]` `.github/workflows/mirror.yml:18-21`.
  `mirror_sourcehut` defaults to `true`. `git_mirror_many` returns 1
  when one remote fails. Once the sr.ht repos are removed, every
  mirror run in every repo fails.
  Fix: set the default to `false` before the removal. Then remove
  the input, the sr.ht host keys (`_global.sh:63-73`) and the remote
  (`mirror.yml:97-99`).
  Status: known. Handled separately, not part of this plan.
* **X4** Low `[src]` `mirror.yml:66`, `load-ssm-secrets/action.yml:39`.
  Both use `wombelix/params2env@main`, which installs the latest
  release. Any change or release reaches all repos at once. This
  was accepted while things moved fast.
  Fix (decided, later): `main` stays until the items of this review
  are done, because it speeds things up. Then pin to a release tag
  with its commit hash. Third-party actions here
  (`actions/checkout@v7`, `aws-actions/configure-aws-credentials@v6`)
  get SHA pins as in F5.
  Added in 8.7a: the tag pin alone still installs the latest
  release, because `version` defaults to `latest`
  (params2env `action.yml:38`). Each use also sets `version:` to the same
  release. git-repo-mgmt `opentofu.yml:52` uses
  `wombelix/params2env@main` as well and gets the same pin.
* **X5** Low `[src]` `mirror.yml:71`, `89-98`. `${{ inputs.* }}` and
  `${{ github.event.repository.name }}` are expanded inside `run`
  scripts. Same pattern as F3. The inputs come from your own
  workflows, so the risk is low.
  Fix: pass them through `env:`.
* **X6** Low `[src]` `mirror.yml:78`. The SSH key file is created
  with default permissions and restricted afterwards. The SSH key
  also stays in `GITHUB_ENV` for all later steps.
  Fix: set `umask 077` before writing the file.
* **X7** Low `[src]` `.github/actions/pre-commit/action.yml`. On any
  event other than `pull_request` the base and head values are
  empty and pre-commit fails with an unclear error. `pipx install
  pre-commit` takes whatever version is current.
  Fix: fail early with a clear message when the event is not a pull
  request. Pin the pre-commit version.
* **X8** Low `[src]` `git-mirror.sh:75-77`. The error message spans
  three lines without line continuation, so only the first line is
  printed. `echoerr` (`_global.sh:7-10`) calls `exit`, which ends
  the shell that sourced the file.
  Fix: join the message lines. Use `return 1` in sourced functions.
* **X9** Low `[src]` `sftp-deploy/action.yml:53-64`. The lftp command
  is one string built from the inputs `source` and `exclude`. A `;`
  in an input adds lftp commands.
  Fix: reject inputs that contain `;` or a newline.
* **X10** Low `[src]` `README.md`. The three actions, the reusable
  workflow and the scripts are not documented. The repo does not run
  its own pre-commit action on pull requests.
  Fix: add a usage section per action. Add the workflow from T2.
* **X11** Low `[src]` `.markdownlint.yaml:12`,
  `.pre-commit-config.yaml`. Same drift from `tpl` as D9, and older
  hook versions.
  Fix: sync with `tpl`.
* **X12** Low `[open]` `_global.sh:27-73`. The pinned SSH host keys
  were last compared on 2024-10-27 (GitHub, GitLab, Codeberg) and
  2025-07-06 (sr.ht).
  Fix: compare them with the published keys again.

### T. Repo tpl

Paths are relative to `wombelix/tpl` at `9d37aa3`.

* **T1** Low `[src]` `Taskfile.yml`. The file is untracked. It holds
  Go tasks (`build`, `test`, `test-race`, `lint`, `check`). The
  template is meant for any kind of project. It got there by
  accident.
  Fix (decided): do not add it. Delete the untracked file.
* **T2** Low `[src]` `.github/workflows/`. The template has a mirror
  workflow but none for pull requests.
  Fix: after F1 works here, add a `pre-commit.yml` workflow that
  uses the action from `build-helper-scripts`.
* **T3** Low `[src]` `.pre-commit-config.yaml:46-51`. The commented
  Go block uses the hook `golangci-lint`, which does nothing in CI
  (D7).
  Fix: change it to `golangci-lint-full` with the merge-base
  argument.
* **T4** Low `[src]`. No Renovate config. The validator hook is
  commented out.
  Fix: after E4 works here, add a default `renovate.json` and
  enable the hook.
* **T5** Low `[src]`. Template changes do not reach existing repos.
  Found drift: `.golangci.yml` (D8), `.markdownlint.yaml` (D9, X11),
  the `check-yaml` arguments and hook versions.
  Fix: no routine for now, repos are synced by hand. A static
  script does not fit, because target repos have local changes that
  must be kept. Idea for later: a skill in the `tpl` repo that does
  the sync with AI help.

## Decisions

Taken on 2026-12-15. The findings above already contain them.

| ID | Decision |
| -- | -------- |
| A4 | Map `-` and `.` to `_` in derived env names, then validate. |
| A7 | Overwrite `--file` for `env`. Append for `github-env`. |
| A8 | Warn on stderr and document. Never refuse. |
| B3 | An explicit env name is final, no prefix. |
| B4 | Remove `prefix`, `output` and per-param `output`. |
| B8 | Keep the explicit Region rule. Fix help text and README. |
| C5 | Partitions `aws` and `aws-eusc`. Accept `mrk-` IDs and alias ARNs. Fail early for single-Region IDs with `--replica`. |
| C9 | Allow flat parameter names. |
| D6 | One flag registration function per command. |
| D7 | Hook `golangci-lint-full` with `--new-from-merge-base=origin/main`. |
| D8 | Adopt the `tpl` lint config. Clean old issues in a late phase. |
| E1 | `go 1.27.5` in `go.mod`. CI reads the version from there. |
| E4 | Renovate, not Dependabot. |
| F1 | CI on pull requests only. Own pre-commit action. No pre-commit.ci. Coverage as information, no threshold. |
| F5 | SHA pins for third-party actions only. Own repos stay on `main`. |
| F6 | Add build attestations. |
| G1 | Remove key creation from the script. The script stays out of CI. |
| T1 | No Taskfile in `tpl`. Delete the untracked file. |
| T5 | No sync routine now. Consider a sync skill in `tpl` later. |
| X1 | Look closer at the action and its callers before fixing. |
| X2 | Known. Handled separately, not part of this plan. |
| X3 | Known. Handled separately, not part of this plan. |
| X4 | `main` stays for now. Release tag with hash after this review. |
| -- | No ADRs in this repo for now. This file is the record. |

No decision is open.

## Breaking changes for users

These fixes change behavior. Each one gets a `BREAKING CHANGE:`
footer in the commit that made it (step 8.5). `cz bump` reads the
footers, bumps to `1.0.0` and lists them in `CHANGELOG.md`, which
only `cz` writes (decided on 2026-12-18).

* A1: `env` output uses single quotes instead of double quotes.
* A4: derived names change, `DB-PASSWORD` becomes `DB_PASSWORD`.
  Invalid explicit names become an error.
* A7: `--file` with the `env` format overwrites instead of appends.
* B1: config `role` and `--region` now apply to batch read.
* B3: `--env` and config `env` no longer get the prefix.
* B4, B6: `prefix`, `output` and unknown config keys become errors.
* B7, B9: stray arguments and unknown log levels become errors.
* C1: piped input is read completely, not only the first line.
* C5: a single-Region KMS ID with `--replica` fails before any write.
* C5 (8.4b): an alias ARN with `--replica` gets the replica Region.
* A5: mask commands are printed only inside GitHub Actions.
* A6: logs and status lines go to stderr instead of stdout.
* E1: building from source needs Go 1.27.5.

Footers for step 8.5. Hashes are from before the rebase, the
subjects stay the same.

| Commit | Footer text after `BREAKING CHANGE:` |
| ------ | ------------------------------------ |
| `151c949` build(go): require go 1.27.5 | Building from source needs Go 1.27.5 or later. |
| `00c8b3e` fix(read): quote env output with POSIX single quotes | The env format quotes values in single quotes instead of double quotes. |
| `0653310` fix(read): map and validate environment variable names | Derived names replace `-` and `.` with `_`, for example `DB-PASSWORD` becomes `DB_PASSWORD`. A name that is no valid shell variable name is an error. |
| `99b8f72` fix(read): write logs and status lines to stderr | Logs and status lines go to stderr instead of stdout. |
| `b754f92` fix(read): print mask commands only inside GitHub Actions | The github-env format prints `::add-mask::` commands only when `GITHUB_ACTIONS` is `true`. |
| `65e4be6` fix(read): overwrite env output file instead of appending | `--file` with the env format overwrites the file instead of appending to it. |
| `0821c8b` fix(read): merge config before batch and single read | Batch read now uses the config `role` and `file` and the `--region` flag. |
| `68a6ed3` fix(read): apply env prefix only to names derived from the path | `--env` and the config `env` name no longer get the env prefix. |
| `bb8bd5a` refactor(config): remove unused prefix and output fields | The config keys `prefix` and `output` and the per-param `output` key are removed. |
| `9c361e7` fix(config): reject unknown keys in config files | Unknown keys in a config file are an error. |
| `9f898f8` fix(cmd): reject stray arguments and unknown log levels | Positional arguments and unknown `--loglevel` values are an error. |
| `90eeefd` fix(cmd): read all of piped stdin in create and modify | create and modify read all of piped stdin, not only the first line. One trailing newline is removed. |
| `db104d5` fix(validation): accept eusc, multi-Region keys and flat names | create with `--replica` and a single-Region KMS key ID or ARN fails before any write. |
| `ba68425` fix(create): use the replica Region in a KMS alias ARN with --replica | create with `--replica` and a KMS alias ARN uses the alias ARN of the replica Region. |

Before the release, check the `.params2env.yaml` of every repo that
uses the `load-ssm-secrets` action against B1, B4 and B6.

## Improvement plan

Rules for every step:

* One step has one purpose and changes as few files as possible.
* Work happens on a branch with a pull request, so CI can report.
* Code changes use TDD: failing test first, then the minimal fix.
  Go tests are table-driven.
* After each step run: `gofmt -l .`, `go vet ./...`,
  `golangci-lint run ./...`, `go test -race ./...`. A step is done
  when it adds no new failure.
* New and changed code follows the `tpl` lint rules from phase 1 on.
* Workflow and action changes can only be proven on GitHub. See
  [Deferred tasks](#deferred-tasks).
* Each step updates its row and the `Next step` line in
  [Status](#status).
* Steps of Track X and Track T are done trunk based in the clones
  `../build-helper-scripts` and `../tpl`.

### Phase 1: baseline

1. D1: format all Go files.
2. D8: adopt the `tpl` lint config with the allow list.
3. D7, D9: change the Go lint hook and the markdownlint key.
4. D3, A9: remove `osExit`, add the two `nolint` reasons.
5. D2: move test helpers out of the release binary.
6. F1, F9: add the CI workflow and fix the actionlint findings.

### Phase 2: output security

1. A1: shell quoting for the `env` format.
2. A2, A3: delimiter handling for the `github-env` format.
3. A4: env name mapping and validation.
4. A6: logs and status lines to stderr.
5. A5: mask commands only inside GitHub Actions.
6. A7: file write mode.

### Phase 3: config and behavior

1. D6: flag registration functions.
2. B1, D5: one merge path for single and batch read.
3. B2: `upper` precedence.
4. B3, B4: prefix rule and unused fields.
5. B5: validate merged values in all four commands.
6. C8, B8: shared Region helper, corrected help text.
7. G8, then B6: strict YAML keys.
8. B7, B9: reject stray arguments and unknown log levels.
9. B10: error code checks.
10. A8: warning for local config with `file` or `role`.

### Phase 4: toolchain

1. E1: Go version in `go.mod`.
2. E2, E3: module updates.

### Phase 5: write commands

1. C1: read all of stdin.
2. C2, C3: description handling and existence check.
3. C5, C9, C10: KMS, name and Region validation.
4. C4: clearer replica errors.
5. C6: context, timeout and client reuse.

### Phase 6: release and supply chain

1. F2, F5: release workflow hardening and SHA pins.
2. F3, F7: action input handling and latest release lookup.
3. F4, F10: ARM64 runner and action test on pull requests.
4. F6: attestations in release and action.
5. E4: Renovate config and validator hook.
6. F8: Taskfile cleanup.

### Phase 7: old lint issues

One step per group, each with the tests still passing.

1. D4: errcheck, gosec, usetesting and thelper in tests.
2. noinlineerr: split `if err := f(); err != nil` into two lines.
3. revive and perfsprint.
4. gocognit, nestif, govet, modernize and gocritic. Done as 7.4a
   to 7.4e, one linter group each.
5. D10: split `cmd/read_test.go` and `cmd/create_test.go`. Runs
   after step 1 and before step 2, because step 2 grows the file.

### Phase 8: integration script, docs and release

1. G1, G2, G3: KMS path of the script.
2. G4, G5, G6: cleanup, validation and policy scope.
   * 2b: simplify the script. One function to list test parameters,
     no duplicate role ARN conversion, no argument count checks, no
     template file and `envsubst`, one variable for the role ARN.
     Fix the `EXIT` trap that runs the cleanup again after a
     successful run. Decide on a split after step 3.
   * 2c: start each run clean. Old test IAM resources are listed and
     removed, never reused. The config file is written only for the
     config tests. Existing config files stop the run.
3. G7: value checks in the script.
4. H1 to H5, C7: README.
5. Flag the breaking changes. Reword the commits in
   [Breaking changes](#breaking-changes-for-users) with
   `git rebase -i origin/main` and add the footers. Check with
   `cz bump --dry-run`, which must show `1.0.0` and every footer.
   Then `git push --force-with-lease`.
6. Check PR #1 on GitHub: the pre-commit job with its Docker hooks,
   the ARM64 job, and that the action rejects a bad `version` input
   (first part of deferred task 2).
7. Consumers (deferred task 4). The action installs the latest
   release by default and consumers use it from `main`, so the
   release reaches them at once. Split in two (decided on
   2026-12-18):
   * 7a, before the merge: check the consumer repos and list what
     breaks with `1.0.0`. Read only. If something breaks, set
     `version: 0.6.0` on both uses of `wombelix/params2env@main` in
     build-helper-scripts before the release.
   * 7b, after the release: fix each consumer config, then remove
     the pin, if 7a set one.
8. Merge PR #1 and keep the commits: merge commit in the GitHub UI,
   rebase merge or fast-forward, no squash. A squash merge leaves
   `cz` one message to read.
9. Release on `main` with `task release` (fixes E5). Then set the
   action examples in the README to the new tag. Then deferred
   tasks 2 (attestation, Renovate), 3 and 5.

### Track X: build-helper-scripts

Independent of the phases above. X1 should not wait. X2 and X3 are
handled separately and are not steps here.

1. X1: closer look at the action and the calling repos, then the
   fix.
2. X7: clear error and version pin in the pre-commit action. Needed
   before F1 relies on it.
3. X9: input validation for SFTP.
4. X5, X6, X8: workflow and script hardening.
5. X10, X11: docs, own pull request workflow, sync with `tpl`.
6. X4: release tag with hash, after phase 8.

### Track T: tpl

After the matching item works in this repo.

1. T3: Go lint hook pattern (after D7).
2. T2: pull request workflow (after F1).
3. T4: Renovate defaults (after E4).
4. T1: delete the untracked Taskfile.
5. T5: later, consider a sync skill.

## Status

Updated in the same commit as each step. Values: `todo`, `wip`,
`done`, `skipped`. Notes hold deviations from the plan and the
check results that differ from the baseline. Rows are in execution
order. X.2 comes before 1.6 because F1 relies on it. X.1 comes after
phase 2 because its fix depends on A2 and A3.

Next step: none. All plan steps are done or skipped. Deferred
task 6 stays open.

| Step | IDs | Status | Notes |
| ---- | --- | ------ | ----- |
| 1.1 | D1 | done | Formatting was applied by the golangci-lint-fmt hook. Same result as gofmt -w. |
| 1.2 | D8 | done | Full run reports 264 issues: the review count minus depguard 51 and gofmt 7. Cleaned in phase 7. |
| 1.3 | D7, D9 | done | |
| 1.4 | D3, A9 | done | |
| 1.5 | D2 | done | ssm_test.go is package aws, so it also imports awstest. |
| X.2 | X7 | done | Push to main stays without CI, as decided in F1. Proof on GitHub is part of deferred task 2. |
| 1.6 | F1, F9 | done | New workflow uses v7 actions with SHA pins (F5). setup-go sets GOTOOLCHAIN=local, so CI needed E1 first. 4.1 moved before 2.1. Proof on GitHub is part of deferred task 2. |
| 4.1 | E1 | done | Done before 2.1 for CI (see 1.6). govulncheck now scans go1.27.5: no reachable issues. Building with 1.27.5 in the release workflow stays with F2 (6.1). |
| 2.1 | A1 | done | New `shellQuote` in `cmd/read.go`. Help text updated. README examples stay for 8.4. |
| 2.2 | A2, A3 | done | New `githubEnvEntry` in `cmd/read.go`. Delimiter is `ghadelimiter_` plus `crypto/rand.Text()`, like actions/toolkit but without a UUID. Error when the value contains the delimiter anywhere, as in the toolkit, not only on its own line. |
| 2.3 | A4 | done | Validation in `formatEnvName` in `cmd/read.go`, which now returns an error. Prefixes are validated, not mapped. README examples stay for 8.4. |
| 2.4 | A6 | done | Status lines of create, modify and delete stay on stdout. They are not used with `eval`. |
| 2.5 | A5 | done | Check is in `maskValue` in `cmd/read.go`. |
| 2.6 | A7 | done | New `overwriteFile` in `cmd/read.go`. An existing file keeps its mode, no chmod to 0600. README text stays for 8.4. |
| X.1 | X1 | done | Action now runs `params2env read --format github-env`. Callers: dominik-wombacher-cc, wombacher-cc, wombacher-it, domain-mgmt. All set `format: github-env`, so nothing leaked. Not fixed here: git-repo-mgmt (`opentofu.yml:55`) and k3s-xlii-cc (`ci.yml:62`) run `params2env read` without `--format` and rely on their config. Added to deferred task 4. |
| 3.1 | D6 | done | Also `registerRootFlags` for the root flags, tested in its own `TestRegisterRootFlags`. Read tests lost the required mark on `--path`, which production never had. No test relied on it. |
| 3.2 | B1, D5 | done | `runRead` loads the config once and calls `mergeReadConfig` before both paths. The path and github-env destination checks moved from `PreRunE` to `runRead`. Region order in batch: param `region`, `--region`, config `region`, `AWS_REGION`. |
| 3.3 | B2 | done | New `readUpperExplicitSet`, set in `PreRunE` like `readFormatExplicitSet`. |
| 3.4 | B3, B4 | done | `TestRunReadWithConfig` expected the prefix on explicit names and was updated. Upper still applies to explicit names. Until B6 (3.7) the removed `prefix` and `output` keys are ignored. README stays for 8.4. |
| 3.5 | B5 | done | New `validate*Values` per command, called in `run*` after the merge. They replace the Region, replica, role and KMS checks in `PreRunE`. Read also checks each `params[].region`. `TestRunReadWithConfig` used an invalid config role and was fixed. The lint hook then reported 9 old issues in `cmd/common_test.go`, because the file is new since 1.5. Fixed here: `setupTest` uses `t.TempDir` and `t.Setenv`. |
| 3.6 | C8, B8 | done | New `cmd/common.go` with `resolveRegion` and `readFromStdin`. The prompt in `create` for a String value also uses `readFromStdin`, so its error text is now "failed to read from stdin". Batch status line fixed: `paramOutput` holds the path and the resolved Region, and `writeOutput` lost its `params` argument. |
| 3.7 | G8, B6 | done | New `TestLoadFile`. An empty config file stays valid: `Decode` returns `io.EOF` for it, and `loadFile` accepts that. |
| 3.8 | B7, B9 | done | `InitLogger` now returns an error, and `--loglevel ""` fails as well. Cobra reports a stray argument as `unknown command "x" for "params2env read"`. The lint hook reported 2 old issues in `internal/logger`, because the files changed. Fixed here: doc comment on `InitLogger`, `t.Helper` in `testLoggerLevel`. |
| 3.9 | B10 | done | Throttle check compares `ThrottlingException`, the KMS hint compares `InvalidKeyId`. Both use `errors.As` with `smithy.APIError`. Verified with the AWS CLI in eu-west-1: a missing key ARN, alias or key ID all return `InvalidKeyId`. |
| 3.10 | A8 | done | New `localConfigWarning` in `internal/config/config.go`. `LoadConfig` prints it with `fmt.Fprintln` to stderr, so `--loglevel` does not hide it. Key names only, no values. README section "Trust model" added now, the rest of the README stays for 8.4. |
| 4.2 | E2, E3 | done | Versions are newer than listed in E3, for example aws-sdk-go-v2 v1.51.0 and ssm v1.86.1. New transitive modules: `aws-sdk-go-v2/service/signin` and `aws-sdk-go-v2/internal/v4a` (from config, credentials, sts). `internal/ini` was removed. govulncheck reports no issues. |
| 5.1 | C1 | done | New `readAllFromStdin` in `cmd/common.go` for piped input in create and modify. It removes one trailing `\n` or `\r\n`. The interactive String prompt in create still reads one line, so the old function is now `readLineFromStdin`. |
| 5.2 | C2, C3 | done | Modify checks existence with the new private `getParameter(ctx, name, false)`. `GetParameter` calls it with `true`. The C2 question in deferred task 1 stays open, the fix is safe either way. |
| 5.3 | C5, C9, C10 | done | `runCreate` calls `getReplicaKMSKeyID` before the first write and passes the result to `createInReplicaRegion`. The replica ARN keeps its partition. A flat name must match `^[a-zA-Z0-9_.-]+$`, a name with `/` must start with `/`. `TestRunModify` used `invalid-path`, now a valid flat name, and uses `invalid/path`. The lint hook changed one new `fmt.Errorf` to `errors.New` (perfsprint). Not verified: that SSM accepts an alias ARN as `KeyId`, the SSM docs do not list the formats. |
| 5.4 | C4 | done | The wrap is in `runCreate`, `runModify` and `runDelete`. The inner error, including the KMS hint, stays at the end. |
| 5.5 | C6 | done | `main.go` builds the context with `signal.NotifyContext` (SIGINT, SIGTERM) and a 5 minute timeout for the whole run. `cmd.Execute(ctx)` calls `rootCmd.ExecuteContext`, commands use `cmd.Context()`. Batch read keeps one client per Region, so a role is assumed once per Region. `getParameterValue` now takes the client. Checked with the binary: SIGINT stops a hung GetParameter call at once. The lint hook reported 6 old issues on changed lines (noinlineerr, revive), fixed here. |
| 6.1 | F2, F5 | done | Set up Go runs after the tag checkout, so a manual dispatch tests and builds with the tagged `go.mod`. goreleaser is pinned to v2.20.6, not named in the F2 fix. Proof on GitHub is part of deferred task 2. |
| 6.2 | F3, F7 | done | No test framework for the action script. Verified with pre-commit (actionlint, shellcheck) and a local run of the script with stubbed runner variables. Proof on GitHub is part of deferred task 2. |
| 6.3 | F4, F10 | done | Runners are pinned to `ubuntu-26.04` and `ubuntu-26.04-arm`, not `ubuntu-latest`, so both architectures run the same OS. actionlint v1.7.12 does not know the 26.04 labels, so the new `.github/actionlint.yaml` lists them as extra labels. It affects only the lint, remove it once actionlint knows them. The action is used as `./` after a checkout, so a release tests the action at its tag. Proof on GitHub needs a pull request from `review`. |
| 6.4 | F6 | done | `actions/attest` v4.2.2 attests all archives from the goreleaser checksums file. Job permissions are `id-token: write` and `attestations: write`. `artifact-metadata: write` is left out: storage records need `push-to-registry` and an organization repo. The action also checks `--signer-workflow` for `release.yml`. Releases before 0.7.0 have no attestation, so the action checks only the checksum for them and prints a notice. Checked locally: install of 0.6.0 and `latest`, verify of the 0.6.0 archive fails with 404, verify of a `cli/cli` release passes with the right signer workflow and fails with a wrong one. Proof on GitHub is part of deferred task 2. |
| 6.5 | E4 | done | New `renovate.json5` in the format of `k8s-mgmt`. The `go` rule also has `matchDepTypes: ['golang']`, as in the gomod manager docs. `wombelix/build-helper-scripts` gets `pinDigests: false`, because its reusable workflows follow `main` until that repo has releases. No automerge for now. The validator hook checks the file as global config, which is how the upstream hook works. Proof on GitHub is part of deferred task 2. |
| 6.6 | F8 | done | `lint` and `vuln` use `go run` with the versions of the pre-commit hook and `ci.yml`. Renovate does not track them in `Taskfile.yml`, so bump them by hand with the hook and `ci.yml`. `check` has no gofmt call, the gofmt formatter runs in `lint`. `task check` fails until phase 7 removes the 215 old lint issues. |
| 7.1 | D4 | done | All 40 issues fixed. Full lint now reports 169 issues, none of errcheck, gosec, usetesting or thelper. golangci-lint reports one issue per line by default (`uniq-by-line`), so fixes revealed hidden issues on the same lines: noinlineerr behind gosec, usetesting (`os.Chdir`) behind noinlineerr. The lint hook checks changed lines, so these were fixed here too. Config tests use `t.Chdir`, so `testEnv` and its cleanup were removed. `setupTestEnv` now returns the temp dir. Tests that unset a variable call `t.Setenv(name, "")` first, so the old value comes back. |
| 7.5 | D10 | done | Move only, checked by comparing the declarations and the sorted body lines before and after, and the count of test runs (226). `create_test.go` was added on request. Shared read helpers moved to the new `cmd/helpers_test.go`. New files: `read_config_test.go`, `read_batch_test.go`, `read_output_test.go`, `read_format_test.go`, `create_replica_test.go`, `create_stdin_test.go`. Lint total stays at 169. |
| 7.2 | D8 noinlineerr | done | 31 sites, not 22. golangci-lint showed 9 of them only as govet shadow, because it reports one issue per line. Splitting them also fixed 9 govet shadow issues. The `err` of an outer scope is reused where one exists. In `read_test.go` and `read_config_test.go`, `io.Copy` uses a new `copyErr`, because `err` holds the result checked later. Full lint now reports 138 issues. |
| 7.3 | D8 revive, perfsprint | done | 107 issues, as listed. Unused parameters became `_` in cobra and mock signatures. Our own functions lost them: `cfg` in `writeOutput` and `writeGithubEnvOutput`, `t` in `setupReadFlags` and `setupDeleteFlags`. golangci-lint shows one issue per line, so 93 more unused-parameter hits turned up on the same lines and were fixed too. Doc comments added for all exported names in `internal`. Full lint now reports 31 issues, all for 7.4. The pre-commit hook `golangci-lint-full` fails on 2 old gocognit issues in changed files: `TestRunReadWithConfig` and `TestSecureFilePermissions`. Left for 7.4. |
| 7.4a | D8 gocritic | done | Split 7.4 into 7.4a to 7.4e, one linter group each. `main` now calls `os.Exit(run())`, so the deferred `stop` and `cancel` run first. No unit test for `main`, checked by running the binary (approved). |
| 7.4b | D8 govet, gocognit `runCreate` | done | Value input moved to `resolveCreateValue`. Shadowed `err` in create and modify now assigns to the outer `err`, also in the replica blocks. No new test, existing tests cover each branch (approved). Fixing gocognit made a hidden revive unused-parameter issue on the same line visible: `args` in `runCreate` became `_`. Full lint now reports 27 issues. |
| 7.4c | D8 modernize | done | `errors.As` became `errors.AsType` (approved), `strings.Split` became `SplitSeq`, test helpers `strPtr` and `boolPtr` became `new(x)`. The `AccessDeniedException` mapping in `internal/aws` had no test. Pinning tests added in the new file `ssm_access_test.go`, because `ssm_test.go` is above 300 lines. Full lint now reports 10 issues. |
| 7.4d | D8 nestif `config.go` | done | Loading of the global config moved to `loadGlobalConfig(filename, cfg)`. `LoadConfig` keeps the `UserHomeDir` call, because a `return nil` on its error in the new function triggers `nilerr` (approved). New pinning test `TestLoadConfigInvalidGlobal` in the new file `config_load_test.go`, because `config_test.go` is above 300 lines. The Validate error of the global config had no test. Full lint now reports 9 issues. |
| 7.4e | D8 gocognit, nestif in tests | done | New helpers in `cmd/helpers_test.go`: `setStdinPipe`, `startStdoutCapture` with `stop`, `assertFileMode`. `TestRunRead` lost a file check that could never run: `registerReadFlags` resets `readFile`, and file cases expect no stdout. `TestDeleteReplicaNotFound` lost the `primaryError` field, which was `nil` in every case. Test run count stays at 361. Full lint reports 0 issues, so D8 is closed. |
| 8.1 | G1, G2, G3 | done | `check_existing_kms_keys` was removed here, not in 8.2, because it held one of the `setup_kms_keys` calls. `configure_kms` now uses existing keys only when both IDs are set, and exits if `describe-key` fails for either. The custom key test creates the parameter once per Region, so single-Region keys work. Checked with `bash -n` and shellcheck only, a real run is deferred task 1. |
| 8.2 | G4, G5, G6 | done | G4 removed four functions, the fifth went in 8.1. Key IDs must be a UUID or `mrk-` ID, because the script builds key ARNs from them. The KMS statement lists the two given keys and exists only with custom keys. No `alias/aws/ssm` entry: the SSM docs say access to the `aws/ssm` key cannot be controlled by IAM, and its key policy allows all principals in the account. The root fallback for IAM Identity Center roles is documented in a comment and printed when it applies. |
| 8.2b | G (length) | done | Added on request. Script from 709 to 636 lines, 495 without blank and comment lines. New `list_test_params`. `cleanup_existing_resources` merged into `check_existing_resources`, its only caller. `IAM_RESOURCES_CREATED` removed: `cleanup_iam` ignores missing resources. `cleanup` runs once, also at the end of a successful run. New `TEST_ROLE_ARN` and `TEST_POLICY_ARN`. Stricter trust policy for IAM Identity Center roles (approved): account principal plus `ArnLike` on `aws:PrincipalArn` with the `aws-reserved/sso.amazonaws.com/` path, as in the IAM Identity Center docs. The KMS statement stays. Split decided after 8.3. |
| 8.2c | G (clean start) | done | Added on request. `check_existing_resources` also lists the test role and policy, and `create_iam_*` no longer reuse them. Declining the cleanup now exits: otherwise the `EXIT` trap would delete the resources the user chose to keep. The config file is written at the start of the config tests. Before, every test ran with its role and `TEST_` prefix. The run stops if `~/.params2env.yaml` or `./.params2env.yaml` exists. |
| 8.3 | G7 | done | New `check_env_read`, `check_env_file_read` and `check_github_env_read` compare the read value, and `run_args` runs a command without `eval`. Reads after each modify check the replica Region. New section "Testing Special Values": five values with `$`, backticks, quotes and newlines, plus one multi-line value through stdin, each read in both formats. The old special chars test is merged into it. Custom key tests use the test role (approved). `run_cmd` prints the command on its own line. Script now 843 lines, 654 without blank and comment lines, more than the estimate of 560. |
| 8.3b | G (split) | done | Move only, checked by comparing the sorted non-blank lines before and after: only the file headers and the `source` lines are new. New `tests/integration/setup.sh` (setup and cleanup, 343 lines without blank and comment lines) and `tests/integration/checks.sh` (run and check functions, 119). `tests/integration-tests.sh` keeps the main flow and the tests (195) and sources both, so the README command stays. |
| 8.3c | G (defaults) | done | Added on request. New tasks `integration`, `integration:custom-key` and `integration:all` with the Regions and the multi-Region key of the maintainer account as `env` defaults. Shell values win over task `env`, as documented for Task v3 and checked with the installed v3.46.4. `AWS_ACCOUNT_ID` is read from `sts get-caller-identity` when not set. New `confirm` in `setup.sh` for the three prompts, `ASSUME_YES=true` answers yes. The key prompt now needs `y`, `Y` or an empty answer, before any answer except `n` meant yes. |
| 8.3d | G (safety) | done | Added on request. The error test for an invalid path used `invalid-path-no-slash`, which is a valid flat name since C9 (5.3), so it created a parameter outside `/params2env-test/` that no cleanup removes. It now uses `params2env-test/no-leading-slash`, which params2env rejects before any AWS call (checked with the binary). A set `AWS_ACCOUNT_ID` must match the account of the current credentials, otherwise the run stops. The tasks set it, because `ASSUME_YES` skips the prompt that showed the resources. The 12-digit check went away, the comparison covers it. |
| 8.3e | G (AWS run fixes) | done | First AWS run of `task integration:all` on 2026-12-18: all value checks passed in both runs, `ArnLike` trust and the scoped KMS statement work. The six `special-*` deletes failed, because the config file with `replica:` still existed, and `\|\| true` hid it. The config file is now removed after the config tests, and delete failures end the run. New `param_type_and_key` and `check_type_and_key` in `checks.sh` compare type and KMS key ID before and after modify, in both Regions. Deferred task 1: A1 to A3 answered (values survive unchanged), the modify question is answered by the next run, C2 stays open. |
| 8.3f | C2 | done | New section "Testing Description": create a String with `--description`, modify it without one, and compare the stored description. New `param_description` in `checks.sh`. Since 5.2, modify does not send an empty description, so the test checks that the description stays. Deferred task 1 closes after an AWS run passes. |
| 8.4 | H1-H5, C7 | done | Action examples now pin `@v0.6.0`, the first tag with `action.yml` (approved). The `--kms` row and a section on KMS keys with `--replica` follow C5 (added on request). The `github-env` text follows A5, the naming and output text follow A1, A4, A7 and B3, and the config reference follows B4 and B6. Makefile section replaced by the Taskfile tasks. The Integration Tests section follows 8.1 to 8.3f. The modify text says type, KMS key and description stay (8.3e, 8.3f). The changelog with the breaking changes moves to 8.5 (approved). README now 519 lines, a little above the 500 line aim for docs. |
| 8.4b | C5 (alias ARN) | done | Added on request. `getReplicaKMSKeyID` returned an alias ARN unchanged, so the replica Region got the alias ARN of the primary Region. An alias exists per account and Region (KMS developer guide, "Aliases in AWS KMS"). An alias ARN now gets the replica Region, like a `mrk-` key ARN. Test case `alias_arn` updated. README sentence added. Not verified: that SSM rejects a key ARN of another Region, the PutParameter reference does not say. Add to the breaking changes in 8.5. |
| 8.5 | breaking footers | done | Version `1.0.0` and A5, A6 as breaking (approved). Instead of 14 manual rewords (approved): `git filter-branch --msg-filter` with a script that reads the footer table, run on `origin/main..review`. Trees before and after are identical, 14 footers, `cz bump --dry-run` shows `0.6.0 → 1.0.0` and all 14 under `BREAKING CHANGE`. Pushed by the user with `--force-with-lease`. |
| 8.5b | F6 (version) | done | Added on request. `FIRST_ATTESTED` in `action.yml` from `0.7.0` to `1.0.0`, because the next release is `1.0.0`. The check gave the same result before, only the number and comment were inexact. |
| 8.6 | deferred 2 (PR part) | done | Checked on PR #1. Run 50285454190: the pre-commit job passes, with the Docker hooks `markdownlint-cli2-docker` and `actionlint-docker`. Run 50285454441: the ARM64 job runs on `ubuntu-26.04-arm` (`Linux / ARM64`) and installs 0.6.0. Run 50287062486 passes for `f4b3a0a`. Run 50287421942 (one-time, temporary branch `tmp-bad-version`, deleted): `version: "1.0"` fails in both jobs with `Invalid version '1.0'`. The X64 job shows `cancelled`, because fail-fast stopped it after the error. |
| 8.7a | deferred 4 (check) | done | Split from 8.7 on request. Nothing breaks with `1.0.0`, no pin needed. Of 44 repos (not archived), 6 have a `.params2env.yaml`: domain-mgmt, dominik-wombacher-cc, git-repo-mgmt, k8s-mgmt, wombacher-cc, wombacher-it. k3s-xlii-cc is archived on GitHub. The configs use only `region`, `replica`, `kms`, `upper`, `format: github-env` and `params` with `name` and `env`. Derived names have no `-` or `.`. Each config from `origin/main` was loaded with the review binary, for the batch read and the `mirror.yml` read, and failed only at the SSM call to a closed local port. A config with `prefix:` fails as expected. The X.1 commit in build-helper-scripts was not pushed, pushed by the user in this step. |
| 8.8 | merge | done | Merged in the GitHub UI with a merge commit, so all commits keep their hashes and footers. `cz bump --dry-run` gives the same output as with a fast-forward (`0.6.0 → 1.0.0`, `MAJOR`), because `cz` skips the merge commit. Work continues on `main` from here. |
| 8.9 | E5, release | done | Released `v1.0.0` with `task release` (bump commit `930f500`). README action examples pin `@v1.0.0`. Deferred task 2: `gh attestation verify` passes for the `linux_amd64` archive, the action verifies the attestation in wombacher-cc with `GITHUB_TOKEN` `Contents: read` and `Metadata: read`, Renovate detects github-actions, gomod and pre-commit dependencies from `renovate.json5` without an onboarding PR. Deferred task 3: mirror run of `885c14f` passes. Deferred task 5: `go install ...@latest` in `golang:1.27` installs v1.0.0. Release tag of build-helper-scripts (X.4) comes after this step. |
| 8.10 | E5 (version) | done | Added on request. `go install` builds printed `dev (commit none, built on unknown)`, because only goreleaser sets the ldflags. New `resolveVersion` in `cmd/version.go` takes the version, `vcs.revision` and `vcs.time` from `debug.ReadBuildInfo` when ldflags did not set the version. The leading `v` is removed, as in goreleaser output. Checked with the binary: a local `go build` prints the pseudo-version and commit, an ldflags build prints the ldflags values. The `go install ...@version` case is covered by the unit test, a real check needs the next release. |
| 8.11 | F6 (docs) | done | Added on request. New README section "Verify a release": the action verifies checksum and attestation from 1.0.0, `gh attestation verify` for a manual download, and `sha256sum` against the checksums file without the GitHub CLI (added on request). The GitHub docs name only the GitHub CLI for verification, also offline. The CHANGELOG stays unchanged. |
| 8.7b | deferred 4 (fix) | skipped | Nothing to fix, 8.7a set no pin. |
| X.3 | X9 | done | Also rejects `&`, `\|` and `>`: the lftp man page also names `&&`, the or operator, pipes and output redirects. No caller sets `exclude`. Checked with a stub lftp, no test framework in the repo. |
| X.4 | X5, X6, X8 | done | X6: the SSH key still stays in `GITHUB_ENV` for later steps, the planned fix covers only `umask`. X8: `echoerr` now returns 1, the `shellcheck disable=SC2317` in `git-mirror.sh` is no longer needed and was removed. Checked locally, the remote URLs are unchanged. Proof on GitHub needs the next mirror run. |
| X.5a | X11 | done | Split X.5 into X.5a, X.5b, X.5c, one purpose each. Took tpl's `.pre-commit-config.yaml` and the `code_blocks` fix, with shellcheck and actionlint kept active. Copyright years now end in 2026. All hooks pass with the new revs, commitizen v4.19.2 checked on a good and a bad message. |
| X.5b | X10 (workflow) | done | New `pre-commit.yml` runs the action by local path, so a pull request tests its own version. Same checkout pin as params2env `ci.yml`. Proof on GitHub needs the first pull request. |
| X.5c | X10 (docs) | done | README sections for the three actions, the mirror workflow and both scripts. Inputs and defaults taken from the action and workflow files, examples from the callers. |
| X.6 | X4 | done | Added in 8.7a: set `version:` on each use, and pin git-repo-mgmt `opentofu.yml:52` too. params2env pinned to `v1.0.0` (`930f500`) with `version: "1.0.0"` in `mirror.yml`, `load-ssm-secrets` and git-repo-mgmt `opentofu.yml`. checkout `v7.0.1` and configure-aws-credentials `v6.3.3` SHA pins in build-helper-scripts. A scan of the 44 non-archived repos on GitHub found no other direct `wombelix/params2env@` use. k3s-xlii-cc is archived and stays on `main`. |
| X.7 | X4 (Renovate) | done | Added on request: Renovate with automerge in build-helper-scripts. New `renovate.json5` like params2env, plus automerge for minor, patch and digest as in k8s-mgmt, plus a regex manager for the `version` input of the params2env action, grouped with the action pin. Validator hook enabled. Renovate dry-run (local platform, on a copy without `.git`): no pin for `build-helper-scripts@main`, both `version` inputs found. With params2env set back to v0.6.0, the pin and both inputs move to v1.0.0 in one branch. Automerge and app access need proof on GitHub with the first Renovate PR. |
| T.1 | T3 | done | Same hook and argument as D7. The rev stays at v2.15.0. |
| T.2 | T2 | done | Same as build-helper-scripts `pre-commit.yml`, but the action at `@main`. Repos that enable the Go hooks also need `actions/setup-go`, as in params2env. Proof on GitHub needs a pull request in a repo made from tpl. |
| T.3 | T4 | done | Same rules as build-helper-scripts without the params2env parts, automerge for minor, patch and digest included. Validator hook enabled at 45.43.0. |
| T.4 | T1 | skipped | Taskfile.yml no longer exists, nothing to delete. |
| T.5 | T5 | done | No routine, repos are synced by hand as decided. A sync skill in tpl was discussed and put off: repos made from tpl would all get a copy they do not need. Revisit later. |
| R.1 | git-repo-mgmt (Renovate) | done | Added on request. New `pre-commit.yml` for pull requests, with OpenTofu 1.11.2 and TFLint v0.66.0 set up first for the `tofu_fmt` and `tofu_tflint` hooks. tflint passes without `tofu init` on a copy without `.terraform`. Proof on GitHub needs a pull request. |
| R.2 | git-repo-mgmt (Renovate) | done | Added on request. Renovate config without automerge, because a push to main runs `tofu apply`. Same params2env regex manager and group as build-helper-scripts. Validator hook enabled. Dry-run: providers are looked up on `registry.opentofu.org`, the unpinned actions in `opentofu.yml` get pin and major PRs, as decided. Lock file hashes are written only on GitHub, check them on the first provider PR. |
| R.3 | git-repo-mgmt (Renovate) | done | Added on request. 17 open Renovate PRs, 10 of them start `tofu apply`. Grouping rules for pre-commit hooks, GitHub Actions and non-major providers. Dry-run: 5 branches, majors stay separate (actions, gitlab v19). |
| R.4 | Renovate grouping | done | Added on request. `pre-commit hooks` group in params2env, build-helper-scripts, tpl and k8s-mgmt. Only hooks are grouped, other updates stay single PRs with automerge. |

Deferred tasks: 1 to 5, 7 and 8 done, 6 open. Mark each one here when done.

## Deferred tasks

These could not be done in the review environment.

1. **Real AWS run.** Run `tests/integration-tests.sh` after phase 8
   step 3. It needs AWS credentials, two Regions and the variables
   named in the README. It must also answer:
   * C2: does an empty `Description` on overwrite clear the stored
     one? AWS docs do not say.
   * Does modify keep the SecureString type and its KMS key ID when
     neither is sent? AWS docs do not say.
   * A1 to A3: do values with `$`, backticks, quotes and newlines
     survive create, read, `eval` and a `GITHUB_ENV` file unchanged?

   Done. Runs on 2026-12-18 with `task integration:all` answer all
   three: A1 to A3 pass, modify keeps the type and the KMS key ID in
   both Regions, with `aws/ssm` and a multi-Region key, and modify
   without `--description` keeps the stored description (C2, 8.3f).
2. **GitHub run of the workflows.** After phases 1 and 6, check on
   GitHub that the pre-commit job works with its Docker hooks, the
   ARM64 job runs on an ARM runner, the action rejects a bad
   `version` input, and `gh attestation verify` passes for a release
   archive. Also check that `gh attestation verify` works with the
   default `GITHUB_TOKEN` of a caller repo, also with restricted
   `permissions:`, for example in a repo that uses `load-ssm-secrets`.
   The docs do not say.
   Enable the Renovate app for this repo and check that the
   onboarding run reads `renovate.json5` and finds the Go modules,
   actions and pre-commit hooks (E4).

   PR part done in 8.6: the pre-commit job with its Docker hooks, the
   ARM64 job and the bad `version` input pass. Attestation, the caller
   token and Renovate stay open until after the release.

   Done in 8.9.
3. **Mirror run after the release.** The mirror workflow reads a
   multi-line SSH key through `github-env` (A3). Check one mirror run
   in any repo right after the release.

   Done in 8.9.
4. **Consumer configs.** Check every repo that uses
   `load-ssm-secrets` for `format: github-env` (X1) and for the keys
   named under [Breaking changes](#breaking-changes-for-users).
   Also check git-repo-mgmt and k3s-xlii-cc. They call `params2env
   read` directly, without `--format`.

   Done in 8.7a: nothing breaks with `1.0.0`.
5. **E5 check.** After the release, run
   `go install github.com/wombelix/params2env@latest` on a clean
   machine.

   Done in 8.9.
6. **European Sovereign Cloud.** After C5, C10 and E3, test read and
   create in `eusc-de-east-1`. The docs read for this review do not
   state that SSM, KMS and STS are available there.
7. **SSH host keys (X12).** Compare the pinned keys with the pages
   named in `_global.sh`.

   Done on 2026-12-22. All keys match the pages and `ssh-keyscan`,
   except the Codeberg RSA line: one wrong character made it unreadable,
   so ssh skipped it. Fixed in `build-helper-scripts`. The
   `ssh-mldsa44-ed25519` keys of GitLab and Codeberg were added, after
   their fingerprints were checked against the pages. GitHub and sr.ht
   publish none.
8. **Workflow lockfiles.** GitHub documents a lockfile
   (`.github/workflows/actions.lock`, `gh actions-lock`) as stronger
   than SHA pins. Its release status was not stated. Evaluate it
   after F5.

   Evaluated on 2026-12-22. GA since 2026-10-28, also on the Free plan.
   It also pins the actions that actions call, which SHA pins in
   `uses:` do not. Not adopted for now: the docs name Dependabot as
   the updater, not Renovate. `test-install.yml` uses `./`, which
   needs `--ignore-local-actions`. Revisit when Renovate supports
   `actions.lock`.

## Sources

Library source, in the Go module cache (`go env GOMODCACHE`):

* pflag v1.0.6: `bool.go:56`, `flag.go:994` (bool flags take no
  separate value).
* cobra v1.8.1: `args.go:30` (subcommands accept any arguments),
  `command.go:954` (persistent hooks).
* aws-sdk-go-v2 config v1.29.6: `env_config.go:36`
  (`AWS_DEFAULT_REGION`).
* aws-sdk-go-v2 v1.36.1: `aws/retry/standard.go:60` (throttle error
  codes). Its partition data has no `aws-eusc` entry.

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
* golangci-lint new-issue options and FAQ:
  <https://golangci-lint.run/docs/configuration/cli/>,
  <https://golangci-lint.run/docs/welcome/faq/>
* markdownlint MD013 parameters:
  <https://github.com/DavidAnson/markdownlint/blob/main/doc/md013.md>
* pre-commit.ci limits: <https://pre-commit.ci/>,
  <https://github.com/pre-commit-ci/issues/issues/11>,
  <https://github.com/pre-commit-ci/issues/issues/55>
* Renovate managers and presets:
  <https://docs.renovatebot.com/modules/manager/pre-commit/>,
  <https://docs.renovatebot.com/modules/manager/github-actions/>,
  <https://docs.renovatebot.com/modules/manager/gomod/>,
  <https://docs.renovatebot.com/config-validation/>
* AWS partition data with `aws-eusc` and `eusc-de-east-1`:
  <https://raw.githubusercontent.com/aws/aws-sdk-go-v2/main/internal/endpoints/awsrulesfn/partitions.json>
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
