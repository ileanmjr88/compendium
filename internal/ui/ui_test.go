// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// captureOutput redirects stdout, runs fn, and returns what was printed
func captureOutput(fn func()) string {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	fn()

	w.Close()
	os.Stdout = old

	out, _ := io.ReadAll(r)
	return string(out)
}

func TestPrint(t *testing.T) {
	t.Run("with detail", func(t *testing.T) {
		out := captureOutput(func() {
			Print(Success, "checksum ok", "sha256:abc123")
		})

		if !strings.Contains(out, "checksum ok") {
			t.Errorf("expected output to contain 'checksum ok', got '%s'", out)
		}
		if !strings.Contains(out, "sha256:abc123") {
			t.Errorf("expected output to contain 'sha256:abc123', got '%s'", out)
		}
	})

	t.Run("without detail", func(t *testing.T) {
		out := captureOutput(func() {
			Print(Action, "resolving languages", "")
		})

		if !strings.Contains(out, "resolving languages") {
			t.Errorf("expected output to contain 'resolving languages', got '%s'", out)
		}
	})
}

func TestPrintDetail(t *testing.T) {
	t.Run("with detail", func(t *testing.T) {
		out := captureOutput(func() {
			PrintDetail(Success, "go 1.22.0", "already installed")
		})

		if !strings.Contains(out, "go 1.22.0") {
			t.Errorf("expected output to contain 'go 1.22.0', got '%s'", out)
		}
		if !strings.Contains(out, "already installed") {
			t.Errorf("expected output to contain 'already installed', got '%s'", out)
		}
	})

	t.Run("without detail", func(t *testing.T) {
		out := captureOutput(func() {
			PrintDetail(Action, "cmake 3.28.1", "")
		})

		if !strings.Contains(out, "cmake 3.28.1") {
			t.Errorf("expected output to contain 'cmake 3.28.1', got '%s'", out)
		}
	})
}

func TestPrintWithFailSymbol(t *testing.T) {
	out := captureOutput(func() {
		Print(Fail, "checksum mismatch", "go")
	})

	if !strings.Contains(out, "checksum mismatch") {
		t.Errorf("expected output to contain 'checksum mismatch', got '%s'", out)
	}
}

func TestPrintWithWarningSymbol(t *testing.T) {
	out := captureOutput(func() {
		Print(Warning, "timeout not set", "defaulting to 60s")
	})

	if !strings.Contains(out, "timeout not set") {
		t.Errorf("expected output to contain 'timeout not set', got '%s'", out)
	}
}

func TestProgressBar(t *testing.T) {
	bar := ProgressBar(1024, "go")

	if bar == nil {
		t.Fatal("expected progress bar to not be nil")
	}
}

func TestSymbols(t *testing.T) {
	if !strings.Contains(Action, "→") {
		t.Errorf("Action should contain →")
	}
	if !strings.Contains(Success, "✓") {
		t.Errorf("Success should contain ✓")
	}
	if !strings.Contains(Fail, "✗") {
		t.Errorf("Fail should contain ✗")
	}
	if !strings.Contains(Download, "↓") {
		t.Errorf("Download should contain ↓")
	}
	if !strings.Contains(Warning, "!") {
		t.Errorf("Warning should contain !")
	}
}

func TestFprint(t *testing.T) {
	tests := []struct {
		name   string
		print  func(w io.Writer, symbol, message, detail string)
		symbol string
		msg    string
		detail string
		want   string
	}{
		{"Fprint with detail", Fprint, Success, "checksum ok", "sha256:abc", "  " + Success + " checksum ok  sha256:abc\n"},
		{"Fprint without detail", Fprint, Action, "resolving", "", "  " + Action + " resolving\n"},
		{"FprintDetail with detail", FprintDetail, Success, "go 1.22.0", "already installed", "    " + Success + " go 1.22.0  already installed\n"},
		{"FprintDetail without detail", FprintDetail, Action, "cmake 3.28.1", "", "    " + Action + " cmake 3.28.1\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			tc.print(&buf, tc.symbol, tc.msg, tc.detail)

			if got := buf.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Print and PrintDetail are wrappers; check they still reach stdout with the
// same bytes the F versions produce.
func TestPrintWrappersUseStdout(t *testing.T) {
	var want bytes.Buffer
	Fprint(&want, Success, "ok", "detail")
	FprintDetail(&want, Warning, "nested", "")

	got := captureOutput(func() {
		Print(Success, "ok", "detail")
		PrintDetail(Warning, "nested", "")
	})

	if got != want.String() {
		t.Errorf("got %q, want %q", got, want.String())
	}
}

func TestFprogressBar(t *testing.T) {
	var buf bytes.Buffer
	bar := FprogressBar(&buf, 1024, "go")

	if err := bar.Add(1024); err != nil {
		t.Fatalf("Add: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "go") {
		t.Errorf("bar output missing name %q, got %q", "go", out)
	}
	// OnCompletion must write its newline to w, not to stdout.
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("bar output should end with the completion newline, got %q", out)
	}
}
