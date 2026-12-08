// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// [compendium].name omitted, so env must fall back to the cwd basename.
const envNoNameTOML = `[compendium]
version = "0.1.0"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"
`

func TestEnvCmd(t *testing.T) {
	tests := []struct {
		name      string
		toml      string
		installed bool // create go 1.22.0's install dir under HOME

		wantErrText  string   // substring of the error; "" means no error expected
		wantOut      []string // substrings expected on stdout ("<home>" and "<project>" are replaced)
		wantErrOut   []string // substrings expected on stderr
		unwantErrOut []string // substrings that must NOT be on stderr
		unwantOut    []string // substrings that must NOT be on stdout
	}{
		{
			name:      "installed",
			toml:      statusTOML,
			installed: true,
			wantOut: []string{
				"Environment variables:",
				"NAME", "ACTION", "VALUE",
				"GOROOT", "<home>/.local/compendium/languages/go/1.22.0",
				"GOPATH", "status-test",
			},
			unwantErrOut: []string{"not installed"},
		},
		{
			name:       "not installed still prints vars",
			toml:       statusTOML,
			wantOut:    []string{"GOROOT", "GOPATH"},
			wantErrOut: []string{"go 1.22.0: not installed"},
		},
		{
			name:    "project name defaults to cwd",
			toml:    envNoNameTOML,
			wantOut: []string{"GOPATH", "<project>"},
		},
		{
			name:      "no languages",
			toml:      statusEmptyTOML,
			wantOut:   []string{"Environment variables:", "NAME"},
			unwantOut: []string{"GOROOT"},
		},
		{
			name:        "invalid config",
			toml:        statusInvalidTOML,
			wantErrText: "error(s)",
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

			cmd := newEnvCmd()
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SetArgs([]string{})

			err := cmd.Execute()

			if tc.wantErrText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrText) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantErrText)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v\nstderr:\n%s", err, errOut.String())
			}

			// Fill in per-case temp paths so expectations can name them.
			expand := strings.NewReplacer("<home>", home, "<project>", filepath.Base(project)).Replace

			for _, want := range tc.wantOut {
				if want = expand(want); !strings.Contains(out.String(), want) {
					t.Errorf("stdout missing %q, got:\n%s", want, out.String())
				}
			}
			for _, unwant := range tc.unwantOut {
				if strings.Contains(out.String(), unwant) {
					t.Errorf("stdout should not contain %q, got:\n%s", unwant, out.String())
				}
			}
			for _, want := range tc.wantErrOut {
				if !strings.Contains(errOut.String(), want) {
					t.Errorf("stderr missing %q, got:\n%s", want, errOut.String())
				}
			}
			for _, unwant := range tc.unwantErrOut {
				if strings.Contains(errOut.String(), unwant) {
					t.Errorf("stderr should not contain %q, got:\n%s", unwant, errOut.String())
				}
			}
		})
	}
}
