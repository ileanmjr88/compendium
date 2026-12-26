// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package lockfile

import (
	"slices"
	"testing"

	"github.com/ileanmjr88/compendium/internal/config"
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name           string
		intent         config.Config
		resolved       *Lockfile
		digests        map[string]string
		platform, arch string
		want           []Change
	}{
		{
			// Specs match AND the current platform is already covered → no change.
			name:     "no changes",
			platform: "linux",
			arch:     "amd64",
			intent: config.Config{
				Languages: config.Languages{"go": "1.22"},
				Tools:     config.Tools{"ripgrep": "14"},
				Packages:  config.Packages{"pip": "requirements.txt"},
			},
			resolved: &Lockfile{
				Languages: []Entry{{Name: "go", Spec: "1.22", Artifacts: []Artifact{{Platform: "linux", Arch: "amd64"}}}},
				Tools:     []Entry{{Name: "ripgrep", Spec: "14", Artifacts: []Artifact{{Platform: "linux", Arch: "amd64"}}}},
				Packages:  PackagesSection{Lockfiles: []EcoLockRef{{Ecosystem: "pip", Path: "requirements.txt"}}},
			},
			want: nil,
		},
		{
			// Spec matches but the lock has no artifact for this platform → union it in.
			name:     "language platform missing",
			platform: "linux",
			arch:     "amd64",
			intent:   config.Config{Languages: config.Languages{"go": "1.22"}},
			resolved: &Lockfile{Languages: []Entry{{Name: "go", Spec: "1.22", Artifacts: []Artifact{{Platform: "darwin", Arch: "arm64"}}}}},
			want:     []Change{{Name: "go", Section: SectionLanguage, Kind: PlatformMissing, NewSpec: "1.22"}},
		},
		{
			name:     "language added",
			intent:   config.Config{Languages: config.Languages{"go": "1.22"}},
			resolved: &Lockfile{},
			want:     []Change{{Name: "go", Section: SectionLanguage, Kind: Added, NewSpec: "1.22"}},
		},
		{
			name:     "language removed",
			intent:   config.Config{},
			resolved: &Lockfile{Languages: []Entry{{Name: "go", Spec: "1.22"}}},
			want:     []Change{{Name: "go", Section: SectionLanguage, Kind: Removed, OldSpec: "1.22"}},
		},
		{
			name:     "language spec changed",
			intent:   config.Config{Languages: config.Languages{"go": "1.23"}},
			resolved: &Lockfile{Languages: []Entry{{Name: "go", Spec: "1.22"}}},
			want:     []Change{{Name: "go", Section: SectionLanguage, Kind: SpecChanged, OldSpec: "1.22", NewSpec: "1.23"}},
		},
		{
			name:     "tool added",
			intent:   config.Config{Tools: config.Tools{"ripgrep": "14"}},
			resolved: &Lockfile{},
			want:     []Change{{Name: "ripgrep", Section: SectionTool, Kind: Added, NewSpec: "14"}},
		},
		{
			name:     "package added",
			intent:   config.Config{Packages: config.Packages{"npm": "package.json"}},
			resolved: &Lockfile{},
			want:     []Change{{Name: "npm", Section: SectionPackage, Kind: Added, NewSpec: "package.json"}},
		},
		{
			name:     "package path changed",
			intent:   config.Config{Packages: config.Packages{"pip": "requirements-dev.txt"}},
			resolved: &Lockfile{Packages: PackagesSection{Lockfiles: []EcoLockRef{{Ecosystem: "pip", Path: "requirements.txt"}}}},
			want:     []Change{{Name: "pip", Section: SectionPackage, Kind: SpecChanged, OldSpec: "requirements.txt", NewSpec: "requirements-dev.txt"}},
		},
		{
			// Same path, but the file on disk hashed differently than the lock
			// recorded → the lockfile was edited. Digests arrive precomputed, so
			// Diff still does no I/O.
			name:     "package digest drift",
			intent:   config.Config{Packages: config.Packages{"pip": "requirements.txt"}},
			digests:  map[string]string{"pip": "sha256:def"},
			resolved: &Lockfile{Packages: PackagesSection{Lockfiles: []EcoLockRef{{Ecosystem: "pip", Path: "requirements.txt", Digest: "sha256:abc"}}}},
			want:     []Change{{Name: "pip", Section: SectionPackage, Kind: DigestChange, NewSpec: "requirements.txt"}},
		},
		{
			// Output must be sorted by (Section, Name): languages, then tools, then
			// packages; alphabetical within each section.
			name: "sorted across sections",
			intent: config.Config{
				Languages: config.Languages{"rust": "1", "go": "1"},
				Tools:     config.Tools{"ripgrep": "14"},
				Packages:  config.Packages{"pip": "r.txt"},
			},
			resolved: &Lockfile{},
			want: []Change{
				{Name: "go", Section: SectionLanguage, Kind: Added, NewSpec: "1"},
				{Name: "rust", Section: SectionLanguage, Kind: Added, NewSpec: "1"},
				{Name: "ripgrep", Section: SectionTool, Kind: Added, NewSpec: "14"},
				{Name: "pip", Section: SectionPackage, Kind: Added, NewSpec: "r.txt"},
			},
		},
		{
			// Both c and cpp declared on a fresh lock: only c is added, cpp is skipped.
			name:     "c and cpp together skips cpp on add",
			platform: "linux",
			arch:     "amd64",
			intent: config.Config{
				Languages: config.Languages{"c": "gcc@12.2.1", "cpp": "gcc@12.2.1"},
			},
			resolved: &Lockfile{},
			want: []Change{
				{Name: "c", Section: SectionLanguage, Kind: Added, NewSpec: "gcc@12.2.1"},
			},
		},
		{
			// Both c and cpp declared when c is already locked: no drift reported for cpp.
			name:     "c and cpp together with c locked has no drift",
			platform: "linux",
			arch:     "amd64",
			intent: config.Config{
				Languages: config.Languages{"c": "gcc@12.2.1", "cpp": "gcc@12.2.1"},
			},
			resolved: &Lockfile{
				Languages: []Entry{{
					Name:      "c",
					Spec:      "gcc@12.2.1",
					Artifacts: []Artifact{{Platform: "linux", Arch: "amd64"}},
				}},
			},
			want: nil,
		},
		{
			// Lockfile previously had cpp; adding c alongside cpp adds c and removes stale cpp.
			name:     "c and cpp together removes previously locked cpp",
			platform: "linux",
			arch:     "amd64",
			intent: config.Config{
				Languages: config.Languages{"c": "gcc@12.2.1", "cpp": "gcc@12.2.1"},
			},
			resolved: &Lockfile{
				Languages: []Entry{{
					Name:      "cpp",
					Spec:      "gcc@12.2.1",
					Artifacts: []Artifact{{Platform: "linux", Arch: "amd64"}},
				}},
			},
			want: []Change{
				{Name: "c", Section: SectionLanguage, Kind: Added, NewSpec: "gcc@12.2.1"},
				{Name: "cpp", Section: SectionLanguage, Kind: Removed, OldSpec: "gcc@12.2.1"},
			},
		},
		{
			// cpp without c must not be skipped.
			name:     "cpp alone is not skipped",
			platform: "linux",
			arch:     "amd64",
			intent: config.Config{
				Languages: config.Languages{"cpp": "clang@22.1.2"},
			},
			resolved: &Lockfile{},
			want: []Change{
				{Name: "cpp", Section: SectionLanguage, Kind: Added, NewSpec: "clang@22.1.2"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Diff(tt.intent, tt.resolved, tt.digests, tt.platform, tt.arch)
			if !slices.Equal(got, tt.want) {
				t.Errorf("Diff() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDiffDoesNotMutateIntent(t *testing.T) {
	cfg := config.Config{
		Languages: config.Languages{
			"c":   "gcc@12.2.1",
			"cpp": "gcc@12.2.1",
		},
	}

	_ = Diff(cfg, &Lockfile{}, nil, "linux", "amd64")

	if got := cfg.Languages["cpp"]; got != "gcc@12.2.1" {
		t.Errorf("Diff mutated intent.Languages[\"cpp\"] = %q, want %q", got, "gcc@12.2.1")
	}
}
