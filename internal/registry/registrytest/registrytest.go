// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

// Package registrytest provides a fake registry server for tests.
package registrytest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ileanmjr88/compendium/internal/registry"
)

const DefaultTarContent = "hello install cmd!"

// FileKind is the index bucket a TestFile is listed under.
type FileKind string

// Index buckets. Values match the kind strings registry.Client.Lookup accepts.
const (
	LanguagesFile FileKind = "languages"
	ToolFile      FileKind = "tools"
)

// TestFile is one tool or language the fake registry serves.
type TestFile struct {
	Name string
	Kind FileKind
	// IndexEntry is this file's index listing. Set Latest; the server
	// overwrites Versions (len(File)) and File (<kind>/<name>.json).
	IndexEntry registry.IndexEntry
	File       registry.ToolFile
	Tarball    []byte
}

type TarFile struct {
	Name    string
	Content []byte
	Mode    int64
}

func CreateTarContent(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	content := []byte(DefaultTarContent)

	if err := tw.WriteHeader(&tar.Header{
		Name: "hello.txt",
		Mode: 0o644,
		Size: int64(len(content)),
	}); err != nil {
		t.Fatalf("tar content header: %v", err)
	}

	if _, err := tw.Write(content); err != nil {
		t.Fatalf("tar content write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar content close: %v", err)
	}
	return buf.Bytes()
}

// CreateTarFromFiles produces an uncompressed tar archive containing the given
// regular files. Parent directories are written implicitly: untar's MkdirAll
// handles them at extraction time, matching how some real archives (CMake's
// .app bundle, etc.) lay out nested paths without explicit dir entries.
func CreateTarFromFiles(t *testing.T, files []TarFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: f.Name,
			Mode: f.Mode,
			Size: int64(len(f.Content)),
		}); err != nil {
			t.Fatalf("tar header %s: %v", f.Name, err)
		}
		if _, err := tw.Write(f.Content); err != nil {
			t.Fatalf("tar write %s: %v", f.Name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	return buf.Bytes()
}

func CompressGzip(t *testing.T, tarData []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)

	if _, err := gz.Write(tarData); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func NewServer(t *testing.T, version string, files ...TestFile) string {
	t.Helper()
	index := registry.Index{
		Version:   version,
		Languages: make(map[string]registry.IndexEntry),
		Tools:     make(map[string]registry.IndexEntry),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewEncoder(w).Encode(index); err != nil {
			t.Errorf("registrytest: encoding index: %v", err)
		}
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	defaultTarball := CompressGzip(t, CreateTarContent(t))
	for _, file := range files {
		entry := file.IndexEntry
		entry.Versions = len(file.File)
		entry.File = string(file.Kind) + "/" + file.Name + ".json"

		tarball := file.Tarball
		tarPath := "/" + string(file.Kind) + "/" + file.Name + ".tar.gz"
		if tarball == nil {
			tarball = defaultTarball
		}

		switch file.Kind {
		case LanguagesFile:
			index.Languages[file.Name] = entry
		case ToolFile:
			index.Tools[file.Name] = entry
		default:
			t.Fatalf("registrytest: %s has unknown kind %q", file.Name, file.Kind)
		}

		cloned := make(registry.ToolFile, len(file.File))
		for verKey, ver := range file.File {
			platforms := make(registry.PlatformMap, len(ver.Platforms))
			for osName, archMap := range ver.Platforms {
				arches := make(registry.ArchMap, len(archMap))
				for arch, art := range archMap {
					if art.URL == "" {
						art.URL = srv.URL + tarPath
					}
					if art.Checksum == "" {
						art.Checksum = fmt.Sprintf("sha256:%x", sha256.Sum256(tarball))
					}
					if art.Size == 0 {
						art.Size = int64(len(tarball))
					}
					arches[arch] = art
				}
				platforms[osName] = arches
			}
			cloned[verKey] = registry.VersionEntry{
				Depends:   ver.Depends,
				Platforms: platforms,
			}
		}

		mux.HandleFunc("/"+entry.File, func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewEncoder(w).Encode(cloned); err != nil {
				t.Errorf("registrytest: encoding %s: %v", entry.File, err)
			}
		})

		mux.HandleFunc(tarPath, func(w http.ResponseWriter, r *http.Request) {
			if _, err := w.Write(tarball); err != nil {
				t.Errorf("registrytest: tarball %s: %v", tarPath, err)
			}
		})

	}

	return srv.URL + "/index.json"
}
