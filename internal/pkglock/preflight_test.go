// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package pkglock

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPreflightOK: every covered file present, regular and readable means no
// error at all. errors.Join returns nil for an empty slice, so the happy path
// needs no special-casing inside preflight.
func TestPreflightOK(t *testing.T) {
	r := openTestRoot(t, "testdata/vcpkg-sibling")
	err := preflight(r, "vcpkg",
		[]string{"vcpkg.json", "vcpkg-configuration.json"})
	if err != nil {
		t.Errorf("want nil, got:\n%v", err)
	}
}

func TestPreflightMissingFile(t *testing.T) {
	r := openTestRoot(t, "testdata/vcpkg-alone")
	err := preflight(r, "vcpkg", []string{"nope.json"})
	if err == nil {
		t.Fatal("want an error for a missing file, got nil")
	}

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want: %v, got: %v", ErrNotFound, err)
	}

	msg := err.Error()
	// The message is user-facing and quoted in ION-20 §4: it has to name the
	// ecosystem, say where the file was expected, and suggest a way out.
	for _, want := range []string{`"vcpkg"`, `"nope.json"`, "not found", "expected at:", "hint:"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message is missing %q:\n%s", want, msg)
		}
	}
}

// TestPreflightDirectory: a directory where a file is expected must stop at
// "not a regular file". Opening a directory succeeds on Unix, so without the
// continue in that branch the same path would also be run through the
// readability check and produce a second, contradictory message.
func TestPreflightDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "vcpkg.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := openTestRoot(t, root)
	err := preflight(r, "vcpkg", []string{"vcpkg.json"})
	if err == nil {
		t.Fatal("want an error for a directory, got nil")
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want no error", ErrNotFound)
	}

	if !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("want a not-a-regular-file error, got:\n%v", err)
	}
	if strings.Contains(err.Error(), "not readable") {
		t.Errorf("directory reached the readability check — missing continue:\n%v", err)
	}
}

// TestPreflightUnreadable: Stat cannot answer "is this readable" — permission
// bits lie once root, ACLs or mount options are involved — so preflight opens
// the file. This is what proves it does.
func TestPreflightUnreadable(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "requirements.txt"), []byte("x\n"), 0o000); err != nil {
		t.Fatal(err)
	}

	r := openTestRoot(t, root)
	err := preflight(r, "pip", []string{"requirements.txt"})
	if err == nil {
		t.Skip("file was readable anyway (running as root?) — permissions not enforced here")
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want no error", ErrNotFound)
	}

	if !strings.Contains(err.Error(), "not readable") {
		t.Errorf("want a not-readable error, got:\n%v", err)
	}
}

// TestPreflightCollectsAll is the point of the whole function: one run has to
// surface every problem, so the user fixes them in one pass instead of
// rerunning into the next one each time.
func TestPreflightCollectsAll(t *testing.T) {
	r := openTestRoot(t, "testdata/vcpkg-alone")
	err := preflight(r, "vcpkg",
		[]string{"a.json", "b.json", "c.json"})
	if err == nil {
		t.Fatal("want an error, got nil")
	}

	if n := strings.Count(err.Error(), "was not found"); n != 3 {
		t.Errorf("reported %d failures, want 3 — preflight is returning early:\n%v", n, err)
	}
}

// A covered file that exists alongside one that does not must not mask the
// failure: preflight reports the bad path and stays quiet about the good one.
func TestPreflightPartialFailure(t *testing.T) {
	r := openTestRoot(t, "testdata/vcpkg-sibling")
	err := preflight(r, "vcpkg",
		[]string{"vcpkg.json", "nope.json"})
	if err == nil {
		t.Fatal("want an error, got nil")
	}

	msg := err.Error()
	if !strings.Contains(msg, "nope.json") {
		t.Errorf("missing file not reported:\n%s", msg)
	}
	if strings.Contains(msg, `"vcpkg.json"`) {
		t.Errorf("the healthy file was reported as a failure:\n%s", msg)
	}
}

func TestPreflightRejectsEscape(t *testing.T) {
	base := t.TempDir()
	outsideFile := filepath.Join(base, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(base, "project")
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	insideFile := filepath.Join(root, "go.sum")
	if err := os.WriteFile(insideFile, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(root, "escape-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(root, "escape-dir")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
	}{
		{"dot-dot traversal", "../secret.txt"},
		{"nested dot-dot traversal", "sub/../../secret.txt"},
		{"absolute path outside root", outsideFile},
		{"absolute path inside root", insideFile},
		{"symlink to file outside root", "escape-link"},
		{"symlink dir escaping root", "escape-dir/secret.txt"},
	}

	r := openTestRoot(t, root)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := preflight(r, "go", []string{tt.path})
			if err == nil {
				t.Fatalf("preflight(%q) = nil, want containment error", tt.path)
			}
			if errors.Is(err, ErrNotFound) {
				t.Fatalf("got %v, want no error", ErrNotFound)
			}
			if strings.Contains(err.Error(), "was not found") {
				t.Errorf("preflight(%q) reported not found instead of containment failure:\n%v", tt.path, err)
			}
		})
	}
}

func TestPreflightAllowsInternalSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "real.sum"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.sum", filepath.Join(root, "go.sum")); err != nil {
		t.Fatal(err)
	}

	r := openTestRoot(t, root)
	if err := preflight(r, "go", []string{"go.sum"}); err != nil {
		t.Errorf("want internal symlink to succeed, got: %v", err)
	}
}

func TestResolveContainmentAndNormalization(t *testing.T) {
	t.Run("dot-slash path normalized in Covers", func(t *testing.T) {
		res, err := Resolve("testdata/vcpkg-sibling", "vcpkg", "./vcpkg.json")
		if err != nil {
			t.Fatalf("Resolve: unexpected error: %v", err)
		}
		if res.Digest != digestVcpkgSibling {
			t.Errorf("Digest = %q, want %q", res.Digest, digestVcpkgSibling)
		}
		if len(res.Covers) != 2 || res.Covers[0] != "vcpkg.json" || res.Covers[1] != "vcpkg-configuration.json" {
			t.Errorf("Covers = %v, want [vcpkg.json vcpkg-configuration.json]", res.Covers)
		}
	})

	t.Run("missing root fails fast", func(t *testing.T) {
		if _, err := Resolve("testdata/does-not-exist", "vcpkg", "vcpkg.json"); err == nil {
			t.Fatal("want error for missing root, got nil")
		}
	})

	base := t.TempDir()
	outsideFile := filepath.Join(base, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(root, "go.sum")); err != nil {
		t.Fatal(err)
	}

	for _, declared := range []string{"../secret.txt", outsideFile, "go.sum"} {
		t.Run("rejects "+declared, func(t *testing.T) {
			if _, err := Resolve(root, "go", declared); err == nil {
				t.Fatalf("Resolve(%q) = nil, want error", declared)
			}
		})
	}
}
