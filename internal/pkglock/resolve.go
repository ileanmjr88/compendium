// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

// Package pkglock checks and hashes declared ecosystem lockfiles.
package pkglock

import (
	"errors"
	"fmt"
	"os"
)

type Result struct {
	Digest string   // "sha256:<hex>"
	Covers []string // project-root-relative, hash-composition order
}

var ErrNotFound = errors.New("not found")

func Resolve(root, ecosystem, declared string) (Result, error) {
	rootPath, err := os.OpenRoot(root)
	if err != nil {
		return Result{}, fmt.Errorf("open root %q: %w", root, err)
	}
	defer func() { _ = rootPath.Close() }()

	paths, err := cover(rootPath, declared)
	if err != nil {
		return Result{}, fmt.Errorf("package %q: covering %q: %w", ecosystem, declared, err)
	}

	if err := preflight(rootPath, ecosystem, paths); err != nil {
		return Result{}, err
	}

	digest, err := digest(rootPath, paths)
	if err != nil {
		return Result{}, fmt.Errorf("package %q: %w", ecosystem, err)
	}

	return Result{Digest: digest, Covers: paths}, nil
}
