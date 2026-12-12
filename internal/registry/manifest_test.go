// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"encoding/json"
	"reflect"
	"testing"
)

var dependsVersionEntry = VersionEntry{
	Depends: map[string]string{"python": "3.14"},
	Platforms: PlatformMap{
		"linux": ArchMap{
			"amd64": Artifact{
				URL:      "https://example.com/clang-22.1.3-linux-amd64.tar.xz",
				Checksum: "sha256:clang",
				Size:     1939973900,
				Strip:    1,
			},
			"arm64": Artifact{
				URL:      "https://example.com/clang-22.1.3-linux-arm64.tar.xz",
				Checksum: "sha256:clang",
				Size:     1939973771,
				Strip:    1,
			},
		},
	},
}

var noDependsVersionEntry = VersionEntry{
	Platforms: PlatformMap{
		"linux": ArchMap{
			"arm64": Artifact{
				URL:      "https://example.com/go-1.24.1-linux-arm64.tar.gz",
				Checksum: "sha256:goarm64",
				Size:     71045848,
				Strip:    1,
			},
		},
	},
}

func TestVersionEntryRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		entry VersionEntry
	}{
		{name: "with depends", entry: dependsVersionEntry},
		{name: "without depends", entry: noDependsVersionEntry},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.entry)
			if err != nil {
				t.Fatalf("marshal error: %v", err)
			}

			var got VersionEntry
			err = json.Unmarshal(data, &got)
			if err != nil {
				t.Fatalf("unmarshal error: %v", err)
			}

			if !reflect.DeepEqual(tc.entry, got) {
				t.Errorf("want: %+v got: %+v", tc.entry, got)
			}
		})
	}
}
