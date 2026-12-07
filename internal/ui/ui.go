// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"io"
	"os"

	"github.com/schollz/progressbar/v3"
)

const (
	Green  = "\033[32m"
	Red    = "\033[31m"
	Yellow = "\033[33m"
	Blue   = "\033[34m"
	Reset  = "\033[0m"
)

const (
	Action   = Blue + "→" + Reset
	Success  = Green + "✓" + Reset
	Fail     = Red + "✗" + Reset
	Download = Yellow + "↓" + Reset
	Warning  = Yellow + "!" + Reset
)

func fprintIndented(w io.Writer, indent, symbol, message, detail string) {
	if detail != "" {
		fmt.Fprintf(w, "%s%s %s  %s\n", indent, symbol, message, detail)
	} else {
		fmt.Fprintf(w, "%s%s %s\n", indent, symbol, message)
	}
}

func Fprint(w io.Writer, symbol, message, detail string) {
	fprintIndented(w, "  ", symbol, message, detail)
}

func FprintDetail(w io.Writer, symbol, message, detail string) {
	fprintIndented(w, "    ", symbol, message, detail)
}

func Print(symbol, message, detail string)       { Fprint(os.Stdout, symbol, message, detail) }
func PrintDetail(symbol, message, detail string) { FprintDetail(os.Stdout, symbol, message, detail) }

// ProgressBar returns a download progress bar that writes to os.Stdout.
func ProgressBar(size int64, name string) *progressbar.ProgressBar {
	return FprogressBar(os.Stdout, size, name)
}

// FprogressBar returns a download progress bar that writes to w.
func FprogressBar(w io.Writer, size int64, name string) *progressbar.ProgressBar {
	return progressbar.NewOptions64(
		size,
		progressbar.OptionSetWriter(w),
		progressbar.OptionSetDescription("  "+Download+" "+name),
		progressbar.OptionSetWidth(40),
		progressbar.OptionShowBytes(true),
		progressbar.OptionShowCount(),
		progressbar.OptionOnCompletion(func() { fmt.Fprintln(w) }),
		progressbar.OptionSetTheme(progressbar.Theme{
			Saucer:        "█",
			SaucerPadding: " ",
			BarStart:      "|",
			BarEnd:        "|",
		}),
	)
}
