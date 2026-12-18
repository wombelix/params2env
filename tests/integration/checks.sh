# shellcheck shell=bash

# SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>
#
# SPDX-License-Identifier: Apache-2.0

# Functions that run commands and check their results, sourced by tests/integration-tests.sh.

run_cmd() {
    local cmd=$1
    local description=$2

    echo "Running: $description"
    echo "  $cmd"

    if eval "$cmd"; then
        echo -e "${GREEN}✓ Success${NC}"
        return 0
    else
        echo -e "${RED}✗ Failed${NC}"
        return 1
    fi
}

# Like run_cmd, but runs its arguments directly, so values reach params2env unchanged
run_args() {
    local description=$1
    shift

    echo "Running: $description"
    echo "  $*"

    if "$@"; then
        echo -e "${GREEN}✓ Success${NC}"
        return 0
    else
        echo -e "${RED}✗ Failed${NC}"
        return 1
    fi
}

compare_value() {
    local expected=$1
    local actual=$2

    if [ "$actual" = "$expected" ]; then
        echo -e "${GREEN}✓ Success${NC}"
        return 0
    fi

    echo -e "${RED}✗ Failed - value differs${NC}"
    printf '  expected: %q\n' "$expected"
    printf '  actual:   %q\n' "$actual"
    return 1
}

# Evals env output in a subshell and prints the value of the variable NAME
value_from_env_output() {
    local output=$1
    local name=$2
    (
        eval "$output"
        printf '%s' "${!name}"
    )
}

# Usage: check_env_read DESCRIPTION NAME EXPECTED READ_ARGS...
check_env_read() {
    local description=$1
    local name=$2
    local expected=$3
    shift 3

    echo "Running: $description"
    echo "  $PARAMS2ENV read $*"

    local output
    if ! output=$("$PARAMS2ENV" read "$@"); then
        echo -e "${RED}✗ Failed${NC}"
        return 1
    fi

    local actual
    actual=$(value_from_env_output "$output" "$name")
    compare_value "$expected" "$actual"
}

# Usage: check_env_file_read DESCRIPTION FILE NAME EXPECTED READ_ARGS...
check_env_file_read() {
    local description=$1
    local file=$2
    local name=$3
    local expected=$4
    shift 4

    echo "Running: $description"
    echo "  $PARAMS2ENV read $* --file $file"

    if ! "$PARAMS2ENV" read "$@" --file "$file"; then
        echo -e "${RED}✗ Failed${NC}"
        return 1
    fi

    local actual
    actual=$(value_from_env_output "$(cat "$file")" "$name")
    compare_value "$expected" "$actual"
}

# Usage: check_github_env_read DESCRIPTION FILE NAME EXPECTED READ_ARGS...
# Expects NAME=value, or NAME<<ghadelimiter_..., the value and the delimiter for multi-line values.
check_github_env_read() {
    local description=$1
    local file=$2
    local name=$3
    local expected=$4
    shift 4

    echo "Running: $description"
    echo "  $PARAMS2ENV read $* --format github-env --file $file"

    # github-env appends, so start with an empty file
    rm -f "$file"
    if ! "$PARAMS2ENV" read "$@" --format github-env --file "$file"; then
        echo -e "${RED}✗ Failed${NC}"
        return 1
    fi

    local content
    content=$(cat "$file")

    if [[ $expected != *$'\n'* ]]; then
        compare_value "${name}=${expected}" "$content"
        return
    fi

    local first_line=${content%%$'\n'*}
    local delimiter=${first_line#"${name}<<"}
    if [[ $delimiter != ghadelimiter_* ]]; then
        echo -e "${RED}✗ Failed - no delimiter line for ${name}${NC}"
        printf '  actual: %q\n' "$content"
        return 1
    fi
    compare_value "${name}<<${delimiter}"$'\n'"${expected}"$'\n'"${delimiter}" "$content"
}

# Prints the type and the KMS key ID of a parameter, separated by a tab
param_type_and_key() {
    local path=$1
    local region=$2
    aws ssm describe-parameters --region "$region" \
        --parameter-filters "Key=Name,Values=${path}" \
        --query 'Parameters[0].[Type,KeyId]' --output text --no-cli-pager
}

# Prints the stored description of a parameter
param_description() {
    local path=$1
    local region=$2
    aws ssm describe-parameters --region "$region" \
        --parameter-filters "Key=Name,Values=${path}" \
        --query 'Parameters[0].Description' --output text --no-cli-pager
}

# Usage: check_type_and_key DESCRIPTION EXPECTED PATH REGION
# EXPECTED is the output of param_type_and_key from before the change.
check_type_and_key() {
    local description=$1
    local expected=$2
    local path=$3
    local region=$4

    echo "Running: $description"
    echo "  aws ssm describe-parameters for ${path} in ${region}"

    local actual
    if ! actual=$(param_type_and_key "$path" "$region"); then
        echo -e "${RED}✗ Failed${NC}"
        return 1
    fi

    if [[ $actual != SecureString* ]]; then
        echo -e "${RED}✗ Failed - not a SecureString${NC}"
        printf '  actual: %q\n' "$actual"
        return 1
    fi
    compare_value "$expected" "$actual"
}

run_cmd_expect_fail() {
    local cmd=$1
    local description=$2

    echo "Running: $description"
    echo "  $cmd"

    if eval "$cmd" >/dev/null 2>&1; then
        echo -e "${RED}✗ Failed - should have failed but succeeded${NC}"
        return 1
    else
        echo -e "${GREEN}✓ Success - correctly failed as expected${NC}"
        return 0
    fi
}
