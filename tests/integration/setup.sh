# shellcheck shell=bash

# SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>
#
# SPDX-License-Identifier: Apache-2.0

# Setup and cleanup of the test resources, sourced by tests/integration-tests.sh.

# Asks a yes or no question. DEFAULT (y or n) applies to an empty answer.
# With ASSUME_YES=true it answers yes without asking.
confirm() {
    local prompt=$1
    local default=$2

    if [ "${ASSUME_YES:-}" = true ]; then
        echo "${prompt} y (ASSUME_YES=true)"
        return 0
    fi

    local answer
    echo -en "${WHITE}${prompt} ${NC}"
    read -r answer
    answer=${answer:-$default}
    [[ $answer =~ ^[Yy]$ ]]
}

validate_environment() {
    local missing_vars=()

    local caller_account
    if ! caller_account=$(aws sts get-caller-identity --query 'Account' --output text 2>/dev/null); then
        echo -e "${RED}Error: Failed to get current AWS identity. Please ensure AWS credentials are configured.${NC}"
        return 1
    fi
    # A set AWS_ACCOUNT_ID guards against running in the wrong account, also with ASSUME_YES
    if [ -z "${AWS_ACCOUNT_ID}" ]; then
        AWS_ACCOUNT_ID=$caller_account
        echo -e "${GREEN}AWS_ACCOUNT_ID not set, using the account of the current identity: ${AWS_ACCOUNT_ID}${NC}"
    elif [ "${AWS_ACCOUNT_ID}" != "$caller_account" ]; then
        echo -e "${RED}Error: AWS_ACCOUNT_ID is ${AWS_ACCOUNT_ID}, but the current credentials belong to account ${caller_account}${NC}"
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
        echo -e "${GREEN}export PRIMARY_REGION=\"eu-central-1\"   # Your primary region"
        echo -e "export SECONDARY_REGION=\"eu-west-1\"    # Your secondary region${NC}"
        echo -e "${YELLOW}# AWS_ACCOUNT_ID and AWS_IAM_PRINCIPAL are read from your current AWS identity${NC}"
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
    if ! confirm "Do you want to clean up these resources before proceeding? [Y/n]" y; then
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
    echo "   - /params2env-test/description-param"
    echo "   - /params2env-test/special-* (values with \$, backticks, quotes and newlines)"

    echo
    if ! confirm "Do you want to proceed? [y/N]" n; then
        echo "Aborting."
        exit 0
    fi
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

    if confirm "Do you want to test with these customer managed KMS keys? [Y/n]" y; then
        USE_CUSTOM_KMS=true
    fi
}
