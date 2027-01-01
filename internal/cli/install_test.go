// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ileanmjr88/compendium/internal/buildinfo"
	"github.com/ileanmjr88/compendium/internal/config"
	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/installer"
	"github.com/ileanmjr88/compendium/internal/lockfile"
	"github.com/ileanmjr88/compendium/internal/pkglock"
	"github.com/ileanmjr88/compendium/internal/registry"
	"github.com/ileanmjr88/compendium/internal/registry/registrytest"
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

			cmd := newInstallCmd("http://127.0.0.1:1/unreachable/index.json")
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
	first := newInstallCmd("")
	if err := first.ParseFlags([]string{"--locked", "--allow-partial"}); err != nil {
		t.Fatalf("parsing flags: %v", err)
	}

	// --locked writes to the same field as --frozen.
	for _, name := range []string{"frozen", "allow-partial"} {
		if got, _ := first.Flags().GetBool(name); !got {
			t.Errorf("first: --%s = false, want true", name)
		}
	}

	second := newInstallCmd("")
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

var testLangGCCFile = registrytest.TestFile{
	Name:       "gcc",
	Kind:       registrytest.LanguagesFile,
	IndexEntry: registry.IndexEntry{Latest: "12.2.1"},
	File: registry.ToolFile{
		"12.2.1": {
			Platforms: registry.PlatformMap{
				"linux":  {"amd64": {}},
				"darwin": {"arm64": {}},
			},
		},
	},
}

func TestBuildResolved(t *testing.T) {
	serverURL := registrytest.NewServer(t, "2", testLangGCCFile, testLangGoFile, testToolCmakeFile)
	client, err := registry.NewClient(serverURL)
	if err != nil {
		t.Fatal(err)
	}

	registryCases := []struct {
		name          string
		change        lockfile.Change
		wantName      string
		wantSpec      string
		wantVersion   string
		wantURLSuffix string
	}{
		{
			name: "language Added",
			change: lockfile.Change{
				Name:    "go",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.Added,
				NewSpec: "1.22.0",
			},
			wantName:      "go",
			wantSpec:      "1.22.0",
			wantVersion:   "1.22.0",
			wantURLSuffix: "/languages/go.tar.gz",
		},
		{
			name: "compiler-ref spec",
			change: lockfile.Change{
				Name:    "c",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.Added,
				NewSpec: "gcc@12.2.1",
			},
			wantName:      "c",
			wantSpec:      "gcc@12.2.1",
			wantVersion:   "12.2.1",
			wantURLSuffix: "/languages/gcc.tar.gz",
		},
		{
			name: "tool Added",
			change: lockfile.Change{
				Name:    "cmake",
				Section: lockfile.SectionTool,
				Kind:    lockfile.Added,
				NewSpec: "3.28.0",
			},
			wantName:      "cmake",
			wantSpec:      "3.28.0",
			wantVersion:   "3.28.0",
			wantURLSuffix: "/tools/cmake.tar.gz",
		},
	}

	for _, tc := range registryCases {
		t.Run(tc.name, func(t *testing.T) {
			var w bytes.Buffer
			resolved, err := buildResolved(&w, []lockfile.Change{tc.change}, client, nil, []string{"linux-amd64"}, false)
			if err != nil {
				t.Fatalf("buildResolved(%s): %v", tc.name, err)
			}

			entries := resolved.Languages
			if tc.change.Section == lockfile.SectionTool {
				entries = resolved.Tools
			}
			entry, ok := entries[tc.wantName]
			if !ok {
				t.Fatalf("missing %q entry in %v section", tc.wantName, tc.change.Section)
			}
			if entry.Name != tc.wantName {
				t.Errorf("Name = %q, want %q", entry.Name, tc.wantName)
			}
			if entry.Spec != tc.wantSpec {
				t.Errorf("Spec = %q, want %q", entry.Spec, tc.wantSpec)
			}
			if entry.Version != tc.wantVersion {
				t.Errorf("Version = %q, want %q", entry.Version, tc.wantVersion)
			}
			if entry.Source != lockfile.SourceRegistry {
				t.Errorf("Source = %q, want %q", entry.Source, lockfile.SourceRegistry)
			}
			if len(entry.Artifacts) != 1 {
				t.Fatalf("len(Artifacts) = %d, want 1", len(entry.Artifacts))
			}
			art := entry.Artifacts[0]
			if art.Platform != "linux" {
				t.Errorf("Platform = %q, want %q", art.Platform, "linux")
			}
			if art.Arch != "amd64" {
				t.Errorf("Arch = %q, want %q", art.Arch, "amd64")
			}
			if !strings.HasSuffix(art.URL, tc.wantURLSuffix) {
				t.Errorf("URL = %q, want suffix %q", art.URL, tc.wantURLSuffix)
			}
			if art.Checksum == "" {
				t.Errorf("Checksum is empty, want non-empty sha256")
			}
			if w.Len() != 0 {
				t.Errorf("unexpected warning output: %q", w.String())
			}
		})
	}

	t.Run("Removed change skipped", func(t *testing.T) {
		// Use a name not present in the fake registry so any accidental
		// lookup fails the test instead of silently succeeding.
		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "not-in-registry",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.Removed,
				OldSpec: "1.0.0",
			},
		}
		resolved, err := buildResolved(&w, changes, client, nil, []string{"linux-amd64"}, false)
		if err != nil {
			t.Fatalf("buildResolved(Removed): %v", err)
		}
		if len(resolved.Languages) != 0 || len(resolved.Tools) != 0 || len(resolved.Packages) != 0 {
			t.Errorf("expected empty resolved maps, got languages=%d tools=%d packages=%d",
				len(resolved.Languages), len(resolved.Tools), len(resolved.Packages))
		}
	})

	t.Run("package section records EcoLockRef without registry lookup", func(t *testing.T) {
		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "npm",
				Section: lockfile.SectionPackage,
				Kind:    lockfile.Added,
				NewSpec: "package-lock.json",
			},
		}
		pkgs := map[string]pkglock.Result{
			"npm": {
				Digest: "sha256:abc123",
				Covers: []string{"package-lock.json"},
			},
		}
		resolved, err := buildResolved(&w, changes, client, pkgs, []string{"linux-amd64"}, false)
		if err != nil {
			t.Fatalf("buildResolved(SectionPackage): %v", err)
		}
		ref, ok := resolved.Packages["npm"]
		if !ok {
			t.Fatalf("missing npm entry in resolved.Packages")
		}
		if ref.Ecosystem != "npm" {
			t.Errorf("Ecosystem = %q, want %q", ref.Ecosystem, "npm")
		}
		if ref.Path != "package-lock.json" {
			t.Errorf("Path = %q, want %q", ref.Path, "package-lock.json")
		}
		if ref.Digest != "sha256:abc123" {
			t.Errorf("Digest = %q, want %q", ref.Digest, "sha256:abc123")
		}
		if !slices.Equal(ref.Covers, []string{"package-lock.json"}) {
			t.Errorf("Covers = %v, want [package-lock.json]", ref.Covers)
		}
		if len(resolved.Languages) != 0 || len(resolved.Tools) != 0 {
			t.Errorf("expected no language/tool entries, got languages=%d tools=%d",
				len(resolved.Languages), len(resolved.Tools))
		}
	})

	t.Run("lookup miss returns error", func(t *testing.T) {
		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "rust",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.Added,
				NewSpec: "1.80.0",
			},
		}
		_, err := buildResolved(&w, changes, client, nil, []string{"linux-amd64"}, false)
		if err == nil {
			t.Fatal("expected error for unknown language, got nil")
		}
		if !strings.Contains(err.Error(), `looking up languages "rust"`) {
			t.Errorf("error = %q, want it to mention looking up languages \"rust\"", err)
		}
	})

	t.Run("missing platform fails when allowPartial is false", func(t *testing.T) {
		// go 1.21.0 in testLangGoFile only has linux/amd64, not darwin/arm64.
		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "go",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.Added,
				NewSpec: "1.21.0",
			},
		}
		_, err := buildResolved(&w, changes, client, nil, []string{"linux-amd64", "darwin-arm64"}, false)
		if err == nil {
			t.Fatal("expected error when platform is missing and allowPartial is false, got nil")
		}
		if !strings.Contains(err.Error(), "darwin-arm64") {
			t.Errorf("error = %q, want it to name missing platform darwin-arm64", err)
		}
		if !strings.Contains(err.Error(), "--allow-partial") {
			t.Errorf("error = %q, want hint mentioning --allow-partial", err)
		}
		if !strings.Contains(w.String(), "no artifact for darwin-arm64") {
			t.Errorf("warning = %q, want it to mention no artifact for darwin-arm64", w.String())
		}
	})

	t.Run("missing platform warns and continues when allowPartial is true", func(t *testing.T) {
		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "go",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.Added,
				NewSpec: "1.21.0",
			},
		}
		resolved, err := buildResolved(&w, changes, client, nil, []string{"linux-amd64", "darwin-arm64"}, true)
		if err != nil {
			t.Fatalf("buildResolved(allowPartial=true): %v", err)
		}
		if !strings.Contains(w.String(), "no artifact for darwin-arm64") {
			t.Errorf("warning = %q, want it to mention no artifact for darwin-arm64", w.String())
		}
		entry, ok := resolved.Languages["go"]
		if !ok {
			t.Fatalf("missing go entry in resolved.Languages")
		}
		if len(entry.Artifacts) != 1 {
			t.Fatalf("len(Artifacts) = %d, want 1", len(entry.Artifacts))
		}
		if entry.Artifacts[0].Platform != "linux" || entry.Artifacts[0].Arch != "amd64" {
			t.Errorf("artifact = %s/%s, want linux/amd64", entry.Artifacts[0].Platform, entry.Artifacts[0].Arch)
		}
	})

	t.Run("PlatformMissing resolves only current platform and preserves others", func(t *testing.T) {
		otherPlatform, otherArch := "linux", "amd64"
		if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
			otherPlatform, otherArch = "darwin", "arm64"
		}
		currentPlat := runtime.GOOS + "-" + runtime.GOARCH
		otherPlat := otherPlatform + "-" + otherArch

		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "go",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.PlatformMissing,
				NewSpec: "1.22.0",
			},
		}

		resolved, err := buildResolved(&w, changes, client, nil, []string{otherPlat, currentPlat}, false)
		if err != nil {
			t.Fatalf("buildResolved(PlatformMissing): %v", err)
		}
		if w.Len() != 0 {
			t.Errorf("unexpected warning output: %q", w.String())
		}

		entry, ok := resolved.Languages["go"]
		if !ok {
			t.Fatalf("missing go entry in resolved.Languages")
		}
		if len(entry.Artifacts) != 1 {
			t.Fatalf("len(Artifacts) = %d, want 1", len(entry.Artifacts))
		}
		if entry.Artifacts[0].Platform != runtime.GOOS || entry.Artifacts[0].Arch != runtime.GOARCH {
			t.Errorf("artifact = %s/%s, want %s/%s",
				entry.Artifacts[0].Platform, entry.Artifacts[0].Arch, runtime.GOOS, runtime.GOARCH)
		}

		// Applying the resolved change must keep the previously pinned
		// platform's URL and checksum untouched while appending the new one.
		pinnedOther := lockfile.Artifact{
			Platform: otherPlatform,
			Arch:     otherArch,
			URL:      "https://pinned.example/go.tar.gz",
			Checksum: "sha256:pinned",
			Size:     123,
		}
		lock := &lockfile.Lockfile{
			Meta: lockfile.Meta{Platforms: []string{otherPlat}},
			Languages: []lockfile.Entry{
				{
					Name:      "go",
					Spec:      "1.22.0",
					Version:   "1.22.0",
					Source:    lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{pinnedOther},
				},
			},
		}
		lock.Apply(changes, resolved)

		gotArts := lock.Languages[0].Artifacts
		if len(gotArts) != 2 {
			t.Fatalf("after Apply len(Artifacts) = %d, want 2", len(gotArts))
		}
		if gotArts[0] != pinnedOther {
			t.Errorf("existing platform artifact was overwritten:\n got %+v\nwant %+v", gotArts[0], pinnedOther)
		}
		if gotArts[1].Platform != runtime.GOOS || gotArts[1].Arch != runtime.GOARCH {
			t.Errorf("added artifact = %s/%s, want %s/%s",
				gotArts[1].Platform, gotArts[1].Arch, runtime.GOOS, runtime.GOARCH)
		}
	})

	t.Run("SpecChanged resolves all platforms in union", func(t *testing.T) {
		var w bytes.Buffer
		changes := []lockfile.Change{
			{
				Name:    "go",
				Section: lockfile.SectionLanguage,
				Kind:    lockfile.SpecChanged,
				OldSpec: "1.21.0",
				NewSpec: "1.22.0",
			},
		}

		resolved, err := buildResolved(&w, changes, client, nil, []string{"linux-amd64", "darwin-arm64"}, false)
		if err != nil {
			t.Fatalf("buildResolved(SpecChanged): %v", err)
		}
		if w.Len() != 0 {
			t.Errorf("unexpected warning output: %q", w.String())
		}

		entry, ok := resolved.Languages["go"]
		if !ok {
			t.Fatalf("missing go entry in resolved.Languages")
		}
		gotPlats := make([]string, len(entry.Artifacts))
		for i, a := range entry.Artifacts {
			gotPlats[i] = a.Platform + "-" + a.Arch
		}
		wantPlats := []string{"linux-amd64", "darwin-arm64"}
		if !slices.Equal(gotPlats, wantPlats) {
			t.Errorf("resolved platforms = %v, want %v", gotPlats, wantPlats)
		}
	})

	t.Run("c and cpp together resolves only c", func(t *testing.T) {
		var w bytes.Buffer
		cfg := config.Config{
			Languages: config.Languages{
				"c":   "gcc@12.2.1",
				"cpp": "gcc@12.2.1",
			},
		}
		changes := lockfile.Diff(cfg, &lockfile.Lockfile{}, nil, "linux", "amd64")

		resolved, err := buildResolved(&w, changes, client, nil, []string{"linux-amd64"}, false)
		if err != nil {
			t.Fatalf("buildResolved(c+cpp): %v", err)
		}
		if len(resolved.Languages) != 1 {
			t.Fatalf("len(resolved.Languages) = %d, want 1 (only c)", len(resolved.Languages))
		}
		if _, ok := resolved.Languages["cpp"]; ok {
			t.Errorf("resolved.Languages unexpectedly contains cpp")
		}
		entry, ok := resolved.Languages["c"]
		if !ok {
			t.Fatalf("missing c entry in resolved.Languages")
		}
		if entry.Spec != "gcc@12.2.1" || entry.Version != "12.2.1" {
			t.Errorf("c entry = (spec=%q, version=%q), want (gcc@12.2.1, 12.2.1)", entry.Spec, entry.Version)
		}
	})
}

func TestResolvePlatform(t *testing.T) {
	serverURL := registrytest.NewServer(t, "2", testLangGCCFile, testLangGoFile, testToolCmakeFile)
	client, err := registry.NewClient(serverURL)
	if err != nil {
		t.Fatal(err)
	}

	registryCases := []struct {
		name         string
		kind         string
		tool         string
		version      string
		platforms    []string
		wantResolved []string
		wantSkipped  []string
		wantErr      string
	}{
		{
			name:         "all platforms resolve",
			kind:         "languages",
			tool:         "go",
			version:      "1.22.0",
			platforms:    []string{"linux-amd64", "darwin-arm64"},
			wantResolved: []string{"linux-amd64", "darwin-arm64"},
		},
		{
			name:         "missing platform or arch",
			kind:         "languages",
			tool:         "go",
			version:      "1.21.0",
			platforms:    []string{"linux-amd64", "darwin-arm64", "linux-arm64"},
			wantResolved: []string{"linux-amd64"},
			wantSkipped:  []string{"darwin-arm64", "linux-arm64"},
		},
		{
			name:      "other lookup error fails hard",
			kind:      "languages",
			tool:      "go",
			version:   "9.9.9",
			platforms: []string{"linux-amd64", "darwin-arm64"},
			wantErr:   "unknown version",
		},
		{
			name:      "malformed platform string",
			kind:      "languages",
			tool:      "go",
			version:   "1.22.0",
			platforms: []string{"linuxamd64"},
			wantErr:   "malformed entry",
		},
	}
	for _, tc := range registryCases {
		t.Run(tc.name, func(t *testing.T) {
			arts, skipped, err := resolvePlatform(client, tc.kind, tc.tool, tc.version, tc.platforms)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %q, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			gotResolved := make([]string, len(arts))
			for i, a := range arts {
				gotResolved[i] = a.Platform + "-" + a.Arch
			}
			if !slices.Equal(gotResolved, tc.wantResolved) {
				t.Errorf("resolved = %v, want %v", gotResolved, tc.wantResolved)
			}
			if !slices.Equal(skipped, tc.wantSkipped) {
				t.Errorf("skipped = %v, want %v", skipped, tc.wantSkipped)
			}
		})
	}
}

func TestBuildMeta(t *testing.T) {
	serverURL := registrytest.NewServer(t, "2")
	client, err := registry.NewClient(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Compendium: config.Compendium{Name: "my-test-app"},
		Registry:   config.Registry{Source: "public"},
	}

	got := buildMeta(cfg, client)

	if got.Schema != lockfile.CurrentSchema {
		t.Errorf("Schema = %d, want %d", got.Schema, lockfile.CurrentSchema)
	}
	if got.Project != "my-test-app" {
		t.Errorf("Project = %q, want %q", got.Project, "my-test-app")
	}
	if got.CompendiumVersion != buildinfo.Version {
		t.Errorf("CompendiumVersion = %q, want %q", got.CompendiumVersion, buildinfo.Version)
	}
	wantPlatforms := []string{runtime.GOOS + "-" + runtime.GOARCH}
	if !slices.Equal(got.Platforms, wantPlatforms) {
		t.Errorf("Platforms = %v, want %v", got.Platforms, wantPlatforms)
	}
	if got.Registry.Source != "public" {
		t.Errorf("Registry.Source = %q, want public", got.Registry.Source)
	}
	if got.Registry.IndexVersion != "2" {
		t.Errorf("Registry.IndexVersion = %q, want %q", got.Registry.IndexVersion, "2")
	}
}

func TestPkgDigests(t *testing.T) {
	tests := []struct {
		name string
		in   map[string]pkglock.Result
		want map[string]string
	}{
		{
			name: "nil map",
			in:   nil,
			want: map[string]string{},
		},
		{
			name: "empty map",
			in:   map[string]pkglock.Result{},
			want: map[string]string{},
		},
		{
			name: "keeps digests and drops covers",
			in: map[string]pkglock.Result{
				"npm": {Digest: "sha256:aaa", Covers: []string{"package-lock.json"}},
				"uv":  {Digest: "sha256:bbb", Covers: []string{"uv.lock"}},
			},
			want: map[string]string{
				"npm": "sha256:aaa",
				"uv":  "sha256:bbb",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := pkgDigests(tc.in)
			if got == nil {
				t.Fatal("pkgDigests returned nil map, want non-nil map")
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("pkgDigests() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolvePackages(t *testing.T) {
	t.Run("empty packages", func(t *testing.T) {
		got, missing, err := resolvePackages(t.TempDir(), nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(missing) != 0 {
			t.Errorf("len(missing) = %d, want 0", len(missing))
		}
		if len(got) != 0 {
			t.Errorf("len(got) = %d, want 0", len(got))
		}
	})

	t.Run("resolves existing lockfiles", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "package-lock.json"), `{"lockfileVersion": 3}`)
		writeFile(t, filepath.Join(dir, "uv.lock"), "version = 1\n")

		got, missing, err := resolvePackages(dir, config.Packages{
			"npm": "package-lock.json",
			"uv":  "uv.lock",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(missing) != 0 {
			t.Errorf("len(missing) = %d, want 0", len(missing))
		}
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2", len(got))
		}
		for eco, wantFile := range map[string]string{"npm": "package-lock.json", "uv": "uv.lock"} {
			r, ok := got[eco]
			if !ok {
				t.Fatalf("missing %q in result", eco)
			}
			if !strings.HasPrefix(r.Digest, "sha256:") {
				t.Errorf("%s digest = %q, want sha256: prefix", eco, r.Digest)
			}
			if !slices.Equal(r.Covers, []string{wantFile}) {
				t.Errorf("%s covers = %v, want [%s]", eco, r.Covers, wantFile)
			}
		}
	})

	t.Run("collects missing lockfiles separately from hard errors", func(t *testing.T) {
		dir := t.TempDir()
		got, missing, err := resolvePackages(dir, config.Packages{
			"npm": "package-lock.json",
			"uv":  "uv.lock",
		})
		if err != nil {
			t.Fatalf("unexpected hard error: %v", err)
		}
		if len(missing) != 2 {
			t.Fatalf("len(missing) = %d, want 2", len(missing))
		}
		joined := errors.Join(missing...).Error()
		if !strings.Contains(joined, `"npm"`) || !strings.Contains(joined, `"uv"`) {
			t.Errorf("missing = %q, want it to report both missing ecosystems", joined)
		}
		if len(got) != 0 {
			t.Errorf("len(got) = %d, want 0", len(got))
		}
	})

	t.Run("separates missing lockfiles from hard errors", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "uv.lock"), 0o755); err != nil {
			t.Fatal(err)
		}

		got, missing, err := resolvePackages(dir, config.Packages{
			"npm": "package-lock.json",
			"uv":  "uv.lock",
		})
		if err == nil || !strings.Contains(err.Error(), `"uv"`) {
			t.Errorf("hard error = %v, want uv directory error", err)
		}
		if len(missing) != 1 || !strings.Contains(missing[0].Error(), `"npm"`) {
			t.Errorf("missing = %v, want 1 error for npm", missing)
		}
		if len(got) != 0 {
			t.Errorf("len(got) = %d, want 0", len(got))
		}
	})

	t.Run("mixed vcpkg missing and unreadable is a hard error", func(t *testing.T) {
		dir := t.TempDir()
		sibling := filepath.Join(dir, "vcpkg-configuration.json")
		if err := os.WriteFile(sibling, []byte(`{}`), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(sibling, 0o644) })

		// Skip if permissions are not enforced (e.g. running as root).
		if f, err := os.Open(sibling); err == nil {
			_ = f.Close()
			t.Skip("permissions not enforced in this environment")
		}

		got, missing, err := resolvePackages(dir, config.Packages{
			"vcpkg": "vcpkg.json",
		})
		if err == nil || !strings.Contains(err.Error(), "not readable") {
			t.Errorf("hard error = %v, want unreadable vcpkg-configuration.json error", err)
		}
		if len(missing) != 0 {
			t.Errorf("missing = %v, want empty when another covered file has a hard error", missing)
		}
		if len(got) != 0 {
			t.Errorf("len(got) = %d, want 0", len(got))
		}
	})
}

func TestAllNotFound(t *testing.T) {
	notFound1 := fmt.Errorf("a: %w", pkglock.ErrNotFound)
	notFound2 := fmt.Errorf("b: %w", pkglock.ErrNotFound)
	other := errors.New("permission denied")

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "single not found", err: notFound1, want: true},
		{name: "single other error", err: other, want: false},
		{name: "joined all not found", err: errors.Join(notFound1, notFound2), want: true},
		{name: "joined mixed", err: errors.Join(notFound1, other), want: false},
		{name: "nested joined mixed", err: errors.Join(notFound1, errors.Join(notFound2, other)), want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := allNotFound(tc.err); got != tc.want {
				t.Errorf("allNotFound(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// serveTestTarball builds a single-file gzipped tar archive containing
// hello.txt with content, serves it over HTTP, and returns its URL, sha256
// checksum, and byte size.
func serveTestTarball(t *testing.T, content string) (string, string, int64) {
	t.Helper()
	tarData := registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
		{Name: "hello.txt", Content: []byte(content), Mode: 0o644},
	})
	tarGz := registrytest.CompressGzip(t, tarData)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarGz)
	}))
	t.Cleanup(srv.Close)
	checksum := fmt.Sprintf("sha256:%x", sha256.Sum256(tarGz))
	return srv.URL + "/artifact.tar.gz", checksum, int64(len(tarGz))
}

func TestBuildDownloadItems(t *testing.T) {
	t.Run("selects matching platform and parses @ specs", func(t *testing.T) {
		lock := &lockfile.Lockfile{
			Languages: []lockfile.Entry{
				{
					Name:    "c",
					Spec:    "gcc@12.2.1",
					Version: "12.2.1",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{Platform: "darwin", Arch: "arm64", URL: "https://example.com/gcc-darwin.tar.gz", Checksum: "sha256:aaa", Size: 10},
						{Platform: "linux", Arch: "amd64", URL: "https://example.com/gcc-linux.tar.gz", Checksum: "sha256:bbb", Size: 20, Strip: 1},
					},
				},
			},
			Tools: []lockfile.Entry{
				{
					Name:    "cmake",
					Spec:    "3.28.1",
					Version: "3.28.1",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{Platform: "linux", Arch: "amd64", URL: "https://example.com/cmake.tar.gz", Checksum: "sha256:ccc", Size: 30, Strip: 1, LinkBinFrom: "bin-alt"},
					},
				},
			},
		}

		got, err := buildDownloadItems(lock, "linux", "amd64")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := []installer.InstallItem{
			{
				Name:     "gcc",
				Version:  "12.2.1",
				Platform: "linux",
				Arch:     "amd64",
				Kind:     "languages",
				URL:      "https://example.com/gcc-linux.tar.gz",
				Checksum: "sha256:bbb",
				Strip:    1,
			},
			{
				Name:        "cmake",
				Version:     "3.28.1",
				Platform:    "linux",
				Arch:        "amd64",
				Kind:        "tools",
				URL:         "https://example.com/cmake.tar.gz",
				Checksum:    "sha256:ccc",
				Strip:       1,
				LinkBinFrom: "bin-alt",
			},
		}
		if !slices.Equal(got, want) {
			t.Errorf("buildDownloadItems() = %+v, want %+v", got, want)
		}
	})

	t.Run("errors when entry lacks artifact for platform", func(t *testing.T) {
		lock := &lockfile.Lockfile{
			Languages: []lockfile.Entry{
				{
					Name:    "go",
					Spec:    "1.22.0",
					Version: "1.22.0",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{Platform: "linux", Arch: "amd64", URL: "https://example.com/go.tar.gz", Checksum: "sha256:aaa", Size: 10},
					},
				},
			},
		}

		if _, err := buildDownloadItems(lock, "darwin", "arm64"); err == nil {
			t.Fatal("expected error for missing platform artifact, got nil")
		}
	})
}

func TestInstallCmdFrozenUsesLockOffline(t *testing.T) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	tomlContent := `[compendium]
name = "demo"
version = "1"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"
`

	t.Run("downloads locked artifact when registry is unreachable", func(t *testing.T) {
		t.Chdir(t.TempDir())
		home := t.TempDir()
		t.Setenv("HOME", home)

		lockedURL, lockedChecksum, lockedSize := serveTestTarball(t, "from-locked-url")
		writeFile(t, "compendium.toml", tomlContent)
		lock := &lockfile.Lockfile{
			Meta: lockfile.Meta{
				Schema:            lockfile.CurrentSchema,
				Project:           "demo",
				CompendiumVersion: "0.1.2",
				Platforms:         []string{platform},
				Registry:          lockfile.RegistryMeta{Source: "public", IndexVersion: "2"},
			},
			Languages: []lockfile.Entry{
				{
					Name:    "go",
					Spec:    "1.22.0",
					Version: "1.22.0",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{
							Platform: runtime.GOOS,
							Arch:     runtime.GOARCH,
							URL:      lockedURL,
							Checksum: lockedChecksum,
							Size:     lockedSize,
						},
					},
				},
			},
		}
		if err := lockfile.Write("compendium.lock", lock); err != nil {
			t.Fatalf("lockfile.Write: %v", err)
		}

		cmd := newInstallCmd("http://127.0.0.1:1/unreachable/index.json")
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{"--frozen"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("install --frozen failed: %v", err)
		}

		paths := env.NewPathsWithRoot(filepath.Join(home, ".local", "compendium"))
		gotBytes, err := os.ReadFile(filepath.Join(paths.LanguageDir("go", "1.22.0"), "hello.txt"))
		if err != nil {
			t.Fatalf("reading extracted file: %v", err)
		}
		if string(gotBytes) != "from-locked-url" {
			t.Errorf("extracted content = %q, want %q", string(gotBytes), "from-locked-url")
		}
	})

	t.Run("fails on locked checksum mismatch without contacting registry", func(t *testing.T) {
		t.Chdir(t.TempDir())
		t.Setenv("HOME", t.TempDir())

		lockedURL, _, lockedSize := serveTestTarball(t, "tampered-bytes")
		writeFile(t, "compendium.toml", tomlContent)
		lock := &lockfile.Lockfile{
			Meta: lockfile.Meta{
				Schema:            lockfile.CurrentSchema,
				Project:           "demo",
				CompendiumVersion: "0.1.2",
				Platforms:         []string{platform},
				Registry:          lockfile.RegistryMeta{Source: "public", IndexVersion: "2"},
			},
			Languages: []lockfile.Entry{
				{
					Name:    "go",
					Spec:    "1.22.0",
					Version: "1.22.0",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{
							Platform: runtime.GOOS,
							Arch:     runtime.GOARCH,
							URL:      lockedURL,
							Checksum: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
							Size:     lockedSize,
						},
					},
				},
			},
		}
		if err := lockfile.Write("compendium.lock", lock); err != nil {
			t.Fatalf("lockfile.Write: %v", err)
		}

		cmd := newInstallCmd("http://127.0.0.1:1/unreachable/index.json")
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{"--frozen"})

		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("error = %v, want checksum mismatch", err)
		}
	})
}

func TestInstallCmdUsesLockedArtifactWhenRegistryDiffers(t *testing.T) {
	t.Chdir(t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)

	platform := runtime.GOOS + "-" + runtime.GOARCH
	lockedGoURL, lockedGoChecksum, lockedGoSize := serveTestTarball(t, "from-lock-A")

	// Live registry serves DIFFERENT bytes for go 1.22.0 plus the newly added cmake tool.
	liveGoTar := registrytest.CompressGzip(t, registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
		{Name: "hello.txt", Content: []byte("from-live-registry-B"), Mode: 0o644},
	}))
	liveCmakeTar := registrytest.CompressGzip(t, registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
		{Name: "hello.txt", Content: []byte("from-live-cmake"), Mode: 0o644},
	}))
	indexURL := registrytest.NewServer(
		t, "2",
		registrytest.TestFile{
			Name:       "go",
			Kind:       registrytest.LanguagesFile,
			IndexEntry: registry.IndexEntry{Latest: "1.22.0"},
			Tarball:    liveGoTar,
			File: registry.ToolFile{
				"1.22.0": {
					Platforms: registry.PlatformMap{
						runtime.GOOS: {runtime.GOARCH: {}},
					},
				},
			},
		},
		registrytest.TestFile{
			Name:       "cmake",
			Kind:       registrytest.ToolFile,
			IndexEntry: registry.IndexEntry{Latest: "3.28.1"},
			Tarball:    liveCmakeTar,
			File: registry.ToolFile{
				"3.28.1": {
					Platforms: registry.PlatformMap{
						runtime.GOOS: {runtime.GOARCH: {}},
					},
				},
			},
		},
	)

	// Existing lock pins go to lockedGoURL; compendium.toml keeps go and adds cmake.
	writeFile(t, "compendium.toml", `[compendium]
name = "demo"
version = "1"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"

[tools]
cmake = "3.28.1"
`)

	initialLock := &lockfile.Lockfile{
		Meta: lockfile.Meta{
			Schema:            lockfile.CurrentSchema,
			Project:           "demo",
			CompendiumVersion: "0.1.2",
			Platforms:         []string{platform},
			Registry:          lockfile.RegistryMeta{Source: "public", IndexVersion: "2"},
		},
		Languages: []lockfile.Entry{
			{
				Name:    "go",
				Spec:    "1.22.0",
				Version: "1.22.0",
				Source:  lockfile.SourceRegistry,
				Artifacts: []lockfile.Artifact{
					{
						Platform: runtime.GOOS,
						Arch:     runtime.GOARCH,
						URL:      lockedGoURL,
						Checksum: lockedGoChecksum,
						Size:     lockedGoSize,
					},
				},
			},
		},
	}
	if err := lockfile.Write("compendium.lock", initialLock); err != nil {
		t.Fatalf("lockfile.Write: %v", err)
	}

	cmd := newInstallCmd(indexURL)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	paths := env.NewPathsWithRoot(filepath.Join(home, ".local", "compendium"))

	goBytes, err := os.ReadFile(filepath.Join(paths.LanguageDir("go", "1.22.0"), "hello.txt"))
	if err != nil {
		t.Fatalf("reading extracted go file: %v", err)
	}
	if string(goBytes) != "from-lock-A" {
		t.Errorf("go content = %q, want %q (should use locked artifact, not live registry)", string(goBytes), "from-lock-A")
	}

	cmakeBytes, err := os.ReadFile(filepath.Join(paths.ToolDir("cmake", "3.28.1"), "hello.txt"))
	if err != nil {
		t.Fatalf("reading extracted cmake file: %v", err)
	}
	if string(cmakeBytes) != "from-live-cmake" {
		t.Errorf("cmake content = %q, want %q", string(cmakeBytes), "from-live-cmake")
	}

	updatedLock, err := lockfile.Load("compendium.lock")
	if err != nil {
		t.Fatalf("reloading lockfile: %v", err)
	}
	if len(updatedLock.Languages) != 1 || updatedLock.Languages[0].Artifacts[0].URL != lockedGoURL || updatedLock.Languages[0].Artifacts[0].Checksum != lockedGoChecksum {
		t.Errorf("locked go artifact was overwritten: got %+v", updatedLock.Languages)
	}
	if len(updatedLock.Tools) != 1 || updatedLock.Tools[0].Name != "cmake" {
		t.Errorf("expected cmake in updated lockfile, got %+v", updatedLock.Tools)
	}
}

func TestInstallCmdFastFail(t *testing.T) {
	t.Chdir(t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)

	currentPlat := runtime.GOOS + "-" + runtime.GOARCH
	otherOS, otherArch := "linux", "arm64"
	if runtime.GOOS == "linux" {
		otherOS, otherArch = "darwin", "arm64"
	}
	otherPlat := otherOS + "-" + otherArch

	indexURL := registrytest.NewServer(t, "2",
		registrytest.TestFile{
			Name:       "python",
			Kind:       registrytest.LanguagesFile,
			IndexEntry: registry.IndexEntry{Latest: "3.12.1"},
			File: registry.ToolFile{
				"3.12.1": {
					Platforms: registry.PlatformMap{
						runtime.GOOS: {runtime.GOARCH: {}},
					},
				},
			},
		},
		registrytest.TestFile{
			Name:       "cmake",
			Kind:       registrytest.ToolFile,
			IndexEntry: registry.IndexEntry{Latest: "3.28.1"},
			File: registry.ToolFile{
				"3.28.1": {
					Platforms: registry.PlatformMap{
						runtime.GOOS: {runtime.GOARCH: {}},
						otherOS:      {otherArch: {}},
					},
				},
			},
		},
	)

	writeFile(t, "compendium.toml", `[compendium]
name = "demo"
version = "1"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
python = "3.12.1"

[tools]
cmake = "3.28.1"
`)

	initialLock := &lockfile.Lockfile{
		Meta: lockfile.Meta{
			Schema:            lockfile.CurrentSchema,
			Project:           "demo",
			CompendiumVersion: "0.1.2",
			Platforms:         []string{currentPlat, otherPlat},
			Registry:          lockfile.RegistryMeta{Source: "public", IndexVersion: "2"},
		},
		Languages: []lockfile.Entry{
			{
				Name:    "python",
				Spec:    "3.11.0",
				Version: "3.11.0",
				Source:  lockfile.SourceRegistry,
				Artifacts: []lockfile.Artifact{
					{
						Platform: runtime.GOOS,
						Arch:     runtime.GOARCH,
						URL:      "https://example.com/python-3.11.0.tar.gz",
						Checksum: "sha256:aaa",
						Size:     100,
					},
				},
			},
		},
	}

	if err := lockfile.Write("compendium.lock", initialLock); err != nil {
		t.Fatalf("lockfile.Write: %v", err)
	}
	originalLockfile, err := os.ReadFile("compendium.lock")
	if err != nil {
		t.Fatalf("ReadFile compendium.lock: %v", err)
	}

	// Seed an existing project venv for the previously locked Python version.
	paths := env.NewPathsWithRoot(filepath.Join(home, ".local", "compendium"))
	venvDir := filepath.Join(paths.ProjectDir("demo"), "venv")
	if err := os.MkdirAll(venvDir, 0o755); err != nil {
		t.Fatalf("MkdirAll venv: %v", err)
	}
	writeFile(t, filepath.Join(venvDir, "pyvenv.cfg"), "version = 3.11.0\n")
	writeFile(t, filepath.Join(venvDir, "keep.txt"), "do-not-wipe")

	cmd := newInstallCmd(indexURL)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)

	err = cmd.Execute()
	if err == nil {
		t.Fatal("expected install to fail for missing platform coverage, got nil")
	}
	if !strings.Contains(err.Error(), otherPlat) || !strings.Contains(err.Error(), "--allow-partial") {
		t.Fatalf("error = %q, want it to mention %q and --allow-partial", err, otherPlat)
	}

	if _, err := os.Stat(paths.LanguageDir("python", "3.12.1")); !os.IsNotExist(err) {
		t.Errorf("python 3.12.1 should not have been downloaded, stat err = %v", err)
	}
	if _, err := os.Stat(paths.ToolDir("cmake", "3.28.1")); !os.IsNotExist(err) {
		t.Errorf("cmake 3.28.1 should not have been downloaded, stat err = %v", err)
	}

	gotCfg, err := os.ReadFile(filepath.Join(venvDir, "pyvenv.cfg"))
	if err != nil {
		t.Fatalf("reading venv pyvenv.cfg: %v", err)
	}
	if string(gotCfg) != "version = 3.11.0\n" {
		t.Errorf("venv pyvenv.cfg = %q, want %q", string(gotCfg), "version = 3.11.0\n")
	}

	gotKeep, err := os.ReadFile(filepath.Join(venvDir, "keep.txt"))
	if err != nil {
		t.Fatalf("reading venv keep.txt: %v", err)
	}
	if string(gotKeep) != "do-not-wipe" {
		t.Errorf("venv keep.txt = %q, want %q", string(gotKeep), "do-not-wipe")
	}

	afterLockfile, err := os.ReadFile("compendium.lock")
	if err != nil {
		t.Fatalf("re-reading compendium.lock: %v", err)
	}
	if !bytes.Equal(afterLockfile, originalLockfile) {
		t.Errorf("compendium.lock was modified on rejected install")
	}
}

func TestInstallCmdMissingPackageLockfile(t *testing.T) {
	tomlWithPkg := `[compendium]
name = "demo"
version = "1"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"

[packages]
npm = "package-lock.json"
`

	t.Run("normal install installs tools, omits missing package, and warns", func(t *testing.T) {
		t.Chdir(t.TempDir())
		home := t.TempDir()
		t.Setenv("HOME", home)

		indexURL := registrytest.NewServer(t, "2", registrytest.TestFile{
			Name:       "go",
			Kind:       registrytest.LanguagesFile,
			IndexEntry: registry.IndexEntry{Latest: "1.22.0"},
			File: registry.ToolFile{
				"1.22.0": {
					Platforms: registry.PlatformMap{
						runtime.GOOS: {runtime.GOARCH: {}},
					},
				},
			},
		})
		writeFile(t, "compendium.toml", tomlWithPkg)

		cmd := newInstallCmd(indexURL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)

		if err := cmd.Execute(); err != nil {
			t.Fatalf("install failed: %v", err)
		}

		paths := env.NewPathsWithRoot(filepath.Join(home, ".local", "compendium"))
		if !paths.CheckDir("languages", "go", "1.22.0") {
			t.Errorf("expected go 1.22.0 to be installed")
		}

		lock, err := lockfile.Load("compendium.lock")
		if err != nil {
			t.Fatalf("loading compendium.lock: %v", err)
		}
		if len(lock.Languages) != 1 || lock.Languages[0].Name != "go" {
			t.Errorf("lock.Languages = %+v, want go entry", lock.Languages)
		}
		if len(lock.Packages.Lockfiles) != 0 {
			t.Errorf("lock.Packages.Lockfiles = %+v, want missing package omitted", lock.Packages.Lockfiles)
		}
		if !strings.Contains(errOut.String(), `"npm"`) || !strings.Contains(errOut.String(), "package-lock.json") {
			t.Errorf("stderr = %q, want warning naming missing npm lockfile", errOut.String())
		}
		if strings.Contains(out.String(), "lockfile up to date") {
			t.Errorf("stdout unexpectedly reported lockfile up to date when a package lockfile is missing:\n%s", out.String())
		}
	})

	t.Run("normal install preserves existing digest when package lockfile is deleted", func(t *testing.T) {
		t.Chdir(t.TempDir())
		home := t.TempDir()
		t.Setenv("HOME", home)

		writeFile(t, "compendium.toml", tomlWithPkg)
		initialLock := &lockfile.Lockfile{
			Meta: lockfile.Meta{
				Schema:            lockfile.CurrentSchema,
				Project:           "demo",
				CompendiumVersion: "0.1.2",
				Platforms:         []string{runtime.GOOS + "-" + runtime.GOARCH},
				Registry:          lockfile.RegistryMeta{Source: "public", IndexVersion: "2"},
			},
			Languages: []lockfile.Entry{
				{
					Name:    "go",
					Spec:    "1.22.0",
					Version: "1.22.0",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{
							Platform: runtime.GOOS,
							Arch:     runtime.GOARCH,
							URL:      "https://example.com/go.tar.gz",
							Checksum: "sha256:abc123",
							Size:     123,
						},
					},
				},
			},
			Packages: lockfile.PackagesSection{
				Lockfiles: []lockfile.EcoLockRef{
					{
						Ecosystem: "npm",
						Path:      "package-lock.json",
						Digest:    "sha256:existingdigest",
						Covers:    []string{"package-lock.json"},
					},
				},
			},
		}
		if err := lockfile.Write("compendium.lock", initialLock); err != nil {
			t.Fatalf("lockfile.Write: %v", err)
		}

		// Pre-install go so no downloads are needed, and point at an unreachable
		// registry to verify the missing package does not trigger a lock rewrite.
		paths := env.NewPathsWithRoot(filepath.Join(home, ".local", "compendium"))
		if err := os.MkdirAll(paths.LanguageDir("go", "1.22.0"), 0o755); err != nil {
			t.Fatalf("MkdirAll go: %v", err)
		}

		cmd := newInstallCmd("http://127.0.0.1:1/unreachable/index.json")
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)

		if err := cmd.Execute(); err != nil {
			t.Fatalf("install failed: %v", err)
		}

		afterLock, err := lockfile.Load("compendium.lock")
		if err != nil {
			t.Fatalf("reloading compendium.lock: %v", err)
		}
		if len(afterLock.Packages.Lockfiles) != 1 || afterLock.Packages.Lockfiles[0].Digest != "sha256:existingdigest" {
			t.Errorf("lock.Packages.Lockfiles = %+v, want existing digest preserved", afterLock.Packages.Lockfiles)
		}
		if !strings.Contains(errOut.String(), `"npm"`) || !strings.Contains(errOut.String(), "package-lock.json") {
			t.Errorf("stderr = %q, want warning naming missing npm lockfile", errOut.String())
		}
		if strings.Contains(out.String(), "lockfile up to date") {
			t.Errorf("stdout unexpectedly reported lockfile up to date when a package lockfile is missing:\n%s", out.String())
		}
	})

	t.Run("normal install removes stale entry when package path changes to a missing file", func(t *testing.T) {
		t.Chdir(t.TempDir())
		home := t.TempDir()
		t.Setenv("HOME", home)

		indexURL := registrytest.NewServer(t, "2", registrytest.TestFile{
			Name:       "go",
			Kind:       registrytest.LanguagesFile,
			IndexEntry: registry.IndexEntry{Latest: "1.22.0"},
			File: registry.ToolFile{
				"1.22.0": {
					Platforms: registry.PlatformMap{
						runtime.GOOS: {runtime.GOARCH: {}},
					},
				},
			},
		})

		writeFile(t, "compendium.toml", `[compendium]
name = "demo"
version = "1"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"

[packages]
npm = "new/package-lock.json"
`)
		initialLock := &lockfile.Lockfile{
			Meta: lockfile.Meta{
				Schema:            lockfile.CurrentSchema,
				Project:           "demo",
				CompendiumVersion: "0.1.2",
				Platforms:         []string{runtime.GOOS + "-" + runtime.GOARCH},
				Registry:          lockfile.RegistryMeta{Source: "public", IndexVersion: "2"},
			},
			Languages: []lockfile.Entry{
				{
					Name:    "go",
					Spec:    "1.22.0",
					Version: "1.22.0",
					Source:  lockfile.SourceRegistry,
					Artifacts: []lockfile.Artifact{
						{
							Platform: runtime.GOOS,
							Arch:     runtime.GOARCH,
							URL:      "https://example.com/go.tar.gz",
							Checksum: "sha256:abc123",
							Size:     123,
						},
					},
				},
			},
			Packages: lockfile.PackagesSection{
				Lockfiles: []lockfile.EcoLockRef{
					{
						Ecosystem: "npm",
						Path:      "old/package-lock.json",
						Digest:    "sha256:olddigest",
						Covers:    []string{"old/package-lock.json"},
					},
				},
			},
		}
		if err := lockfile.Write("compendium.lock", initialLock); err != nil {
			t.Fatalf("lockfile.Write: %v", err)
		}

		paths := env.NewPathsWithRoot(filepath.Join(home, ".local", "compendium"))
		if err := os.MkdirAll(paths.LanguageDir("go", "1.22.0"), 0o755); err != nil {
			t.Fatalf("MkdirAll go: %v", err)
		}

		cmd := newInstallCmd(indexURL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)

		if err := cmd.Execute(); err != nil {
			t.Fatalf("install failed: %v", err)
		}

		afterLock, err := lockfile.Load("compendium.lock")
		if err != nil {
			t.Fatalf("reloading compendium.lock: %v", err)
		}
		if len(afterLock.Packages.Lockfiles) != 0 {
			t.Errorf("lock.Packages.Lockfiles = %+v, want stale old/package-lock.json entry removed", afterLock.Packages.Lockfiles)
		}
		if !strings.Contains(errOut.String(), "new/package-lock.json") {
			t.Errorf("stderr = %q, want warning naming new/package-lock.json", errOut.String())
		}
		if strings.Contains(out.String(), "lockfile up to date") {
			t.Errorf("stdout unexpectedly reported lockfile up to date:\n%s", out.String())
		}
	})

	t.Run("frozen install fails when package lockfile is missing", func(t *testing.T) {
		t.Chdir(t.TempDir())
		t.Setenv("HOME", t.TempDir())

		writeFile(t, "compendium.toml", tomlWithPkg)

		cmd := newInstallCmd("http://127.0.0.1:1/unreachable/index.json")
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{"--frozen"})

		err := cmd.Execute()
		if err == nil {
			t.Fatal("expected install --frozen to fail for missing package lockfile, got nil")
		}
		if !strings.Contains(err.Error(), "checking package lockfiles") || !strings.Contains(err.Error(), "package-lock.json") {
			t.Errorf("error = %q, want missing package-lock.json error", err)
		}
		if _, statErr := os.Stat("compendium.lock"); !os.IsNotExist(statErr) {
			t.Errorf("compendium.lock should not exist, stat err = %v", statErr)
		}
	})

	t.Run("hard package error also reports missing lockfiles", func(t *testing.T) {
		t.Chdir(t.TempDir())
		t.Setenv("HOME", t.TempDir())

		writeFile(t, "compendium.toml", `[compendium]
name = "demo"
version = "1"
min_compendium = "0.1.0"

[registry]
source = "public"

[languages]
go = "1.22.0"

[packages]
npm = "package-lock.json"
uv = "uv.lock"
`)
		if err := os.Mkdir("uv.lock", 0o755); err != nil {
			t.Fatalf("Mkdir uv.lock: %v", err)
		}

		cmd := newInstallCmd("http://127.0.0.1:1/unreachable/index.json")
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)

		err := cmd.Execute()
		if err == nil {
			t.Fatal("expected install to fail when uv.lock is a directory, got nil")
		}
		if !strings.Contains(err.Error(), `"npm"`) || !strings.Contains(err.Error(), `"uv"`) {
			t.Errorf("error = %q, want it to report both missing npm and hard uv error", err)
		}
		if _, statErr := os.Stat("compendium.lock"); !os.IsNotExist(statErr) {
			t.Errorf("compendium.lock should not exist, stat err = %v", statErr)
		}
	})
}
