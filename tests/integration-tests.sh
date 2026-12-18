#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
#
# SPDX-License-Identifier: Apache-2.0

set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'
WHITE='\033[1;37m'

CLEANUP_NEEDED=false
USE_CUSTOM_KMS=false

validate_environment() {
    local missing_vars=()

    if [ -z "${AWS_ACCOUNT_ID}" ]; then
        missing_vars+=("AWS_ACCOUNT_ID")
    elif ! [[ "${AWS_ACCOUNT_ID}" =~ ^[0-9]{12}$ ]]; then
        echo -e "${RED}Error: AWS_ACCOUNT_ID must be a 12-digit number${NC}"
        return 1
    fi

    if [ -z "${PRIMARY_REGION}" ]; then
        missing_vars+=("PRIMARY_REGION")
    elif ! [[ "${PRIMARY_REGION}" =~ ^[a-z]{2,4}(-[a-z]+)+-[0-9]$ ]]; then
        echo -e "${RED}Error: PRIMARY_REGION must be a valid AWS region (e.g., eu-central-1)${NC}"
        return 1
    fi

    if [ -z "${SECONDARY_REGION}" ]; then
        missing_vars+=("SECONDARY_REGION")
    elif ! [[ "${SECONDARY_REGION}" =~ ^[a-z]{2,4}(-[a-z]+)+-[0-9]$ ]]; then
        echo -e "${RED}Error: SECONDARY_REGION must be a valid AWS region (e.g., eu-west-1)${NC}"
        return 1
    fi

    # Key IDs end up in eval'd commands and in the IAM policy, so only plain key IDs pass
    local key_id_pattern='^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|mrk-[0-9a-f]{32})$'
    if [ -n "${PRIMARY_KEY_ID:-}" ] && ! [[ "${PRIMARY_KEY_ID}" =~ $key_id_pattern ]]; then
        echo -e "${RED}Error: PRIMARY_KEY_ID must be a KMS key ID (UUID or mrk-...), not an alias or ARN${NC}"
        return 1
    fi
    if [ -n "${REPLICA_KEY_ID:-}" ] && ! [[ "${REPLICA_KEY_ID}" =~ $key_id_pattern ]]; then
        echo -e "${RED}Error: REPLICA_KEY_ID must be a KMS key ID (UUID or mrk-...), not an alias or ARN${NC}"
        return 1
    fi

    if [ -z "${AWS_IAM_PRINCIPAL}" ]; then
        echo -e "${YELLOW}AWS_IAM_PRINCIPAL not set, attempting to detect from current identity...${NC}"
        if ! AWS_IAM_PRINCIPAL=$(aws sts get-caller-identity --query 'Arn' --output text 2>/dev/null); then
            echo -e "${RED}Error: Failed to get current AWS identity. Please ensure AWS credentials are configured.${NC}"
            return 1
        fi
        echo -e "${YELLOW}Current identity: ${AWS_IAM_PRINCIPAL}${NC}"
    fi

    if [[ $AWS_IAM_PRINCIPAL =~ ^arn:aws:sts::([0-9]{12}):assumed-role/([^/]+)/ ]]; then
        AWS_IAM_PRINCIPAL="arn:aws:iam::${BASH_REMATCH[1]}:role/${BASH_REMATCH[2]}"
        echo -e "${GREEN}Using the role of the assumed-role session: ${AWS_IAM_PRINCIPAL}${NC}"
    elif ! [[ $AWS_IAM_PRINCIPAL =~ ^arn:aws:iam::[0-9]{12}:(user|role)/.+ ]]; then
        echo -e "${RED}Error: AWS_IAM_PRINCIPAL must be an IAM user or role ARN: ${AWS_IAM_PRINCIPAL}${NC}"
        return 1
    fi
    export AWS_IAM_PRINCIPAL

    if [ ${#missing_vars[@]} -ne 0 ]; then
        echo -e "${RED}Error: Missing required environment variables:${NC}"
        for var in "${missing_vars[@]}"; do
            echo -e "${YELLOW}  - $var${NC}"
        done
        echo -e "\nPlease set them before running this script:"
        echo -e "${GREEN}export AWS_ACCOUNT_ID=\"123456789012\"  # Your AWS account ID"
        echo -e "export PRIMARY_REGION=\"eu-central-1\"   # Your primary region"
        echo -e "export SECONDARY_REGION=\"eu-west-1\"    # Your secondary region${NC}"
        echo -e "${YELLOW}# AWS_IAM_PRINCIPAL will be auto-detected from your current AWS identity${NC}"
        return 1
    fi

    return 0
}

# Prints the names of all test parameters in a Region, one per line
list_test_params() {
    local region=$1
    aws ssm get-parameters-by-path \
        --path "/params2env-test/" \
        --recursive \
        --region "${region}" \
        --query 'Parameters[].Name' \
        --output json 2>/dev/null | jq -r '.[]'
}

# Returns 1 if parameters are left after the cleanup
cleanup_ssm_parameters() {
    local region=$1
    echo -e "${YELLOW}Cleaning up parameters in ${region}...${NC}"

    local params
    params=$(list_test_params "${region}")
    if [ -z "$params" ]; then
        echo -e "${GREEN}No parameters found under /params2env-test/ in ${region}${NC}"
        return 0
    fi

    while IFS= read -r param; do
        echo -n "  - Deleting: $param ... "
        if aws ssm delete-parameter --name "$param" --region "${region}" 2>/dev/null; then
            echo -e "${GREEN}✓${NC}"
        else
            echo -e "${RED}✗${NC}"
        fi
    done <<< "$params"

    local remaining
    remaining=$(list_test_params "${region}")
    if [ -n "$remaining" ]; then
        echo -e "${RED}Warning: Some parameters could not be deleted in ${region}:${NC}"
        echo "$remaining"
        return 1
    fi

    echo -e "${GREEN}All parameters successfully deleted in ${region}${NC}"
}

# Runs on exit and at the end of a successful run, but cleans up only once
cleanup() {
    if [ "$CLEANUP_NEEDED" != true ]; then
        return 0
    fi
    CLEANUP_NEEDED=false

    echo -e "\n${YELLOW}Performing cleanup...${NC}"

    cleanup_ssm_parameters "${PRIMARY_REGION}" || true
    cleanup_ssm_parameters "${SECONDARY_REGION}" || true
    cleanup_iam
    rm -f ./test-string.env ./test-secure-aws.env ./test-secure-custom.env ./test-config.env ./test-github.env .params2env.yaml

    echo -e "${GREEN}Cleanup completed${NC}"
}

trap cleanup EXIT

iam_role_exists() {
    aws iam get-role --role-name params2env-test-role >/dev/null 2>&1
}

iam_policy_exists() {
    aws iam get-policy --policy-arn "${TEST_POLICY_ARN}" >/dev/null 2>&1
}

# Old resources may hold an old trust policy or KMS statement, so the run starts clean
check_existing_resources() {
    local primary_params
    primary_params=$(list_test_params "${PRIMARY_REGION}")
    local secondary_params
    secondary_params=$(list_test_params "${SECONDARY_REGION}")
    local role_exists=false
    if iam_role_exists; then
        role_exists=true
    fi
    local policy_exists=false
    if iam_policy_exists; then
        policy_exists=true
    fi

    if [ -z "$primary_params" ] && [ -z "$secondary_params" ] && [ "$role_exists" = false ] && [ "$policy_exists" = false ]; then
        return 0
    fi

    echo -e "\n${YELLOW}Found existing test resources:${NC}"
    if [ -n "$primary_params" ]; then
        echo "Parameters in ${PRIMARY_REGION}:"
        echo "$primary_params"
    fi
    if [ -n "$secondary_params" ]; then
        echo "Parameters in ${SECONDARY_REGION}:"
        echo "$secondary_params"
    fi
    if [ "$role_exists" = true ]; then
        echo "IAM role: params2env-test-role"
    fi
    if [ "$policy_exists" = true ]; then
        echo "IAM policy: ${TEST_POLICY_ARN}"
    fi
    echo
    echo -en "${WHITE}Do you want to clean up these resources before proceeding? [Y/n] ${NC}"
    read -r cleanup_response
    cleanup_response=${cleanup_response:-y}
    if [[ ! $cleanup_response =~ ^[Yy]$ ]]; then
        echo -e "${RED}Error: the tests need a clean start. Remove the resources or answer yes.${NC}"
        exit 1
    fi

    echo -e "\n${GREEN}Cleaning up existing resources...${NC}"
    local cleanup_failed=false
    cleanup_ssm_parameters "${PRIMARY_REGION}" || cleanup_failed=true
    cleanup_ssm_parameters "${SECONDARY_REGION}" || cleanup_failed=true
    cleanup_iam
    if iam_role_exists || iam_policy_exists; then
        cleanup_failed=true
    fi

    if [ "$cleanup_failed" = true ]; then
        echo -e "${RED}Error: Some resources could not be cleaned up. Please check and clean up manually before proceeding.${NC}"
        exit 1
    fi
}

create_iam_policy() {
    echo -e "\n${GREEN}=== Creating IAM Policy ===${NC}"

    # The aws/ssm key needs no statement: its key policy allows every principal in the account
    local kms_statement=""
    if [ "$USE_CUSTOM_KMS" = true ]; then
        kms_statement=',
            {
                "Effect": "Allow",
                "Action": [
                    "kms:Decrypt",
                    "kms:Encrypt",
                    "kms:GenerateDataKey"
                ],
                "Resource": [
                    "arn:aws:kms:'${PRIMARY_REGION}':'${AWS_ACCOUNT_ID}':key/'${PRIMARY_KEY_ID}'",
                    "arn:aws:kms:'${SECONDARY_REGION}':'${AWS_ACCOUNT_ID}':key/'${REPLICA_KEY_ID}'"
                ]
            }'
    fi

    local policy_document='{
        "Version": "2012-10-17",
        "Statement": [
            {
                "Effect": "Allow",
                "Action": [
                    "ssm:PutParameter",
                    "ssm:GetParameter",
                    "ssm:DeleteParameter",
                    "ssm:AddTagsToResource",
                    "ssm:RemoveTagsFromResource",
                    "ssm:ListTagsForResource"
                ],
                "Resource": [
                    "arn:aws:ssm:*:'${AWS_ACCOUNT_ID}':parameter/params2env-test/*"
                ]
            }'"${kms_statement}"'
        ]
    }'

    if ! aws iam create-policy \
        --policy-name params2env-test-policy \
        --policy-document "$policy_document" --no-cli-pager; then
        echo -e "${RED}Failed to create IAM policy${NC}"
        exit 1
    fi

    echo -e "${GREEN}Successfully created IAM policy${NC}"
}

print_resource_info() {
    echo "This script will create and manage ONLY the following AWS resources:"
    echo
    echo "1. IAM Resources:"
    echo "   - Role: params2env-test-role"
    echo "   - Policy: params2env-test-policy"
    echo "   Policy will be scoped to:"
    echo "   - SSM parameters under /params2env-test/* only"

    if [ "$USE_CUSTOM_KMS" = true ]; then
        echo "   - Using existing KMS keys:"
        echo "     Primary (${PRIMARY_REGION}): ${PRIMARY_KEY_ID}"
        echo "     Replica (${SECONDARY_REGION}): ${REPLICA_KEY_ID}"
    else
        echo "   - Using AWS managed KMS keys"
    fi

    echo
    echo "2. SSM Parameters:"
    echo "   All parameters will be created under /params2env-test/* prefix:"
    echo "   - /params2env-test/string-param"
    echo "   - /params2env-test/string-param-stdin"
    echo "   - /params2env-test/string-param-no-role"
    echo "   - /params2env-test/secure-param-aws"
    echo "   - /params2env-test/secure-param-stdin"
    if [ "$USE_CUSTOM_KMS" = true ]; then
        echo "   - /params2env-test/secure-param-custom"
    fi
    echo "   - /params2env-test/param1"
    echo "   - /params2env-test/param2"
    echo "   - /params2env-test/special-* (values with \$, backticks, quotes and newlines)"

    echo
    echo -en "${WHITE}Do you want to proceed? [y/N] ${NC}"
    read -r proceed
    if [[ ! $proceed =~ ^[Yy]$ ]]; then
        echo "Aborting."
        exit 0
    fi
}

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

find_binary() {
    local binary_path

    if [ -x "./params2env" ]; then
        binary_path="./params2env"
    else
        binary_path=$(command -v params2env 2>/dev/null)
    fi

    if [ -z "$binary_path" ]; then
        echo -e "${RED}Error: params2env binary not found in current directory or PATH${NC}"
        echo "Please ensure the binary is built and available in the current directory or PATH"
        return 1
    fi

    if [ ! -x "$binary_path" ]; then
        echo -e "${RED}Error: $binary_path is not executable${NC}"
        return 1
    fi

    echo "$binary_path"
}

create_iam_role() {
    echo -e "\n${GREEN}=== Creating IAM Role ===${NC}"

    local trust_statement
    # IAM Identity Center roles cannot be a trust policy principal. The documented way is the
    # account as principal plus an ArnLike condition on the role:
    # https://docs.aws.amazon.com/singlesignon/latest/userguide/referencingpermissionsets.html
    if [[ "$AWS_IAM_PRINCIPAL" =~ :role/(.*/)?(AWSReservedSSO_[^/]+)$ ]]; then
        local sso_role_arn="arn:aws:iam::${AWS_ACCOUNT_ID}:role/aws-reserved/sso.amazonaws.com/*${BASH_REMATCH[2]}"
        echo -e "${YELLOW}IAM Identity Center role detected, the test role trusts: ${sso_role_arn}${NC}"
        trust_statement=$(jq -n \
            --arg account "arn:aws:iam::${AWS_ACCOUNT_ID}:root" \
            --arg role "$sso_role_arn" \
            '{
                Effect: "Allow",
                Principal: { AWS: $account },
                Action: "sts:AssumeRole",
                Condition: { ArnLike: { "aws:PrincipalArn": $role } }
            }')
    else
        trust_statement=$(jq -n \
            --arg principal "$AWS_IAM_PRINCIPAL" \
            '{
                Effect: "Allow",
                Principal: { AWS: $principal },
                Action: "sts:AssumeRole"
            }')
    fi

    local trust_policy
    trust_policy=$(jq -n \
        --argjson statement "$trust_statement" \
        '{ Version: "2012-10-17", Statement: [$statement] }')

    if ! aws iam create-role \
        --role-name params2env-test-role \
        --assume-role-policy-document "$trust_policy" --no-cli-pager; then
        echo -e "${RED}Failed to create IAM role${NC}"
        exit 1
    fi

    if ! aws iam attach-role-policy \
        --role-name params2env-test-role \
        --policy-arn "${TEST_POLICY_ARN}" --no-cli-pager; then
        echo -e "${RED}Failed to attach policy to role${NC}"
        exit 1
    fi

    echo -e "${GREEN}Successfully created IAM role${NC}"
}

cleanup_iam() {
    echo -e "${YELLOW}Cleaning up IAM resources...${NC}"

    aws iam detach-role-policy \
        --role-name params2env-test-role \
        --policy-arn "${TEST_POLICY_ARN}" 2>/dev/null || true

    aws iam delete-role \
        --role-name params2env-test-role 2>/dev/null || true

    local versions
    versions=$(aws iam list-policy-versions --policy-arn "${TEST_POLICY_ARN}" --query 'Versions[?!IsDefaultVersion].VersionId' --output text 2>/dev/null || echo "")
    for version in $versions; do
        aws iam delete-policy-version --policy-arn "${TEST_POLICY_ARN}" --version-id "$version" 2>/dev/null || true
    done

    aws iam delete-policy \
        --policy-arn "${TEST_POLICY_ARN}" 2>/dev/null || true
}

configure_kms() {
    echo -e "\n${GREEN}=== KMS Configuration ===${NC}"

    if [ -z "${PRIMARY_KEY_ID:-}" ] || [ -z "${REPLICA_KEY_ID:-}" ]; then
        echo -e "${YELLOW}PRIMARY_KEY_ID and REPLICA_KEY_ID are not both set, using AWS managed keys${NC}"
        return 0
    fi

    echo "PRIMARY_KEY_ID: $PRIMARY_KEY_ID"
    echo "REPLICA_KEY_ID: $REPLICA_KEY_ID"

    if ! aws kms describe-key --key-id "$PRIMARY_KEY_ID" --region "$PRIMARY_REGION" >/dev/null 2>&1; then
        echo -e "${RED}Error: PRIMARY_KEY_ID not found or not accessible in ${PRIMARY_REGION}${NC}"
        exit 1
    fi
    if ! aws kms describe-key --key-id "$REPLICA_KEY_ID" --region "$SECONDARY_REGION" >/dev/null 2>&1; then
        echo -e "${RED}Error: REPLICA_KEY_ID not found or not accessible in ${SECONDARY_REGION}${NC}"
        exit 1
    fi

    echo -en "${WHITE}Do you want to test with these customer managed KMS keys? [Y/n] ${NC}"
    read -r use_existing_keys
    if [[ ! $use_existing_keys =~ ^[Nn]$ ]]; then
        USE_CUSTOM_KMS=true
    fi
}

echo -e "\n${GREEN}=== params2env Integration Tests ===${NC}\n"

PARAMS2ENV=$(find_binary) || exit 1
echo -e "${GREEN}Using params2env binary: $PARAMS2ENV${NC}"

# params2env loads both config files, so they would change the results.
# The local one would also be overwritten and deleted by the cleanup.
for config_file in "${HOME}/.params2env.yaml" "./.params2env.yaml"; do
    if [ -e "$config_file" ]; then
        echo -e "${RED}Error: ${config_file} exists. Move it away for the test run.${NC}"
        exit 1
    fi
done

validate_environment

TEST_ROLE_ARN="arn:aws:iam::${AWS_ACCOUNT_ID}:role/params2env-test-role"
TEST_POLICY_ARN="arn:aws:iam::${AWS_ACCOUNT_ID}:policy/params2env-test-policy"

check_existing_resources
configure_kms
print_resource_info

CLEANUP_NEEDED=true

create_iam_policy
create_iam_role

echo -e "${YELLOW}Waiting for IAM role to be ready...${NC}"
sleep 10

echo -e "\n${GREEN}=== Testing String Parameters ===${NC}"

run_cmd "$PARAMS2ENV create --path '/params2env-test/string-param' --value 'test-value-1' --type 'String' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
    "Create String parameter (with role, --value flag)"

check_env_read "Read String parameter (with role)" STRING_PARAM 'test-value-1' \
    --path /params2env-test/string-param --region "${PRIMARY_REGION}" --role "${TEST_ROLE_ARN}"

run_cmd "echo 'test-value-stdin' | $PARAMS2ENV create --path '/params2env-test/string-param-stdin' --type 'String' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
    "Create String parameter (with role, via stdin)"

check_env_read "Read String parameter created via stdin" STRING_PARAM_STDIN 'test-value-stdin' \
    --path /params2env-test/string-param-stdin --region "${PRIMARY_REGION}" --role "${TEST_ROLE_ARN}"

run_cmd "$PARAMS2ENV create --path '/params2env-test/string-param-no-role' --value 'test-value-1' --type 'String' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Create String parameter (without role)"

check_env_read "Read String parameter (without role)" STRING_PARAM_NO_ROLE 'test-value-1' \
    --path /params2env-test/string-param-no-role --region "${PRIMARY_REGION}"

check_env_read "Read String parameter (custom env name)" TEST_STRING_PARAM 'test-value-1' \
    --path /params2env-test/string-param --env TEST_STRING_PARAM --region "${PRIMARY_REGION}"

check_env_read "Read String parameter (with prefix)" TEST_STRING_PARAM 'test-value-1' \
    --path /params2env-test/string-param --env-prefix TEST --region "${PRIMARY_REGION}"

check_env_file_read "Read String parameter (to file)" ./test-string.env STRING_PARAM 'test-value-1' \
    --path /params2env-test/string-param --region "${PRIMARY_REGION}"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/string-param' --value 'test-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify String parameter"

check_env_read "Read modified String parameter (replica Region)" STRING_PARAM 'test-value-2' \
    --path /params2env-test/string-param --region "${SECONDARY_REGION}"

echo -e "\n${GREEN}=== Testing SecureString Parameters (AWS Managed Key) ===${NC}"

run_cmd "$PARAMS2ENV create --path '/params2env-test/secure-param-aws' --value 'secure-value-1' --type 'SecureString' --kms 'alias/aws/ssm' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Create SecureString parameter (AWS managed key, --value flag)"

run_cmd "echo 'secure-stdin-value' | $PARAMS2ENV create --path '/params2env-test/secure-param-stdin' --type 'SecureString' --kms 'alias/aws/ssm' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Create SecureString parameter (AWS managed key, via stdin)"

check_env_read "Read SecureString parameter created via stdin" SECURE_PARAM_STDIN 'secure-stdin-value' \
    --path /params2env-test/secure-param-stdin --region "${PRIMARY_REGION}"

check_env_read "Read SecureString parameter (default output)" SECURE_PARAM_AWS 'secure-value-1' \
    --path /params2env-test/secure-param-aws --region "${PRIMARY_REGION}"

check_env_file_read "Read SecureString parameter (to file)" ./test-secure-aws.env SECURE_PARAM_AWS 'secure-value-1' \
    --path /params2env-test/secure-param-aws --region "${PRIMARY_REGION}"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/secure-param-aws' --value 'secure-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify SecureString parameter (--value flag)"

check_env_read "Read modified SecureString parameter (replica Region)" SECURE_PARAM_AWS 'secure-value-2' \
    --path /params2env-test/secure-param-aws --region "${SECONDARY_REGION}"

run_cmd "echo 'modified-via-stdin' | $PARAMS2ENV modify --path '/params2env-test/secure-param-stdin' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify SecureString parameter (via stdin)"

check_env_read "Read SecureString parameter modified via stdin (replica Region)" SECURE_PARAM_STDIN 'modified-via-stdin' \
    --path /params2env-test/secure-param-stdin --region "${SECONDARY_REGION}"

if [ "$USE_CUSTOM_KMS" = true ]; then
    echo -e "\n${GREEN}=== Testing SecureString Parameters (Customer Managed Key) ===${NC}"

    # With the test role, so the KMS statement of the test policy is tested too.
    # One create per Region, so single-Region keys work too (no --replica).
    run_cmd "$PARAMS2ENV create --path '/params2env-test/secure-param-custom' --value 'secure-value-1' --type 'SecureString' --kms 'arn:aws:kms:${PRIMARY_REGION}:${AWS_ACCOUNT_ID}:key/${PRIMARY_KEY_ID}' --region '${PRIMARY_REGION}' --role '${TEST_ROLE_ARN}'" \
        "Create SecureString parameter (custom key, primary Region)"

    run_cmd "$PARAMS2ENV create --path '/params2env-test/secure-param-custom' --value 'secure-value-1' --type 'SecureString' --kms 'arn:aws:kms:${SECONDARY_REGION}:${AWS_ACCOUNT_ID}:key/${REPLICA_KEY_ID}' --region '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
        "Create SecureString parameter (custom key, secondary Region)"

    check_env_read "Read SecureString parameter (custom key)" SECURE_PARAM_CUSTOM 'secure-value-1' \
        --path /params2env-test/secure-param-custom --region "${PRIMARY_REGION}" --role "${TEST_ROLE_ARN}"

    check_env_file_read "Read SecureString parameter (custom key, to file)" ./test-secure-custom.env SECURE_PARAM_CUSTOM 'secure-value-1' \
        --path /params2env-test/secure-param-custom --region "${PRIMARY_REGION}" --role "${TEST_ROLE_ARN}"

    run_cmd "$PARAMS2ENV modify --path '/params2env-test/secure-param-custom' --value 'secure-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
        "Modify SecureString parameter (custom key)"

    check_env_read "Read modified SecureString parameter (custom key, replica Region)" SECURE_PARAM_CUSTOM 'secure-value-2' \
        --path /params2env-test/secure-param-custom --region "${SECONDARY_REGION}" --role "${TEST_ROLE_ARN}"
fi

echo -e "\n${GREEN}=== Testing Special Values ===${NC}"

# One parameter per value, read in both formats. No eval, so values reach params2env unchanged.
special_names=(dollar backtick quotes multiline mixed)
# shellcheck disable=SC2016 # the values must not expand
special_values=(
    'cost $HOME ${PATH} $(id)'
    'run `id` now'
    "it's \"quoted\""
    $'line one\nline two\nline three'
    $'all $HOME `id`\nit\'s "quoted"\n\\ end'
)
for i in "${!special_names[@]}"; do
    special_path="/params2env-test/special-${special_names[$i]}"
    special_value=${special_values[$i]}

    run_args "Create SecureString parameter (${special_names[$i]})" \
        "$PARAMS2ENV" create --path "$special_path" --value "$special_value" \
        --type SecureString --kms alias/aws/ssm --region "${PRIMARY_REGION}"

    check_env_read "Read ${special_names[$i]} value (env)" SPECIAL_VALUE "$special_value" \
        --path "$special_path" --env SPECIAL_VALUE --region "${PRIMARY_REGION}"

    check_github_env_read "Read ${special_names[$i]} value (github-env)" ./test-github.env SPECIAL_VALUE "$special_value" \
        --path "$special_path" --env SPECIAL_VALUE --region "${PRIMARY_REGION}"
done

# printf adds one trailing newline, which create removes from piped input (C1)
multiline_value=${special_values[3]}
echo "Running: Create SecureString parameter (multiline, via stdin)"
if printf '%s\n' "$multiline_value" | "$PARAMS2ENV" create --path /params2env-test/special-stdin \
    --type SecureString --kms alias/aws/ssm --region "${PRIMARY_REGION}"; then
    echo -e "${GREEN}✓ Success${NC}"
else
    echo -e "${RED}✗ Failed${NC}"
    exit 1
fi

check_env_read "Read multiline value created via stdin (env)" SPECIAL_VALUE "$multiline_value" \
    --path /params2env-test/special-stdin --env SPECIAL_VALUE --region "${PRIMARY_REGION}"

check_github_env_read "Read multiline value created via stdin (github-env)" ./test-github.env SPECIAL_VALUE "$multiline_value" \
    --path /params2env-test/special-stdin --env SPECIAL_VALUE --region "${PRIMARY_REGION}"

echo -e "\n${GREEN}=== Testing Configuration File ===${NC}"

# Written here, so the tests above run without config
cat > .params2env.yaml << EOF
region: ${PRIMARY_REGION}
replica: ${SECONDARY_REGION}
role: ${TEST_ROLE_ARN}
env_prefix: TEST
upper: true
params:
  - name: /params2env-test/param1
    env: PARAM_ONE
    region: ${PRIMARY_REGION}
  - name: /params2env-test/param2
    env: PARAM_TWO
    region: ${SECONDARY_REGION}
EOF

run_cmd "$PARAMS2ENV create --path '/params2env-test/param1' --value 'config-value-1' --type 'String'" \
    "Create first parameter from config"

run_cmd "$PARAMS2ENV create --path '/params2env-test/param2' --value 'config-value-2' --type 'String'" \
    "Create second parameter from config"

check_env_read "Read all parameters from config (first)" PARAM_ONE 'config-value-1'
check_env_read "Read all parameters from config (second)" PARAM_TWO 'config-value-2'

check_env_file_read "Read all parameters to file (first)" ./test-config.env PARAM_ONE 'config-value-1'
check_env_file_read "Read all parameters to file (second)" ./test-config.env PARAM_TWO 'config-value-2'

run_cmd "$PARAMS2ENV modify --path '/params2env-test/param1' --value 'config-value-1-modified'" \
    "Modify first parameter"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/param2' --value 'config-value-2-modified'" \
    "Modify second parameter"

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

echo -e "\n${GREEN}=== Testing Error Scenarios ===${NC}"

run_cmd_expect_fail "$PARAMS2ENV read --path '/params2env-test/nonexistent-param' --region '${PRIMARY_REGION}'" \
    "Read non-existent parameter (should fail)"

run_cmd_expect_fail "$PARAMS2ENV modify --path '/params2env-test/nonexistent-param' --value 'test' --region '${PRIMARY_REGION}'" \
    "Modify non-existent parameter (should fail)"

run_cmd_expect_fail "$PARAMS2ENV delete --path '/params2env-test/nonexistent-param' --region '${PRIMARY_REGION}'" \
    "Delete non-existent parameter (should fail)"

run_cmd_expect_fail "$PARAMS2ENV read --path '/params2env-test/string-param' --region '${PRIMARY_REGION}' --role 'arn:aws:iam::${AWS_ACCOUNT_ID}:role/nonexistent-role'" \
    "Read with invalid IAM role (should fail)"

echo -n "Testing parameter value size limit (should fail): "
echo "Creating parameter with >4KB value"
large_value=$(printf 'A%.0s' {1..5000})
if $PARAMS2ENV create --path '/params2env-test/large-param' --value "$large_value" --type 'String' --region "${PRIMARY_REGION}" >/dev/null 2>&1; then
    echo -e "${RED}✗ Failed - should have failed but succeeded${NC}"
    $PARAMS2ENV delete --path '/params2env-test/large-param' --region "${PRIMARY_REGION}" >/dev/null 2>&1 || true
else
    echo -e "${GREEN}✓ Success - correctly failed as expected${NC}"
fi

run_cmd_expect_fail "$PARAMS2ENV create --path 'invalid-path-no-slash' --value 'test' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with invalid path format (should fail)"

run_cmd_expect_fail "$PARAMS2ENV create --path '/params2env-test/param with spaces' --value 'test' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with spaces in path (should fail)"

run_cmd_expect_fail "$PARAMS2ENV create --path '/params2env-test/invalid-kms-test' --value 'test' --type 'SecureString' --kms 'arn:aws:kms:${PRIMARY_REGION}:${AWS_ACCOUNT_ID}:key/invalid-key-id' --region '${PRIMARY_REGION}'" \
    "Create SecureString with invalid KMS key (should fail)"

run_cmd_expect_fail "$PARAMS2ENV create --path '/params2env-test/invalid-region-test' --value 'test' --type 'String' --region 'invalid-region-123'" \
    "Create parameter with invalid region (should fail)"

run_cmd_expect_fail "$PARAMS2ENV create --path '/params2env-test/empty-value' --value '' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with empty value (should fail)"

long_param_name="/params2env-test/$(printf 'a%.0s' {1..2000})"
run_cmd_expect_fail "$PARAMS2ENV create --path '$long_param_name' --value 'test' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with very long name (should fail)"

echo -e "\n${GREEN}=== Testing Delete ===${NC}"

for param in "/params2env-test/string-param" "/params2env-test/string-param-stdin" "/params2env-test/string-param-no-role" "/params2env-test/secure-param-aws" "/params2env-test/secure-param-stdin" "/params2env-test/param1" "/params2env-test/param2"; do
    run_cmd "$PARAMS2ENV delete --path '$param' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
        "Delete parameter: $param" || true
done

# Special values exist only in the primary Region
for name in "${special_names[@]}" stdin; do
    run_cmd "$PARAMS2ENV delete --path '/params2env-test/special-${name}' --region '${PRIMARY_REGION}'" \
        "Delete parameter: /params2env-test/special-${name}" || true
done

if [ "$USE_CUSTOM_KMS" = true ]; then
    run_cmd "$PARAMS2ENV delete --path '/params2env-test/secure-param-custom' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
        "Delete SecureString parameter (custom key)" || true
fi

cleanup

echo -e "\n${GREEN}Integration tests completed!${NC}"
