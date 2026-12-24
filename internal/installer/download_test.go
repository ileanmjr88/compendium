// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/registry"
	"github.com/ileanmjr88/compendium/internal/registry/registrytest"
)

// newClientForTest constructs a *registry.Client pointed at the given test
// server. Test failures here are fatal — they indicate a broken fixture, not
// a bug in DownloadVerify.
func newClientForTest(t *testing.T, serverURL string) *registry.Client {
	t.Helper()
	c, err := registry.NewClient(serverURL)
	if err != nil {
		t.Fatalf("registry.NewClient: %v", err)
	}
	return c
}

func goTestFile(art registry.Artifact) registrytest.TestFile {
	return registrytest.TestFile{
		Name:       "go",
		Kind:       registrytest.LanguagesFile,
		IndexEntry: registry.IndexEntry{Latest: "1.22.0"},
		File: registry.ToolFile{
			"1.22.0": {
				Platforms: registry.PlatformMap{
					runtime.GOOS: {runtime.GOARCH: art},
				},
			},
		},
	}
}

func cmakeTestFile(art registry.Artifact) registrytest.TestFile {
	return registrytest.TestFile{
		Name:       "cmake",
		Kind:       registrytest.ToolFile,
		IndexEntry: registry.IndexEntry{Latest: "3.28.1"},
		File: registry.ToolFile{
			"3.28.1": {
				Platforms: registry.PlatformMap{
					runtime.GOOS: {runtime.GOARCH: art},
				},
			},
		},
	}
}

func TestDownloadVerify(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		server := registrytest.NewServer(t, "2", goTestFile(registry.Artifact{}))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "go", Version: "1.22.0", Kind: "languages", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		extractedPath := filepath.Join(paths.LanguageDir("go", "1.22.0"), "hello.txt")
		data, err := os.ReadFile(extractedPath)
		if err != nil {
			t.Fatalf("expected extracted file: %v", err)
		}
		if string(data) != registrytest.DefaultTarContent {
			t.Errorf("expected '%s', got '%s'", registrytest.DefaultTarContent, data)
		}
	})

	t.Run("bad checksum", func(t *testing.T) {
		badChecksum := "sha256:0000000000000000000000000000000000000000000000000000000000000000"
		server := registrytest.NewServer(t, "2", goTestFile(registry.Artifact{Checksum: badChecksum}))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "go", Version: "1.22.0", Kind: "languages", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err == nil {
			t.Error("expected error for bad checksum")
		}
	})

	t.Run("registry lookup fails", func(t *testing.T) {
		server := registrytest.NewServer(t, "2", goTestFile(registry.Artifact{}))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		// rust isn't in the index — Lookup should fail before any sub-file fetch.
		items := []InstallItem{
			{Name: "rust", Version: "1.77.0", Kind: "languages", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err == nil {
			t.Error("expected error for tool not in index")
		}
	})

	t.Run("bad artifact URL", func(t *testing.T) {
		// Point the artifact URL at an unreachable host.
		server := registrytest.NewServer(t, "2", goTestFile(registry.Artifact{URL: "http://localhost:99999/test.tar.gz"}))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "go", Version: "1.22.0", Kind: "languages", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err == nil {
			t.Error("expected error for unreachable artifact URL")
		}
	})

	t.Run("success with tool", func(t *testing.T) {
		server := registrytest.NewServer(t, "2", cmakeTestFile(registry.Artifact{}))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "cmake", Version: "3.28.1", Kind: "tools", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		extractedPath := filepath.Join(paths.ToolDir("cmake", "3.28.1"), "hello.txt")
		data, err := os.ReadFile(extractedPath)
		if err != nil {
			t.Fatalf("expected extracted file: %v", err)
		}
		if string(data) != registrytest.DefaultTarContent {
			t.Errorf("expected '%s', got '%s'", registrytest.DefaultTarContent, data)
		}
	})
}

func TestDownloadVerifyLinkBinFrom(t *testing.T) {
	t.Run("creates symlink to app-bundle bin", func(t *testing.T) {
		tarData := registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
			{Name: "CMake.app/Contents/bin/cmake", Content: []byte("fake-binary"), Mode: 0o755},
		})
		cmakeFile := cmakeTestFile(registry.Artifact{LinkBinFrom: "CMake.app/Contents/bin"})
		cmakeFile.Tarball = registrytest.CompressGzip(t, tarData)
		server := registrytest.NewServer(t, "2", cmakeFile)

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "cmake", Version: "3.28.1", Kind: "tools", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		if err := DownloadVerify(items, paths, newClientForTest(t, server)); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		destDir := paths.ToolDir("cmake", "3.28.1")
		linkPath := filepath.Join(destDir, "bin")

		info, err := os.Lstat(linkPath)
		if err != nil {
			t.Fatalf("Lstat %s: %v", linkPath, err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("expected %s to be a symlink, got mode %v", linkPath, info.Mode())
		}

		target, err := os.Readlink(linkPath)
		if err != nil {
			t.Fatalf("Readlink %s: %v", linkPath, err)
		}
		if want := "CMake.app/Contents/bin"; target != want {
			t.Errorf("symlink target = %q, want %q (relative)", target, want)
		}

		// The symlink must resolve end-to-end to the real binary.
		resolvedBin := filepath.Join(linkPath, "cmake")
		if _, err := os.Stat(resolvedBin); err != nil {
			t.Errorf("Stat through symlink %s: %v", resolvedBin, err)
		}
	})

	t.Run("errors when link_bin_from target missing after extract", func(t *testing.T) {
		// Tarball does NOT contain CMake.app/, so the link target won't exist.
		tarData := registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
			{Name: "hello.txt", Content: []byte("not a real install"), Mode: 0o644},
		})
		cmakeFile := cmakeTestFile(registry.Artifact{LinkBinFrom: "CMake.app/Contents/bin"})
		cmakeFile.Tarball = registrytest.CompressGzip(t, tarData)
		server := registrytest.NewServer(t, "2", cmakeFile)

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "cmake", Version: "3.28.1", Kind: "tools", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err == nil {
			t.Fatal("expected error when link_bin_from target is missing, got nil")
		}
	})

	t.Run("errors when bin already exists in tarball", func(t *testing.T) {
		// Tarball has BOTH a top-level bin/ and the app-bundle bin path —
		// a manifest authoring bug we want to surface loudly.
		tarData := registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
			{Name: "bin/cmake", Content: []byte("loose binary"), Mode: 0o755},
			{Name: "CMake.app/Contents/bin/cmake", Content: []byte("real binary"), Mode: 0o755},
		})
		cmakeFile := cmakeTestFile(registry.Artifact{LinkBinFrom: "CMake.app/Contents/bin"})
		cmakeFile.Tarball = registrytest.CompressGzip(t, tarData)
		server := registrytest.NewServer(t, "2", cmakeFile)

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		paths.EnsureDirs()

		items := []InstallItem{
			{Name: "cmake", Version: "3.28.1", Kind: "tools", Platform: runtime.GOOS, Arch: runtime.GOARCH},
		}

		err := DownloadVerify(items, paths, newClientForTest(t, server))
		if err == nil {
			t.Fatal("expected error when bin/ already exists, got nil")
		}
	})
}
