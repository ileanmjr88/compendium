// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ileanmjr88/compendium/internal/lockfile"
)

const statusTOML = `[compendium]
name = "status-test"
version = "0.1.0"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"
`

const statusEmptyTOML = `[compendium]
name = "status-test"
version = "0.1.0"
min_compendium = "0.1.0"

[registry]
source = "public"
`

// missing [registry], which config validation treats as an error
const statusInvalidTOML = `[compendium]
name = "status-test"
version = "0.1.0"
min_compendium = "0.1.0"
`

// statusLock returns a valid lockfile that pins go at spec, with an artifact
// for the platform the test is running on.
func statusLock(spec string) *lockfile.Lockfile {
	return &lockfile.Lockfile{
		Meta: lockfile.Meta{
			Schema:    lockfile.CurrentSchema,
			Project:   "status-test",
			Platforms: []string{runtime.GOOS + "-" + runtime.GOARCH},
		},
		Languages: []lockfile.Entry{{
			Name:    "go",
			Spec:    spec,
			Version: spec,
			Source:  lockfile.SourceRegistry,
			Artifacts: []lockfile.Artifact{{
				Platform: runtime.GOOS,
				Arch:     runtime.GOARCH,
				URL:      "https://example.com/go.tar.gz",
				Checksum: "sha256:abc123",
				Size:     123,
			}},
		}},
	}
}

func TestStatusCmd(t *testing.T) {
	tests := []struct {
		name      string
		toml      string
		lock      *lockfile.Lockfile // written as compendium.lock when non-nil
		lockRaw   string             // written as-is when non-empty (for broken files)
		installed bool               // create go 1.22.0's install dir under HOME

		wantErr     error    // checked with errors.Is
		wantErrText string   // substring of the error
		wantOut     []string // substrings expected on stdout
		wantErrOut  []string // substrings expected on stderr
	}{
		{
			name:      "in sync",
			toml:      statusTOML,
			lock:      statusLock("1.22.0"),
			installed: true,
			wantOut:   []string{"go", "1.22.0", "environment in sync"},
		},
		{
			name:       "not installed",
			toml:       statusTOML,
			lock:       statusLock("1.22.0"),
			wantErr:    errReported,
			wantOut:    []string{"1.22.0 not installed"},
			wantErrOut: []string{"environment out of sync"},
		},
		{
			name:       "no lockfile",
			toml:       statusTOML,
			installed:  true,
			wantErr:    errReported,
			wantErrOut: []string{"no lockfile", "language go", "+ 1.22.0"},
		},
		{
			name:       "lockfile out of date",
			toml:       statusTOML,
			lock:       statusLock("1.21.0"),
			installed:  true,
			wantErr:    errReported,
			wantErrOut: []string{"lockfile out of date", "1.21.0 → 1.22.0"},
		},
		{
			name:    "nothing to check",
			toml:    statusEmptyTOML,
			wantOut: []string{"nothing to check"},
		},
		{
			name:        "invalid config",
			toml:        statusInvalidTOML,
			wantErrText: "error(s)",
		},
		{
			name:        "corrupt lockfile",
			toml:        statusTOML,
			lockRaw:     "this is = = not toml",
			wantErrText: "loading lockfile",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// status reads ./compendium.toml, ./compendium.lock and $HOME, so
			// give each case its own project dir and home dir.
			project := t.TempDir()
			home := t.TempDir()
			t.Chdir(project)
			t.Setenv("HOME", home)

			writeFile(t, "compendium.toml", tc.toml)
			if tc.lock != nil {
				if err := lockfile.Write("compendium.lock", tc.lock); err != nil {
					t.Fatalf("writing lockfile: %v", err)
				}
			}
			if tc.lockRaw != "" {
				writeFile(t, "compendium.lock", tc.lockRaw)
			}
			if tc.installed {
				dir := filepath.Join(home, ".local", "compendium", "languages", "go", "1.22.0")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("creating install dir: %v", err)
				}
			}

			cmd := newStatusCmd()
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SetArgs([]string{})

			err := cmd.Execute()

			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
			case tc.wantErrText != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErrText) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantErrText)
				}
			default:
				if err != nil {
					t.Fatalf("unexpected error: %v\nstderr:\n%s", err, errOut.String())
				}
			}

			for _, want := range tc.wantOut {
				if !strings.Contains(out.String(), want) {
					t.Errorf("stdout missing %q, got:\n%s", want, out.String())
				}
			}
			for _, want := range tc.wantErrOut {
				if !strings.Contains(errOut.String(), want) {
					t.Errorf("stderr missing %q, got:\n%s", want, errOut.String())
				}
			}
		})
	}
}

func TestStatusCmdCAndCppInSync(t *testing.T) {
	project := t.TempDir()
	home := t.TempDir()
	t.Chdir(project)
	t.Setenv("HOME", home)

	toml := `[compendium]
name = "status-test"
version = "0.1.0"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
c = "gcc@12.2.1"
cpp = "gcc@12.2.1"
`
	writeFile(t, "compendium.toml", toml)

	lock := &lockfile.Lockfile{
		Meta: lockfile.Meta{
			Schema:    lockfile.CurrentSchema,
			Project:   "status-test",
			Platforms: []string{runtime.GOOS + "-" + runtime.GOARCH},
		},
		Languages: []lockfile.Entry{{
			Name:    "c",
			Spec:    "gcc@12.2.1",
			Version: "12.2.1",
			Source:  lockfile.SourceRegistry,
			Artifacts: []lockfile.Artifact{{
				Platform: runtime.GOOS,
				Arch:     runtime.GOARCH,
				URL:      "https://example.com/gcc.tar.gz",
				Checksum: "sha256:abc123",
				Size:     123,
			}},
		}},
	}
	if err := lockfile.Write("compendium.lock", lock); err != nil {
		t.Fatalf("writing lockfile: %v", err)
	}

	dir := filepath.Join(home, ".local", "compendium", "languages", "gcc", "12.2.1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating install dir: %v", err)
	}

	cmd := newStatusCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v\nstderr:\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "environment in sync") {
		t.Errorf("stdout missing \"environment in sync\", got:\n%s", out.String())
	}
	if errOut.Len() != 0 {
		t.Errorf("expected no drift/stderr output, got:\n%s", errOut.String())
	}
}

func TestStatusCmdMissingPackageLockfile(t *testing.T) {
	tests := []struct {
		name      string
		lockfiles []lockfile.EcoLockRef
	}{
		{
			name:      "omitted from lockfile",
			lockfiles: nil,
		},
		{
			name: "empty digest in lockfile",
			lockfiles: []lockfile.EcoLockRef{{
				Ecosystem: "npm",
				Path:      "package-lock.json",
				Digest:    "",
			}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			home := t.TempDir()
			t.Chdir(project)
			t.Setenv("HOME", home)

			writeFile(t, "compendium.toml", statusTOML+`
[packages]
npm = "package-lock.json"
`)

			lock := statusLock("1.22.0")
			lock.Packages.Lockfiles = tc.lockfiles
			if err := lockfile.Write("compendium.lock", lock); err != nil {
				t.Fatalf("writing lockfile: %v", err)
			}

			dir := filepath.Join(home, ".local", "compendium", "languages", "go", "1.22.0")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("creating install dir: %v", err)
			}

			cmd := newStatusCmd()
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)

			err := cmd.Execute()
			if !errors.Is(err, errReported) {
				t.Fatalf("error = %v, want %v", err, errReported)
			}
			if strings.Contains(out.String(), "environment in sync") {
				t.Errorf("stdout unexpectedly reported environment in sync:\n%s", out.String())
			}
			if !strings.Contains(errOut.String(), "package lockfiles") || !strings.Contains(errOut.String(), "generate it") {
				t.Errorf("stderr = %q, want package lockfiles warning with generate hint", errOut.String())
			}
			if strings.Contains(errOut.String(), "compendium install") {
				t.Errorf("stderr unexpectedly suggested running compendium install:\n%s", errOut.String())
			}
		})
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
}
