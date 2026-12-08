// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"

	"github.com/ileanmjr88/compendium/internal/shell"
	"github.com/spf13/cobra"
)

// newDeactivateCmd returns the `compendium deactivate` command. Its stdout is a
// shell script meant to be sourced, so nothing else may be written there.
func newDeactivateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "deactivate",
		Short: "Print shell script that undoes activate (source it)",
		Long: `Print a POSIX shell script that restores PATH and per-language environment
variables to the values they had before activate.

Like activate, the script has to run in your current shell to take effect.
Source the output rather than executing it.`,
		Example:      "  source <(compendium deactivate)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), shell.DeactivateScript())
			return err
		},
	}
}
