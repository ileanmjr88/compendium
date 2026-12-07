// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ileanmjr88/compendium/internal/config"
	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/shell"
	"github.com/spf13/cobra"
)

// newActivateCmd returns the `compendium activate` command. Its stdout is a
// shell script meant to be sourced, so every message goes to stderr and
// nothing is written to stdout unless the whole script can be produced.
func newActivateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "activate",
		Short: "Print shell script that adds Compendium tools to PATH (source it)",
		Long: `Print a POSIX shell script that prepends Compendium-managed tool directories
to PATH and exports per-language environment variables for the project.

The script has to run in your current shell to modify the environment.
That means you must source the output, not execute it directly.`,
		Example:      "  source <(compendium activate)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			errOut := cmd.ErrOrStderr()

			// activate keeps its plain "error: ..." format (no ui symbols), so
			// it prints its own errors and returns errReported to exit 1.
			fail := func(format string, a ...any) error {
				fmt.Fprintf(errOut, "error: "+format+"\n", a...)
				return errReported
			}

			// 1. Load config
			cfg, result, err := config.Load("compendium.toml")
			if err != nil {
				return fail("loading config: %s", err)
			}
			if result.HasErrors() {
				for _, e := range result.Errors {
					fmt.Fprintf(errOut, "error: %s\n", e)
				}
				return errReported
			}
			for _, w := range result.Warnings {
				fmt.Fprintf(errOut, "warning: %s\n", w)
			}

			// Resolve project name: explicit or cwd basename
			if cfg.Compendium.Name == "" {
				dir, _ := os.Getwd()
				cfg.Compendium.Name = filepath.Base(dir)
			}

			// 2. Set up paths
			paths, err := env.NewPaths()
			if err != nil {
				return fail("setting up paths: %s", err)
			}

			// 3. Shell activate script generation
			dirs, envVars, warnings := shell.ResolveEnv(*cfg, paths)
			for _, w := range warnings {
				fmt.Fprintf(errOut, "warning: %s\n", w)
			}

			_, err = fmt.Fprint(cmd.OutOrStdout(), shell.ActivateScript(dirs, envVars))
			return err
		},
	}
}
