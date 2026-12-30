// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package pkglock

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func openTestRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// TestCover pins which files a [packages] entry's digest spans.
//
// The returned order is part of the frozen schema-v1 contract — it feeds the
// digest composition — so these cases assert the exact slice, never a set.
func TestCover(t *testing.T) {
	tests := []struct {
		name     string
		root     string
		declared string
		want     []string
	}{
		// The sibling rule: vcpkg-configuration.json can declare a
		// default-registry baseline that overrides builtin-baseline, so the
		// digest has to span both files when it is present.
		{
			"vcpkg with sibling",
			"testdata/vcpkg-sibling", "vcpkg.json",
			[]string{"vcpkg.json", "vcpkg-configuration.json"},
		},
		// Absent sibling is the normal single-file case, not an error.
		{
			"vcpkg without sibling",
			"testdata/vcpkg-alone", "vcpkg.json",
			[]string{"vcpkg.json"},
		},
		// The sibling is looked up next to the declared file, not at the
		// project root. At the top level both spellings coincide, so only a
		// nested path actually exercises this.
		{
			"vcpkg nested, sibling resolved alongside it",
			"testdata/vcpkg-nested", "deps/vcpkg.json",
			[]string{"deps/vcpkg.json", "deps/vcpkg-configuration.json"},
		},
		// Every other ecosystem is always exactly one file.
		{
			"non-vcpkg ecosystem",
			"testdata", "requirements.txt",
			[]string{"requirements.txt"},
		},
		// cover reports coverage, it does not validate. A missing declared
		// file must still come back so preflight can produce the real error;
		// dropping it here would silently digest nothing.
		{
			"missing declared file is still covered",
			"testdata/vcpkg-alone", "nope.json",
			[]string{"nope.json"},
		},
		{
			"leading dot-slash normalized for vcpkg with sibling",
			"testdata/vcpkg-sibling", "./vcpkg.json",
			[]string{"vcpkg.json", "vcpkg-configuration.json"},
		},
		{
			"leading dot-slash normalized for non-vcpkg",
			"testdata", "./requirements.txt",
			[]string{"requirements.txt"},
		},
		{
			"nested redundant segments normalized",
			"testdata/vcpkg-nested", "./deps/../deps/vcpkg.json",
			[]string{"deps/vcpkg.json", "deps/vcpkg-configuration.json"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := openTestRoot(t, tt.root)
			got, err := cover(r, tt.declared)
			if err != nil {
				t.Fatalf("cover(%q, %q): unexpected error: %v", tt.root, tt.declared, err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("cover(%q, %q) = %v, want %v", tt.root, tt.declared, got, tt.want)
			}
		})
	}
}

func TestCoverRejectsEscapingSiblingSymlink(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "vcpkg-configuration.json")
	if err := os.WriteFile(secret, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vcpkg.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "vcpkg-configuration.json")); err != nil {
		t.Fatal(err)
	}

	r := openTestRoot(t, root)
	if _, err := cover(r, "vcpkg.json"); err == nil {
		t.Fatal("want error when vcpkg-configuration.json symlink escapes root, got nil")
	}
}
