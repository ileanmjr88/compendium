// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActivateCmd(t *testing.T) {
	tests := []struct {
		name      string
		toml      string
		installed bool // create go 1.22.0's install dir under HOME

		wantErr     bool     // expect errReported
		wantOut     []string // substrings expected on stdout ("<home>" is replaced)
		wantErrOut  []string // substrings expected on stderr
		emptyErrOut bool     // stderr must be empty
	}{
		{
			name:        "installed",
			toml:        statusTOML,
			installed:   true,
			wantOut:     []string{"PATH", "<home>/.local/compendium/languages/go/1.22.0", "GOROOT"},
			emptyErrOut: true,
		},
		{
			name:       "not installed warns on stderr only",
			toml:       statusTOML,
			wantOut:    []string{"GOROOT"},
			wantErrOut: []string{"warning: go 1.22.0: not installed"},
		},
		{
			name:       "invalid config",
			toml:       statusInvalidTOML,
			wantErr:    true,
			wantErrOut: []string{"error: "},
		},
		{
			name:       "unparseable config",
			toml:       "this is = = not toml",
			wantErr:    true,
			wantErrOut: []string{"error: loading config:"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			home := t.TempDir()
			t.Chdir(project)
			t.Setenv("HOME", home)

			writeFile(t, "compendium.toml", tc.toml)
			if tc.installed {
				dir := filepath.Join(home, ".local", "compendium", "languages", "go", "1.22.0")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("creating install dir: %v", err)
				}
			}

			cmd := newActivateCmd()
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SetArgs([]string{})

			err := cmd.Execute()

			if tc.wantErr {
				if !errors.Is(err, errReported) {
					t.Fatalf("error = %v, want errReported", err)
				}
				// A failed activate must print nothing to stdout: the user is
				// sourcing it, so any partial script would run in their shell.
				if out.Len() != 0 {
					t.Errorf("stdout must be empty on failure, got:\n%s", out.String())
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v\nstderr:\n%s", err, errOut.String())
			}

			for _, want := range tc.wantOut {
				want = strings.ReplaceAll(want, "<home>", home)
				if !strings.Contains(out.String(), want) {
					t.Errorf("stdout missing %q, got:\n%s", want, out.String())
				}
			}

			// Messages belong on stderr; stdout is the script.
			if strings.Contains(out.String(), "warning:") || strings.Contains(out.String(), "error:") {
				t.Errorf("stdout contains a message meant for stderr:\n%s", out.String())
			}

			for _, want := range tc.wantErrOut {
				if !strings.Contains(errOut.String(), want) {
					t.Errorf("stderr missing %q, got:\n%s", want, errOut.String())
				}
			}
			if tc.emptyErrOut && errOut.Len() != 0 {
				t.Errorf("expected no stderr output, got:\n%s", errOut.String())
			}
		})
	}
}
