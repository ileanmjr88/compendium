// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package installer

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/registry/registrytest"
)

// serveTarball starts an httptest server that serves tarGz at /artifact.tar.gz
// and returns the URL along with its sha256 checksum.
func serveTarball(t *testing.T, tarGz []byte) (string, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarGz)
	}))
	t.Cleanup(srv.Close)
	checksum := fmt.Sprintf("sha256:%x", sha256.Sum256(tarGz))
	return srv.URL + "/artifact.tar.gz", checksum
}

func TestDownloadVerify(t *testing.T) {
	defaultTarGz := registrytest.CompressGzip(t, registrytest.CreateTarContent(t))

	t.Run("success", func(t *testing.T) {
		url, checksum := serveTarball(t, defaultTarGz)

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:     "go",
				Version:  "1.22.0",
				Kind:     "languages",
				Platform: runtime.GOOS,
				Arch:     runtime.GOARCH,
				URL:      url,
				Checksum: checksum,
			},
		}

		err := DownloadVerify(items, paths)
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
		url, _ := serveTarball(t, defaultTarGz)
		badChecksum := "sha256:0000000000000000000000000000000000000000000000000000000000000000"

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:     "go",
				Version:  "1.22.0",
				Kind:     "languages",
				Platform: runtime.GOOS,
				Arch:     runtime.GOARCH,
				URL:      url,
				Checksum: badChecksum,
			},
		}

		err := DownloadVerify(items, paths)
		if err == nil {
			t.Error("expected error for bad checksum")
		}
	})

	t.Run("missing URL or checksum", func(t *testing.T) {
		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		cases := []struct {
			name string
			item InstallItem
		}{
			{
				name: "missing URL",
				item: InstallItem{
					Name:     "go",
					Version:  "1.22.0",
					Kind:     "languages",
					Platform: runtime.GOOS,
					Arch:     runtime.GOARCH,
					Checksum: "sha256:abc",
				},
			},
			{
				name: "missing checksum",
				item: InstallItem{
					Name:     "go",
					Version:  "1.22.0",
					Kind:     "languages",
					Platform: runtime.GOOS,
					Arch:     runtime.GOARCH,
					URL:      "http://example.com/go.tar.gz",
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if err := DownloadVerify([]InstallItem{tc.item}, paths); err == nil {
					t.Errorf("expected error for %s", tc.name)
				}
			})
		}
	})

	t.Run("bad artifact URL", func(t *testing.T) {
		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:     "go",
				Version:  "1.22.0",
				Kind:     "languages",
				Platform: runtime.GOOS,
				Arch:     runtime.GOARCH,
				URL:      "http://localhost:99999/test.tar.gz",
				Checksum: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
			},
		}

		err := DownloadVerify(items, paths)
		if err == nil {
			t.Error("expected error for unreachable artifact URL")
		}
	})

	t.Run("success with tool", func(t *testing.T) {
		url, checksum := serveTarball(t, defaultTarGz)

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:     "cmake",
				Version:  "3.28.1",
				Kind:     "tools",
				Platform: runtime.GOOS,
				Arch:     runtime.GOARCH,
				URL:      url,
				Checksum: checksum,
			},
		}

		err := DownloadVerify(items, paths)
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
		url, checksum := serveTarball(t, registrytest.CompressGzip(t, tarData))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:        "cmake",
				Version:     "3.28.1",
				Kind:        "tools",
				Platform:    runtime.GOOS,
				Arch:        runtime.GOARCH,
				URL:         url,
				Checksum:    checksum,
				LinkBinFrom: "CMake.app/Contents/bin",
			},
		}

		if err := DownloadVerify(items, paths); err != nil {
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
		url, checksum := serveTarball(t, registrytest.CompressGzip(t, tarData))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:        "cmake",
				Version:     "3.28.1",
				Kind:        "tools",
				Platform:    runtime.GOOS,
				Arch:        runtime.GOARCH,
				URL:         url,
				Checksum:    checksum,
				LinkBinFrom: "CMake.app/Contents/bin",
			},
		}

		err := DownloadVerify(items, paths)
		if err == nil {
			t.Fatal("expected error when link_bin_from target is missing, got nil")
		}
	})

	t.Run("errors when bin already exists in tarball", func(t *testing.T) {
		// Tarball has BOTH a top-level bin/ and the app-bundle bin path:
		// a manifest authoring bug we want to surface loudly.
		tarData := registrytest.CreateTarFromFiles(t, []registrytest.TarFile{
			{Name: "bin/cmake", Content: []byte("loose binary"), Mode: 0o755},
			{Name: "CMake.app/Contents/bin/cmake", Content: []byte("real binary"), Mode: 0o755},
		})
		url, checksum := serveTarball(t, registrytest.CompressGzip(t, tarData))

		tmpDir := t.TempDir()
		paths := env.NewPathsWithRoot(filepath.Join(tmpDir, "compendium"))
		if err := paths.EnsureDirs(); err != nil {
			t.Fatalf("EnsureDirs: %v", err)
		}

		items := []InstallItem{
			{
				Name:        "cmake",
				Version:     "3.28.1",
				Kind:        "tools",
				Platform:    runtime.GOOS,
				Arch:        runtime.GOARCH,
				URL:         url,
				Checksum:    checksum,
				LinkBinFrom: "CMake.app/Contents/bin",
			},
		}

		err := DownloadVerify(items, paths)
		if err == nil {
			t.Fatal("expected error when bin/ already exists, got nil")
		}
	})
}
