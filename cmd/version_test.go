// SPDX-FileCopyrightText: 2026 Dominik Wombacher <dominik@wombacher.cc>
//
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	defaults := versionInfo{version: "dev", commit: "none", date: "unknown"}
	vcsSettings := []debug.BuildSetting{
		{Key: "vcs", Value: "git"},
		{Key: "vcs.revision", Value: "ffa01caf856b"},
		{Key: "vcs.time", Value: "2026-12-18T12:40:00Z"},
	}

	tests := []struct {
		name string
		ld   versionInfo
		info *debug.BuildInfo
		want versionInfo
	}{
		{
			name: "ldflags set",
			ld:   versionInfo{version: "1.0.0", commit: "abc", date: "2026-12-18"},
			info: &debug.BuildInfo{Main: debug.Module{Version: "v2.0.0"}},
			want: versionInfo{version: "1.0.0", commit: "abc", date: "2026-12-18"},
		},
		{
			name: "no build info",
			ld:   defaults,
			info: nil,
			want: defaults,
		},
		{
			name: "go install with module version",
			ld:   defaults,
			info: &debug.BuildInfo{Main: debug.Module{Version: "v1.0.0"}},
			want: versionInfo{version: "1.0.0", commit: "none", date: "unknown"},
		},
		{
			name: "devel version",
			ld:   defaults,
			info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: defaults,
		},
		{
			name: "empty version",
			ld:   defaults,
			info: &debug.BuildInfo{Main: debug.Module{Version: ""}},
			want: defaults,
		},
		{
			name: "local build with vcs settings",
			ld:   defaults,
			info: &debug.BuildInfo{
				Main:     debug.Module{Version: "v1.0.1-0.20261218124000-ffa01caf856b+dirty"},
				Settings: vcsSettings,
			},
			want: versionInfo{
				version: "1.0.1-0.20261218124000-ffa01caf856b+dirty",
				commit:  "ffa01caf856b",
				date:    "2026-12-18T12:40:00Z",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveVersion(tt.ld, tt.info)
			if got != tt.want {
				t.Errorf("resolveVersion() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
