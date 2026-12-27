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

// Flag rule: before adding a knob, ask "is this a property of the project,
// or of this invocation?"
//
//   - Invocation: a flag. It changes how this one run behaves.
//   - Project: a compendium.toml setting, so every teammate and CI gets it
//     without remembering to pass anything. A flag may override it for one run.
//
// Current flags:
//
//	install --frozen         invocation: this run must not resolve (CI)
//	install --locked         invocation: alias for --frozen
//	install --allow-partial  invocation: accept a platform gap this time
//
// Planned:
//
//	--with-packages          project: compendium.toml setting, flag overrides
//
// Flag state lives in each command's constructor (e.g. installOpts), never
// in package-level variables, so commands built in tests don't share state.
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
		newInstallCmd(registry.ResolveSource("public")),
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
