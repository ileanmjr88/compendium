// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"testing"

	"github.com/ileanmjr88/compendium/internal/shell"
)

func TestDeactivateCmd(t *testing.T) {
	cmd := newDeactivateCmd()

	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}

	// stdout is sourced by the shell, so it must be exactly the script:
	// no banners, no warnings, nothing extra.
	if got, want := out.String(), shell.DeactivateScript(); got != want {
		t.Errorf("stdout is not exactly the deactivate script\ngot:\n%s\nwant:\n%s", got, want)
	}

	if errOut.Len() != 0 {
		t.Errorf("expected no stderr output, got:\n%s", errOut.String())
	}
}
