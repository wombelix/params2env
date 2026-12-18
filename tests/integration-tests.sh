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

SCRIPT_DIR=$(dirname "$0")
# shellcheck source=tests/integration/setup.sh
source "${SCRIPT_DIR}/integration/setup.sh"
# shellcheck source=tests/integration/checks.sh
source "${SCRIPT_DIR}/integration/checks.sh"

trap cleanup EXIT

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

aws_key_primary=$(param_type_and_key /params2env-test/secure-param-aws "${PRIMARY_REGION}")
aws_key_replica=$(param_type_and_key /params2env-test/secure-param-aws "${SECONDARY_REGION}")

run_cmd "$PARAMS2ENV modify --path '/params2env-test/secure-param-aws' --value 'secure-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}'" \
    "Modify SecureString parameter (--value flag)"

check_type_and_key "Modify keeps type and KMS key (primary Region)" "$aws_key_primary" \
    /params2env-test/secure-param-aws "${PRIMARY_REGION}"

check_type_and_key "Modify keeps type and KMS key (replica Region)" "$aws_key_replica" \
    /params2env-test/secure-param-aws "${SECONDARY_REGION}"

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

    custom_key_primary=$(param_type_and_key /params2env-test/secure-param-custom "${PRIMARY_REGION}")
    custom_key_replica=$(param_type_and_key /params2env-test/secure-param-custom "${SECONDARY_REGION}")

    run_cmd "$PARAMS2ENV modify --path '/params2env-test/secure-param-custom' --value 'secure-value-2' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
        "Modify SecureString parameter (custom key)"

    check_type_and_key "Modify keeps type and KMS key (custom key, primary Region)" "$custom_key_primary" \
        /params2env-test/secure-param-custom "${PRIMARY_REGION}"

    check_type_and_key "Modify keeps type and KMS key (custom key, replica Region)" "$custom_key_replica" \
        /params2env-test/secure-param-custom "${SECONDARY_REGION}"

    check_env_read "Read modified SecureString parameter (custom key, replica Region)" SECURE_PARAM_CUSTOM 'secure-value-2' \
        --path /params2env-test/secure-param-custom --region "${SECONDARY_REGION}" --role "${TEST_ROLE_ARN}"
fi

echo -e "\n${GREEN}=== Testing Description ===${NC}"

# C2: modify without --description must keep the stored description
run_args "Create String parameter with description" \
    "$PARAMS2ENV" create --path /params2env-test/description-param --value 'value-1' \
    --type String --description 'params2env test description' --region "${PRIMARY_REGION}"

run_args "Modify String parameter without description" \
    "$PARAMS2ENV" modify --path /params2env-test/description-param --value 'value-2' --region "${PRIMARY_REGION}"

echo "Running: Modify keeps the description"
compare_value 'params2env test description' \
    "$(param_description /params2env-test/description-param "${PRIMARY_REGION}")"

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

# The config sets a replica, which would break deletes of single-Region parameters below
rm -f .params2env.yaml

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

# Flat names are valid (C9), so the invalid path has a '/' but no leading '/'
run_cmd_expect_fail "$PARAMS2ENV create --path 'params2env-test/no-leading-slash' --value 'test' --type 'String' --region '${PRIMARY_REGION}'" \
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
        "Delete parameter: $param"
done

# The special values and the description parameter exist only in the primary Region
for name in "${special_names[@]}" stdin; do
    run_cmd "$PARAMS2ENV delete --path '/params2env-test/special-${name}' --region '${PRIMARY_REGION}'" \
        "Delete parameter: /params2env-test/special-${name}"
done

run_cmd "$PARAMS2ENV delete --path '/params2env-test/description-param' --region '${PRIMARY_REGION}'" \
    "Delete parameter: /params2env-test/description-param"

if [ "$USE_CUSTOM_KMS" = true ]; then
    run_cmd "$PARAMS2ENV delete --path '/params2env-test/secure-param-custom' --region '${PRIMARY_REGION}' --replica '${SECONDARY_REGION}' --role '${TEST_ROLE_ARN}'" \
        "Delete SecureString parameter (custom key)"
fi

cleanup

echo -e "\n${GREEN}Integration tests completed!${NC}"
