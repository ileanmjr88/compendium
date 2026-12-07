// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"

	"github.com/ileanmjr88/compendium/internal/buildinfo"
)

func TestVersionCmd(t *testing.T) {
	cmd := newVersionCmd()

	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}

	want := fmt.Sprintf(
		"compendium %s\n  commit  %s\n  os/arch %s/%s\n",
		buildinfo.Version, buildinfo.Commit, runtime.GOOS, runtime.GOARCH,
	)

	if got := buf.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
