// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

// Package cli implements the compendium command-line interface.
package cli

import (
	"errors"
	"os"

	"github.com/ileanmjr88/compendium/internal/registry"
	"github.com/ileanmjr88/compendium/internal/ui"
	"github.com/spf13/cobra"
)

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "compendium",
		Short:         "Reproducible developer environments, declared in one config.",
		SilenceUsage:  true, // don't dump help text when a command fails
		SilenceErrors: true, // don't print "Error: ..."; Execute does it
	}

	root.AddCommand(
		newVersionCmd(),
		newVersionsCmd(registry.ResolveSource("public")),
		newInstallCmd(),
		newStatusCmd(),
		newEnvCmd(),
		newActivateCmd(),
		newDeactivateCmd(),
	)

	return root
}

// Execute runs the CLI and prints any error it returns to stderr, once, in the
// ui format. errReported is skipped: the command already printed why it
// failed. The error is still returned so main can exit non-zero.
func Execute() error {
	err := newRootCmd().Execute()
	if err != nil && !errors.Is(err, errReported) {
		ui.Fprint(os.Stderr, ui.Fail, err.Error(), "")
	}
	return err
}
