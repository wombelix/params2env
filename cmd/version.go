// SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"runtime/debug"
	"strings"
)

// versionInfo holds the values printed by --version.
type versionInfo struct {
	version string
	commit  string
	date    string
}

// resolveVersion returns ld unchanged when ldflags set the version.
// Otherwise it takes the version and vcs settings from the Go build info.
func resolveVersion(ld versionInfo, info *debug.BuildInfo) versionInfo {
	if ld.version != "dev" {
		return ld
	}
	if info == nil {
		return ld
	}

	result := ld
	mainVersion := info.Main.Version
	// "(devel)" is the version of a build without module version information
	if mainVersion != "" && mainVersion != "(devel)" {
		// goreleaser prints the version without the leading v
		result.version = strings.TrimPrefix(mainVersion, "v")
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			result.commit = setting.Value
		}
		if setting.Key == "vcs.time" {
			result.date = setting.Value
		}
	}

	return result
}
