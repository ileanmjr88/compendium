// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package installer

import (
	"strings"
	"testing"

	"github.com/ileanmjr88/compendium/internal/config"
	"github.com/ileanmjr88/compendium/internal/registry"
	"github.com/ileanmjr88/compendium/internal/registry/registrytest"
)

// ---------- fixtures ----------
var clangTestFile = registrytest.TestFile{
	Name:       "clang",
	Kind:       registrytest.LanguagesFile,
	IndexEntry: registry.IndexEntry{Latest: "22.1.3"},
	File: registry.ToolFile{
		"22.1.3": {
			Depends: map[string]string{"python": "3.11"},
			Platforms: registry.PlatformMap{
				"linux":  {"amd64": {}},
				"darwin": {"arm64": {}},
			},
		},
	},
}

var pythonTestFile = registrytest.TestFile{
	Name:       "python",
	Kind:       registrytest.LanguagesFile,
	IndexEntry: registry.IndexEntry{Latest: "3.11.4"},
	File: registry.ToolFile{
		"3.11": {
			Platforms: registry.PlatformMap{
				"linux": {"amd64": {}},
			},
		},
		"3.11.4": {
			Platforms: registry.PlatformMap{
				"linux": {"amd64": {}},
			},
		},
		"3.10": {
			Platforms: registry.PlatformMap{
				"linux": {"amd64": {}},
			},
		},
		"3.110": {
			Platforms: registry.PlatformMap{
				"linux": {"amd64": {}},
			},
		},
	},
}

var gccTestFile = registrytest.TestFile{
	Name:       "gcc",
	Kind:       registrytest.LanguagesFile,
	IndexEntry: registry.IndexEntry{Latest: "13.2.0"},
	File: registry.ToolFile{
		"13.2.0": {
			Platforms: registry.PlatformMap{
				"linux":  {"amd64": {}},
				"darwin": {"arm64": {}},
			},
		},
	},
}

// newValidateClient returns a *registry.Client pointed at a test server that
// serves the index plus per-tool files for clang/python/gcc. Clang declares
// depends on python; python and gcc have no depends.
func newValidateClient(t *testing.T) *registry.Client {
	t.Helper()

	srv := registrytest.NewServer(t, "2", clangTestFile, pythonTestFile, gccTestFile)

	c, err := registry.NewClient(srv)
	if err != nil {
		t.Fatalf("registry.NewClient: %v", err)
	}
	return c
}

// item is a tiny constructor to keep test cases readable.
func item(kind, name, version string) InstallItem {
	return InstallItem{
		Kind:     kind,
		Name:     name,
		Version:  version,
		Platform: "linux",
		Arch:     "amd64",
	}
}

// ---------- ValidateDeps: happy paths ----------

func TestValidateDepsHappyPrefixMatch(t *testing.T) {
	// clang requires python 3.11; user pins python 3.11.4 — satisfies via prefix.
	client := newValidateClient(t)
	items := []InstallItem{
		item("languages", "clang", "22.1.3"),
		item("languages", "python", "3.11.4"),
	}
	cfg := config.Config{Languages: config.Languages{"clang": "22.1.3", "python": "3.11.4"}}

	if err := ValidateDeps(items, client, cfg); err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}

func TestValidateDepsHappyExactMatch(t *testing.T) {
	// Required 3.11, pinned 3.11 — exact equality.
	client := newValidateClient(t)
	items := []InstallItem{
		item("languages", "clang", "22.1.3"),
		item("languages", "python", "3.11"),
	}
	cfg := config.Config{Languages: config.Languages{"clang": "22.1.3", "python": "3.11"}}

	if err := ValidateDeps(items, client, cfg); err != nil {
		t.Errorf("expected nil for exact match, got %v", err)
	}
}

func TestValidateDepsNoDepends(t *testing.T) {
	// gcc has no depends in the registry — should pass through cleanly.
	client := newValidateClient(t)
	items := []InstallItem{item("languages", "gcc", "13.2.0")}
	cfg := config.Config{Languages: config.Languages{"gcc": "13.2.0"}}

	if err := ValidateDeps(items, client, cfg); err != nil {
		t.Errorf("expected nil for item with no depends, got %v", err)
	}
}

func TestValidateDepsEmptyItems(t *testing.T) {
	client := newValidateClient(t)
	if err := ValidateDeps(nil, client, config.Config{}); err != nil {
		t.Errorf("expected nil for empty items, got %v", err)
	}
}

// ---------- ValidateDeps: error paths ----------

func TestValidateDepsMissing(t *testing.T) {
	// clang requires python; user has no python pinned at all.
	client := newValidateClient(t)
	items := []InstallItem{item("languages", "clang", "22.1.3")}
	cfg := config.Config{Languages: config.Languages{"clang": "22.1.3"}}

	err := ValidateDeps(items, client, cfg)
	if err == nil {
		t.Fatal("expected error when python is not pinned")
	}
	msg := err.Error()
	if !strings.Contains(msg, "python") {
		t.Errorf("error %q should mention 'python'", msg)
	}
	if !strings.Contains(msg, "compendium.toml") {
		t.Errorf("error %q should reference 'compendium.toml'", msg)
	}
}

func TestValidateDepsMismatch(t *testing.T) {
	// clang requires python 3.11, user pins python 3.10.
	client := newValidateClient(t)
	items := []InstallItem{
		item("languages", "clang", "22.1.3"),
		item("languages", "python", "3.10"),
	}
	cfg := config.Config{Languages: config.Languages{"clang": "22.1.3", "python": "3.10"}}

	err := ValidateDeps(items, client, cfg)
	if err == nil {
		t.Fatal("expected error for mismatched python version")
	}
	msg := err.Error()
	if !strings.Contains(msg, "3.11") {
		t.Errorf("error %q should mention required version 3.11", msg)
	}
	if !strings.Contains(msg, "3.10") {
		t.Errorf("error %q should mention pinned version 3.10", msg)
	}
}

func TestValidateDepsPrefixBoundary(t *testing.T) {
	// Required 3.11, pinned 3.110 — must NOT satisfy. This is the trailing-dot
	// trick: without it, naive HasPrefix("3.110", "3.11") would return true.
	client := newValidateClient(t)
	items := []InstallItem{
		item("languages", "clang", "22.1.3"),
		item("languages", "python", "3.110"),
	}
	cfg := config.Config{Languages: config.Languages{"clang": "22.1.3", "python": "3.110"}}

	if err := ValidateDeps(items, client, cfg); err == nil {
		t.Fatal("expected error: 3.110 must not satisfy 3.11")
	}
}

func TestValidateDepsValidatesAllItems(t *testing.T) {
	// gcc (no depends) and clang (depends on python). Even though gcc validates
	// fine, clang's dependency check must still fire.
	client := newValidateClient(t)
	items := []InstallItem{
		item("languages", "gcc", "13.2.0"),
		item("languages", "clang", "22.1.3"),
	}
	cfg := config.Config{Languages: config.Languages{"gcc": "13.2.0", "clang": "22.1.3"}}

	if err := ValidateDeps(items, client, cfg); err == nil {
		t.Fatal("expected error: clang requires python, which isn't pinned")
	}
}

// ---------- satisfies: pure-function table test ----------

func TestSatisfies(t *testing.T) {
	cases := []struct {
		name             string
		pinned, required string
		want             bool
	}{
		{"exact match", "3.11", "3.11", true},
		{"prefix match", "3.11.4", "3.11", true},
		{"deeper prefix match", "3.11.4.1", "3.11", true},
		{"different minor", "3.10", "3.11", false},
		{"prefix boundary - 3.110 must not satisfy 3.11", "3.110", "3.11", false},
		{"required coarser than pinned", "3.11.4", "3", true},
		{"required more specific than pinned", "3.11", "3.11.4", false},
		{"empty pinned", "", "3.11", false},
		{"empty required matched by anything starting with dot - degenerate", "3.11", "", false},
		{"both empty", "", "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := satisfies(tc.pinned, tc.required); got != tc.want {
				t.Errorf("satisfies(%q, %q) = %v, want %v", tc.pinned, tc.required, got, tc.want)
			}
		})
	}
}
