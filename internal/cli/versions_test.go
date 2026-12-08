// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ileanmjr88/compendium/internal/registry"
)

func TestPrintOne(t *testing.T) {
	tv := &registry.ToolVersions{
		Name:     "go",
		Kind:     "languages",
		Latest:   "1.22.0",
		Versions: []string{"1.21.0", "1.22.0"},
	}

	var buf bytes.Buffer
	printOne(&buf, tv)
	out := buf.String()

	if !strings.Contains(out, "go available versions:") {
		t.Errorf("missing header, got:\n%s", out)
	}

	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.Contains(line, "1.22.0"):
			if !strings.Contains(line, "← latest") {
				t.Errorf("latest version not marked: %q", line)
			}
		case strings.Contains(line, "1.21.0"):
			if strings.Contains(line, "← latest") {
				t.Errorf("non-latest version marked as latest: %q", line)
			}
		}
	}

	if !strings.Contains(out, "run 'compendium install'") {
		t.Errorf("missing footer hint, got:\n%s", out)
	}
}

func TestPrintAll(t *testing.T) {
	rows := []registry.IndexRow{
		{Kind: "languages", Name: "go", Latest: "1.22.0", Count: 1},
		{Kind: "languages", Name: "python", Latest: "3.12.1", Count: 2},
		{Kind: "tools", Name: "goreleaser", Latest: "2.20.4", Count: 1},
		{Kind: "tools", Name: "uv", Latest: "0.22", Count: 3},
	}

	var buf bytes.Buffer
	printAll(&buf, rows)
	out := buf.String()

	langIdx := strings.Index(out, "Languages:")
	toolsIdx := strings.Index(out, "Tools:")
	if langIdx == -1 || toolsIdx == -1 {
		t.Fatalf("missing section header, got:\n%s", out)
	}
	if langIdx > toolsIdx {
		t.Errorf("Languages should come before Tools, got:\n%s", out)
	}

	// Each row prints as "name  latest  (N version[s])". tabwriter pads
	// with spaces, so compare whitespace-separated fields, not raw text.
	want := map[string]string{
		"go":         "1.22.0 (1 version)",
		"python":     "3.12.1 (2 versions)",
		"goreleaser": "2.20.4 (1 version)",
		"uv":         "0.22 (3 versions)",
	}

	got := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if _, ok := want[fields[0]]; ok {
			got[fields[0]] = strings.Join(fields[1:], " ")
		}
	}

	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("row for %q not printed, got:\n%s", name, out)
			continue
		}
		if g != w {
			t.Errorf("row %q: got %q, want %q", name, g, w)
		}
	}
}

// Fake registry: an index plus one per-tool file. ListVersions fetches the
// tool file using the index's "file" path, relative to the index URL.
const testIndexJSON = `{
  "version": "2",
  "languages": {
    "go": {"latest": "1.22.0", "versions": 2, "file": "languages/go.json"}
  },
  "tools": {
    "cmake": {"latest": "3.28.0", "versions": 1, "file": "tools/cmake.json"}
  }
}`

// Only the version keys matter to ListVersions; platform data can be empty.
const testGoToolJSON = `{"1.21.0": {}, "1.22.0": {}}`

func newFakeRegistry(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	serve := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		})
	}
	serve("/index.json", testIndexJSON)
	serve("/languages/go.json", testGoToolJSON)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestVersionsCmd(t *testing.T) {
	srv := newFakeRegistry(t)

	tests := []struct {
		name    string
		path    string   // index path on the fake server
		args    []string // command-line args after "versions"
		wantErr string   // substring of the error; "" means no error expected
		wantOut []string // substrings expected in stdout
	}{
		{
			name:    "list all",
			path:    "/index.json",
			args:    []string{},
			wantOut: []string{"Languages:", "Tools:", "go", "cmake"},
		},
		{
			name:    "one tool",
			path:    "/index.json",
			args:    []string{"go"},
			wantOut: []string{"go available versions:", "1.21.0", "1.22.0   ← latest"},
		},
		{
			name:    "unknown tool",
			path:    "/index.json",
			args:    []string{"nope"},
			wantErr: "unknown tool",
		},
		{
			name:    "index unreachable",
			path:    "/missing.json",
			args:    []string{},
			wantErr: "fetching index",
		},
		{
			name:    "too many args",
			path:    "/index.json",
			args:    []string{"go", "cmake"},
			wantErr: "accepts at most 1 arg",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newVersionsCmd(srv.URL + tc.path)

			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SetArgs(tc.args)

			err := cmd.Execute()

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want it to contain %q", err, tc.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, want := range tc.wantOut {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output missing %q, got:\n%s", want, out.String())
				}
			}
		})
	}
}
