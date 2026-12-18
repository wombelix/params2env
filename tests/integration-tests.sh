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
IAM_RESOURCES_CREATED=false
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

        local current_identity
        if ! current_identity=$(aws sts get-caller-identity --query 'Arn' --output text 2>/dev/null); then
            echo -e "${RED}Error: Failed to get current AWS identity. Please ensure AWS credentials are configured.${NC}"
            return 1
        fi

        echo -e "${YELLOW}Current identity: $current_identity${NC}"

        if [[ $current_identity =~ ^arn:aws:sts::[0-9]{12}:assumed-role/([^/]+)/ ]]; then
            local role_name="${BASH_REMATCH[1]}"
            local account_id
            account_id=$(echo "$current_identity" | cut -d: -f5)
            AWS_IAM_PRINCIPAL="arn:aws:iam::${account_id}:role/${role_name}"
            echo -e "${GREEN}Auto-detected IAM principal: ${AWS_IAM_PRINCIPAL}${NC}"
        elif [[ $current_identity =~ ^arn:aws:iam::[0-9]{12}:(user|role)/ ]]; then
            AWS_IAM_PRINCIPAL="$current_identity"
            echo -e "${GREEN}Auto-detected IAM principal: ${AWS_IAM_PRINCIPAL}${NC}"
        else
            echo -e "${RED}Error: Unable to determine IAM principal from current identity${NC}"
            echo -e "${YELLOW}Current identity: $current_identity${NC}"
            echo -e "${YELLOW}Please set AWS_IAM_PRINCIPAL manually to a valid IAM user or role ARN${NC}"
            return 1
        fi

        export AWS_IAM_PRINCIPAL
    else
        if [[ $AWS_IAM_PRINCIPAL =~ ^arn:aws:sts::[0-9]{12}:assumed-role/([^/]+)/ ]]; then
            local role_name="${BASH_REMATCH[1]}"
            local account_id
            account_id=$(echo "$AWS_IAM_PRINCIPAL" | cut -d: -f5)
            AWS_IAM_PRINCIPAL="arn:aws:iam::${account_id}:role/${role_name}"
            echo -e "${YELLOW}Converting assumed role to base role ARN: ${AWS_IAM_PRINCIPAL}${NC}"
        elif ! [[ $AWS_IAM_PRINCIPAL =~ ^arn:aws:iam::[0-9]{12}:(user|role)/.+ ]]; then
            echo -e "${RED}Error: AWS_IAM_PRINCIPAL must be a valid IAM ARN${NC}"
            return 1
        fi
    fi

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

cleanup_ssm_parameters() {
    local region=$1
    echo -e "${YELLOW}Cleaning up parameters in ${region}...${NC}"

    local params_json
    params_json=$(aws ssm get-parameters-by-path \
        --path "/params2env-test/" \
        --recursive \
        --region "${region}" \
        --query 'Parameters[].Name' \
        --output json 2>/dev/null)

    if [ -n "$params_json" ] && [ "$params_json" != "[]" ]; then
        while IFS= read -r param; do
            if [ -n "$param" ]; then
                echo -n "  - Deleting: $param ... "
                if aws ssm delete-parameter --name "$param" --region "${region}" 2>/dev/null; then
                    echo -e "${GREEN}✓${NC}"
                else
                    echo -e "${RED}✗${NC}"
                fi
            fi
        done < <(echo "$params_json" | jq -r '.[]')

        local remaining_json
        remaining_json=$(aws ssm get-parameters-by-path \
            --path "/params2env-test/" \
            --recursive \
            --region "${region}" \
            --query 'Parameters[].Name' \
            --output json 2>/dev/null)

        if [ -n "$remaining_json" ] && [ "$remaining_json" != "[]" ]; then
            echo -e "${RED}Warning: Some parameters could not be deleted in ${region}:${NC}"
            echo "$remaining_json" | jq -r '.[]'
        else
            echo -e "${GREEN}All parameters successfully deleted in ${region}${NC}"
        fi
    else
        echo -e "${GREEN}No parameters found under /params2env-test/ in ${region}${NC}"
    fi
}

cleanup() {
    if [ "$CLEANUP_NEEDED" = true ]; then
        echo -e "\n${YELLOW}Performing cleanup due to script interruption...${NC}"

        cleanup_ssm_parameters "${PRIMARY_REGION}"
        cleanup_ssm_parameters "${SECONDARY_REGION}"

        if [ "$IAM_RESOURCES_CREATED" = true ]; then
            cleanup_iam || true
        fi

        rm -f ./test-string.env ./test-secure-aws.env ./test-secure-custom.env ./test-config.env .params2env.yaml .params2env.yaml.template || true

        echo -e "${GREEN}Cleanup completed${NC}"
    fi
}

trap cleanup EXIT

check_existing_resources() {
    local found_resources=()

    local primary_json
    primary_json=$(aws ssm get-parameters-by-path \
        --path "/params2env-test/" \
        --recursive \
        --region "${PRIMARY_REGION}" \
        --query 'Parameters[].Name' \
        --output json 2>/dev/null)

    if [ -n "$primary_json" ] && [ "$primary_json" != "[]" ]; then
        found_resources+=("SSM Parameters in ${PRIMARY_REGION} under /params2env-test/")
        while IFS= read -r param; do
            if [ -n "$param" ]; then
                found_resources+=("  - ${param}")
            fi
        done < <(echo "$primary_json" | jq -r '.[]')
    fi

    local secondary_json
    secondary_json=$(aws ssm get-parameters-by-path \
        --path "/params2env-test/" \
        --recursive \
        --region "${SECONDARY_REGION}" \
        --query 'Parameters[].Name' \
        --output json 2>/dev/null)

    if [ -n "$secondary_json" ] && [ "$secondary_json" != "[]" ]; then
        found_resources+=("SSM Parameters in ${SECONDARY_REGION} under /params2env-test/")
        while IFS= read -r param; do
            if [ -n "$param" ]; then
                found_resources+=("  - ${param}")
            fi
        done < <(echo "$secondary_json" | jq -r '.[]')
    fi

    if [ ${#found_resources[@]} -gt 0 ]; then
        echo -e "\n${YELLOW}Found existing test resources:${NC}"
        printf '%s\n' "${found_resources[@]}"
        echo
        echo -en "${WHITE}Do you want to clean up these resources before proceeding? [Y/n] ${NC}"
        read -r cleanup_response
        cleanup_response=${cleanup_response:-y}
        if [[ "$cleanup_response" =~ ^[Yy]$ ]]; then
            cleanup_existing_resources

            local remaining_primary
            remaining_primary=$(aws ssm get-parameters-by-path --path "/params2env-test/" --recursive --region "${PRIMARY_REGION}" --query 'Parameters[].Name' --output json 2>/dev/null)
            local remaining_secondary
            remaining_secondary=$(aws ssm get-parameters-by-path --path "/params2env-test/" --recursive --region "${SECONDARY_REGION}" --query 'Parameters[].Name' --output json 2>/dev/null)

            if { [ -n "$remaining_primary" ] && [ "$remaining_primary" != "[]" ]; } || { [ -n "$remaining_secondary" ] && [ "$remaining_secondary" != "[]" ]; }; then
                echo -e "${RED}Error: Some resources could not be cleaned up. Please check and clean up manually before proceeding.${NC}"
                exit 1
            fi
        fi
    fi
}

cleanup_existing_resources() {
    echo -e "\n${GREEN}Cleaning up existing resources...${NC}"

    cleanup_ssm_parameters "${PRIMARY_REGION}"
    cleanup_ssm_parameters "${SECONDARY_REGION}"

    if aws iam get-policy --policy-arn "arn:aws:iam::${AWS_ACCOUNT_ID}:policy/params2env-test-policy" >/dev/null 2>&1; then
        echo "Cleaning up IAM policy..."
        cleanup_iam
    fi
}

create_iam_policy() {
    echo -e "\n${GREEN}=== Creating IAM Policy ===${NC}"

    if aws iam get-policy --policy-arn "arn:aws:iam::${AWS_ACCOUNT_ID}:policy/params2env-test-policy" >/dev/null 2>&1; then
        echo -e "${YELLOW}Policy params2env-test-policy already exists, reusing existing policy${NC}"
        return 0
    fi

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

# shellcheck disable=SC2120
print_resource_info() {
    if [ "$#" -gt 0 ]; then
        echo "Warning: print_resource_info doesn't take any arguments" >&2
        return 1
    fi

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

    echo -n "Running: $description"
    echo "$cmd"

    if eval "$cmd"; then
        echo -e "${GREEN}✓ Success${NC}"
        return 0
    else
        echo -e "${RED}✗ Failed${NC}"
        return 1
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

    if aws iam get-role --role-name params2env-test-role >/dev/null 2>&1; then
        echo -e "${YELLOW}Role params2env-test-role already exists, reusing existing role${NC}"
        return 0
    fi

    local trust_policy
    local formatted_principal="$AWS_IAM_PRINCIPAL"
    # IAM Identity Center roles cannot be a trust policy principal, the account must be used:
    # https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_elements_principal.html
    if [[ "$AWS_IAM_PRINCIPAL" =~ ^arn:aws:iam::[0-9]{12}:role/AWSReservedSSO_ ]]; then
        formatted_principal="arn:aws:iam::${AWS_ACCOUNT_ID}:root"
        echo -e "${YELLOW}IAM Identity Center role detected: the test role trusts the whole account ${AWS_ACCOUNT_ID}${NC}"
        echo -e "${YELLOW}Every principal in the account with sts:AssumeRole permission can assume params2env-test-role${NC}"
    fi

    trust_policy=$(jq -n \
        --arg principal "$formatted_principal" \
        '{
            Version: "2012-10-17",
            Statement: [{
                Effect: "Allow",
                Principal: {
                    AWS: $principal
                },
                Action: "sts:AssumeRole"
            }]
        }')

    if ! aws iam create-role \
        --role-name params2env-test-role \
        --assume-role-policy-document "$trust_policy" --no-cli-pager; then
        echo -e "${RED}Failed to create IAM role${NC}"
        exit 1
    fi

    if ! aws iam attach-role-policy \
        --role-name params2env-test-role \
        --policy-arn "arn:aws:iam::${AWS_ACCOUNT_ID}:policy/params2env-test-policy" --no-cli-pager; then
        echo -e "${RED}Failed to attach policy to role${NC}"
        exit 1
    fi

    echo -e "${GREEN}Successfully created IAM role${NC}"
}

cleanup_iam() {
    echo -e "${YELLOW}Cleaning up IAM resources...${NC}"

    aws iam detach-role-policy \
        --role-name params2env-test-role \
        --policy-arn "arn:aws:iam::${AWS_ACCOUNT_ID}:policy/params2env-test-policy" 2>/dev/null || true

    aws iam delete-role \
        --role-name params2env-test-role 2>/dev/null || true

    policy_arn="arn:aws:iam::${AWS_ACCOUNT_ID}:policy/params2env-test-policy"
    versions=$(aws iam list-policy-versions --policy-arn "$policy_arn" --query 'Versions[?!IsDefaultVersion].VersionId' --output text 2>/dev/null || echo "")
    for version in $versions; do
        aws iam delete-policy-version --policy-arn "$policy_arn" --version-id "$version" 2>/dev/null || true
    done

    aws iam delete-policy \
        --policy-arn "$policy_arn" 2>/dev/null || true
}

# shellcheck disable=SC2120
configure_kms() {
    if [ "$#" -gt 0 ]; then
        echo "Warning: configure_kms doesn't take any arguments" >&2
        return 1
    fi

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

validate_environment
check_existing_resources

# shellcheck disable=SC2119
configure_kms

# shellcheck disable=SC2119
print_resource_info

CLEANUP_NEEDED=true

create_iam_policy
create_iam_role

IAM_RESOURCES_CREATED=true

echo -e "${YELLOW}Waiting for IAM role to be ready...${NC}"
sleep 10

echo -e "\n${GREEN}=== Creating Test Configuration ===${NC}"

cat > .params2env.yaml.template << EOF
region: ${PRIMARY_REGION}
replica: ${SECONDARY_REGION}
role: arn:aws:iam::${AWS_ACCOUNT_ID}:role/params2env-test-role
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

envsubst < .params2env.yaml.template > .params2env.yaml

echo -e "\n${GREEN}=== Testing String Parameters ===${NC}"

run_cmd "$PARAMS2ENV create --path '/params2env-test/string-param' --value 'test-value-1' --type 'String' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role 'arn:aws:iam::${AWS_ACCOUNT_ID}:role/params2env-test-role'" \
    "Create String parameter (with role, --value flag)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/string-param' --region '${PRIMARY_REGION}' --role 'arn:aws:iam::${AWS_ACCOUNT_ID}:role/params2env-test-role'" \
    "Read String parameter (with role)"

run_cmd "echo 'test-value-stdin' | $PARAMS2ENV create --path '/params2env-test/string-param-stdin' --type 'String' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role 'arn:aws:iam::${AWS_ACCOUNT_ID}:role/params2env-test-role'" \
    "Create String parameter (with role, via stdin)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/string-param-stdin' --region '${PRIMARY_REGION}' --role 'arn:aws:iam::${AWS_ACCOUNT_ID}:role/params2env-test-role'" \
    "Read String parameter created via stdin"

run_cmd "$PARAMS2ENV create --path '/params2env-test/string-param-no-role' --value 'test-value-1' --type 'String' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Create String parameter (without role)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/string-param-no-role' --region '${PRIMARY_REGION}'" \
    "Read String parameter (without role)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/string-param' --env 'TEST_STRING_PARAM' --region '${PRIMARY_REGION}'" \
    "Read String parameter (custom env name)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/string-param' --env-prefix 'TEST' --region '${PRIMARY_REGION}'" \
    "Read String parameter (with prefix)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/string-param' --file './test-string.env' --region '${PRIMARY_REGION}'" \
    "Read String parameter (to file)"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/string-param' --value 'test-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify String parameter"

echo -e "\n${GREEN}=== Testing SecureString Parameters (AWS Managed Key) ===${NC}"

run_cmd "$PARAMS2ENV create --path '/params2env-test/secure-param-aws' --value 'secure-value-1' --type 'SecureString' --kms 'alias/aws/ssm' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Create SecureString parameter (AWS managed key, --value flag)"

run_cmd "echo 'secure-stdin-value' | $PARAMS2ENV create --path '/params2env-test/secure-param-stdin' --type 'SecureString' --kms 'alias/aws/ssm' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Create SecureString parameter (AWS managed key, via stdin)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/secure-param-stdin' --region '${PRIMARY_REGION}'" \
    "Read SecureString parameter created via stdin"

run_cmd "$PARAMS2ENV read --path '/params2env-test/secure-param-aws' --region '${PRIMARY_REGION}'" \
    "Read SecureString parameter (default output)"

run_cmd "$PARAMS2ENV read --path '/params2env-test/secure-param-aws' --file './test-secure-aws.env' --region '${PRIMARY_REGION}'" \
    "Read SecureString parameter (to file)"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/secure-param-aws' --value 'secure-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify SecureString parameter (--value flag)"

run_cmd "echo 'modified-via-stdin' | $PARAMS2ENV modify --path '/params2env-test/secure-param-stdin' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify SecureString parameter (via stdin)"

if [ "$USE_CUSTOM_KMS" = true ]; then
    echo -e "\n${GREEN}=== Testing SecureString Parameters (Customer Managed Key) ===${NC}"

    # One create per Region, so single-Region keys work too (no --replica)
    run_cmd "$PARAMS2ENV create --path '/params2env-test/secure-param-custom' --value 'secure-value-1' --type 'SecureString' --kms 'arn:aws:kms:${PRIMARY_REGION}:${AWS_ACCOUNT_ID}:key/${PRIMARY_KEY_ID}' --region '${PRIMARY_REGION}'" \
        "Create SecureString parameter (custom key, primary Region)"

    run_cmd "$PARAMS2ENV create --path '/params2env-test/secure-param-custom' --value 'secure-value-1' --type 'SecureString' --kms 'arn:aws:kms:${SECONDARY_REGION}:${AWS_ACCOUNT_ID}:key/${REPLICA_KEY_ID}' --region '${SECONDARY_REGION}'" \
        "Create SecureString parameter (custom key, secondary Region)"

    run_cmd "$PARAMS2ENV read --path '/params2env-test/secure-param-custom' --region '${PRIMARY_REGION}'" \
        "Read SecureString parameter (default output)"

    run_cmd "$PARAMS2ENV read --path '/params2env-test/secure-param-custom' --file './test-secure-custom.env' --region '${PRIMARY_REGION}'" \
        "Read SecureString parameter (to file)"

    run_cmd "$PARAMS2ENV modify --path '/params2env-test/secure-param-custom' --value 'secure-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
        "Modify SecureString parameter"
fi

echo -e "\n${GREEN}=== Testing Configuration File ===${NC}"

run_cmd "$PARAMS2ENV create --path '/params2env-test/param1' --value 'config-value-1' --type 'String'" \
    "Create first parameter from config"

run_cmd "$PARAMS2ENV create --path '/params2env-test/param2' --value 'config-value-2' --type 'String'" \
    "Create second parameter from config"

run_cmd "$PARAMS2ENV read" \
    "Read all parameters from config"

run_cmd "$PARAMS2ENV read --file './test-config.env'" \
    "Read all parameters to file"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/param1' --value 'config-value-1-modified'" \
    "Modify first parameter"

run_cmd "$PARAMS2ENV modify --path '/params2env-test/param2' --value 'config-value-2-modified'" \
    "Modify second parameter"

run_cmd_expect_fail() {
    local cmd=$1
    local description=$2

    echo -n "Running: $description"
    echo "$cmd"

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

special_chars_value='value with special chars: !@#$%^&*(){}[]|\:;"<>?,./'
run_cmd "$PARAMS2ENV create --path '/params2env-test/special-chars' --value '$special_chars_value' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with special characters"

run_cmd "$PARAMS2ENV read --path '/params2env-test/special-chars' --region '${PRIMARY_REGION}'" \
    "Read parameter with special characters"

run_cmd_expect_fail "$PARAMS2ENV create --path '/params2env-test/empty-value' --value '' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with empty value (should fail)"

long_param_name="/params2env-test/$(printf 'a%.0s' {1..2000})"
run_cmd_expect_fail "$PARAMS2ENV create --path '$long_param_name' --value 'test' --type 'String' --region '${PRIMARY_REGION}'" \
    "Create parameter with very long name (should fail)"

echo -e "\n${GREEN}=== Cleanup ===${NC}"

echo -e "${YELLOW}Cleaning up SSM parameters...${NC}"
for param in "/params2env-test/string-param" "/params2env-test/string-param-stdin" "/params2env-test/string-param-no-role" "/params2env-test/secure-param-aws" "/params2env-test/secure-param-stdin" "/params2env-test/param1" "/params2env-test/param2" "/params2env-test/special-chars"; do
    run_cmd "$PARAMS2ENV delete --path '$param' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
        "Delete parameter: $param" || true
done

if [ "$USE_CUSTOM_KMS" = true ]; then
    run_cmd "$PARAMS2ENV delete --path '/params2env-test/secure-param-custom' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
        "Delete SecureString parameter (custom key)" || true
fi

echo -e "\n${YELLOW}Cleaning up test files...${NC}"
rm -f ./test-string.env ./test-secure-aws.env ./test-secure-custom.env ./test-config.env .params2env.yaml .params2env.yaml.template

cleanup_iam

echo -e "\n${GREEN}Integration tests completed!${NC}"
