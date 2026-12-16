// SPDX-FileCopyrightText: 2025 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/wombelix/params2env/internal/validation"
)

// resolveRegion returns region, or AWS_REGION when region is empty.
func resolveRegion(region string) (string, error) {
	if region != "" {
		return region, nil
	}

	envRegion := os.Getenv("AWS_REGION")
	if envRegion == "" {
		return "", errors.New("AWS region must be specified via --region, config file, or AWS_REGION environment variable")
	}

	err := validation.ValidateRegion(envRegion)
	if err != nil {
		return "", fmt.Errorf("invalid AWS_REGION environment variable: %w", err)
	}
	return envRegion, nil
}

// readFromStdin reads one line from stdin without its line ending.
func readFromStdin() (string, error) {
	reader := bufio.NewReader(os.Stdin)
	value, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("failed to read from stdin: %w", err)
	}
	value = strings.TrimSuffix(value, "\n")
	value = strings.TrimSuffix(value, "\r")
	return value, nil
}
