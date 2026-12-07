// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"runtime"

	"github.com/ileanmjr88/compendium/internal/buildinfo"
	"github.com/spf13/cobra"
)

// newVersionCmd returns the `compendium version` command.
func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print Compendium binary version, commit, and platform",
		Run: func(cmd *cobra.Command, args []string) {
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "compendium %s\n", buildinfo.Version)
			fmt.Fprintf(out, "  %-7s %s\n", "commit", buildinfo.Commit)
			fmt.Fprintf(out, "  %-7s %s/%s\n", "os/arch", runtime.GOOS, runtime.GOARCH)
		},
	}
}
