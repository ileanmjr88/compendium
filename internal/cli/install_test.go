// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestInstallCmdEarlyExits covers the paths that fail before install touches
// the network. Each case must return before registry.NewClient runs, since
// the command still points at the real public registry.
func TestInstallCmdEarlyExits(t *testing.T) {
	tests := []struct {
		name        string
		toml        string
		lockRaw     string   // written as compendium.lock when non-empty
		args        []string // flags passed to install
		wantErrText string
	}{
		{
			name:        "frozen with drift",
			toml:        statusTOML, // declares go, but there is no lockfile
			args:        []string{"--frozen"},
			wantErrText: "compendium.lock is out of date",
		},
		{
			name:        "locked is an alias for frozen",
			toml:        statusTOML,
			args:        []string{"--locked"},
			wantErrText: "compendium.lock is out of date",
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
			t.Chdir(t.TempDir())
			t.Setenv("HOME", t.TempDir())

			writeFile(t, "compendium.toml", tc.toml)
			if tc.lockRaw != "" {
				writeFile(t, "compendium.lock", tc.lockRaw)
			}

			cmd := newInstallCmd()
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SetArgs(tc.args)

			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), tc.wantErrText) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.wantErrText)
			}

			// Failing early means no lockfile was written.
			if tc.lockRaw == "" {
				if _, err := os.Stat("compendium.lock"); !os.IsNotExist(err) {
					t.Errorf("compendium.lock should not exist, stat err = %v", err)
				}
			}
		})
	}
}

// TestInstallCmdFlagsIndependent is the ION-32 acceptance check: two install
// commands built in the same process must not share flag state.
func TestInstallCmdFlagsIndependent(t *testing.T) {
	first := newInstallCmd()
	if err := first.ParseFlags([]string{"--locked", "--allow-partial"}); err != nil {
		t.Fatalf("parsing flags: %v", err)
	}

	// --locked writes to the same field as --frozen.
	for _, name := range []string{"frozen", "allow-partial"} {
		if got, _ := first.Flags().GetBool(name); !got {
			t.Errorf("first: --%s = false, want true", name)
		}
	}

	second := newInstallCmd()
	for _, name := range []string{"frozen", "locked", "allow-partial"} {
		if got, _ := second.Flags().GetBool(name); got {
			t.Errorf("second: --%s = true, want false (state leaked from first)", name)
		}
	}
}

func TestUnionPlatforms(t *testing.T) {
	tests := []struct {
		name string
		base []string
		add  []string
		want []string
	}{
		{"empty base", nil, []string{"darwin-arm64"}, []string{"darwin-arm64"}},
		{"already present", []string{"darwin-arm64"}, []string{"darwin-arm64"}, []string{"darwin-arm64"}},
		{"appends new, keeps order", []string{"linux-amd64"}, []string{"darwin-arm64"}, []string{"linux-amd64", "darwin-arm64"}},
		{"never removes", []string{"linux-amd64", "darwin-arm64"}, nil, []string{"linux-amd64", "darwin-arm64"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := unionPlatforms(tc.base, tc.add)
			if !slices.Equal(got, tc.want) {
				t.Errorf("unionPlatforms(%v, %v) = %v, want %v", tc.base, tc.add, got, tc.want)
			}
		})
	}
}

func TestReadVenvVersion(t *testing.T) {
	dir := t.TempDir()

	t.Run("version found", func(t *testing.T) {
		path := filepath.Join(dir, "found.cfg")
		content := "home = /usr/bin\ninclude-system-site-packages = false\nversion = 3.12.1\n"
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		got, err := readVenvVersion(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "3.12.1" {
			t.Errorf("got %q, want %q", got, "3.12.1")
		}
	})

	t.Run("version missing", func(t *testing.T) {
		path := filepath.Join(dir, "missing.cfg")
		if err := os.WriteFile(path, []byte("home = /usr/bin\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if _, err := readVenvVersion(path); err == nil {
			t.Error("expected error, got nil")
		}
	})

	t.Run("file does not exist", func(t *testing.T) {
		_, err := readVenvVersion(filepath.Join(dir, "nope.cfg"))
		if !os.IsNotExist(err) {
			t.Errorf("expected a not-exist error, got %v", err)
		}
	})
}
