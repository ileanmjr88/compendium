// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/ileanmjr88/compendium/internal/config"
	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/shell"
	"github.com/ileanmjr88/compendium/internal/ui"
	"github.com/spf13/cobra"
)

// newEnvCmd returns the `compendium env` command.
func newEnvCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "env",
		Short: "Print resolved environment variables without changing the shell",
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			errOut := cmd.ErrOrStderr()

			// 1. Load Config
			cfg, result, err := config.Load("compendium.toml")
			if err != nil {
				return fmt.Errorf("loading config: %w", err)
			}

			if result.HasErrors() {
				for _, e := range result.Errors {
					ui.Fprint(errOut, ui.Fail, e, "")
				}
				return fmt.Errorf("compendium.toml has %d error(s)", len(result.Errors))
			}

			if result.HasWarnings() {
				for _, w := range result.Warnings {
					ui.Fprint(errOut, ui.Warning, w, "")
				}
			}

			// 2. Resolve project name
			if cfg.Compendium.Name == "" {
				dir, _ := os.Getwd()
				cfg.Compendium.Name = filepath.Base(dir)
			}

			// 3. Set up paths
			paths, err := env.NewPaths()
			if err != nil {
				return fmt.Errorf("setting up paths: %w", err)
			}

			_, envVars, warnings := shell.ResolveEnv(*cfg, paths)
			for _, w := range warnings {
				ui.Fprint(errOut, ui.Warning, w, "")
			}

			fmt.Fprintln(out)
			fmt.Fprintln(out, "Environment variables:")
			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "  NAME\tACTION\tVALUE")
			for _, v := range envVars {
				fmt.Fprintf(w, "  %s\t%s\t%s\n", v.Name, v.Action, v.Value)
			}
			return w.Flush()
		},
	}
}
