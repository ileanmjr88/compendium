// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"

	"github.com/ileanmjr88/compendium/internal/config"
	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/installer"
	"github.com/ileanmjr88/compendium/internal/lockfile"
	"github.com/ileanmjr88/compendium/internal/ui"
	"github.com/spf13/cobra"
)

// errReported means the command already printed why it failed; the caller
// should exit non-zero without printing anything more.
var errReported = errors.New("already reported")

// newStatusCmd returns the `compendium status` command.
func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Check whether installed tools match compendium.toml",
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			errOut := cmd.ErrOrStderr()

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

			lock := &lockfile.Lockfile{}
			lockExist := false
			lfLoaded, err := lockfile.Load("compendium.lock")
			switch {
			case err == nil:
				lock = lfLoaded
				lockExist = true
			case errors.Is(err, os.ErrNotExist):
				// first run
			default:
				return fmt.Errorf("loading lockfile: %w", err)
			}

			// status reports, it never fails the build. An entry that could not be
			// hashed is absent from the map, so Diff reports it as drift; print the
			// underlying cause too so the user sees why, not just the symptom.
			pkgs, missingPkgs, err := resolvePackages(".", cfg.Packages)
			pkgErr := errors.Join(append(missingPkgs, err)...)
			if pkgErr != nil {
				ui.Fprint(errOut, ui.Warning, "package lockfiles", pkgErr.Error())
			}

			changes := lockfile.Diff(*cfg, lock, pkgDigests(pkgs), runtime.GOOS, runtime.GOARCH)
			// Drop Added/DigestChange for unresolved packages from the "run
			// compendium install" banner: install cannot create or fix a
			// missing/unreadable ecosystem lockfile, and pkgErr already printed
			// the actionable hint above. Keep SpecChanged/Removed since install
			// can still clean up stale lockfile entries.
			changes = slices.DeleteFunc(changes, func(c lockfile.Change) bool {
				_, ok := pkgs[c.Name]
				return c.Section == lockfile.SectionPackage && !ok &&
					(c.Kind == lockfile.Added || c.Kind == lockfile.DigestChange)
			})
			if len(changes) > 0 {
				if lockExist {
					ui.Fprint(errOut, ui.Warning, "lockfile out of date", "run `compendium install`")
				} else {
					ui.Fprint(errOut, ui.Warning, "no lockfile", "run `compendium install`")
				}
				printChanges(errOut, changes)
			}
			drifted := len(changes) > 0 || pkgErr != nil

			paths, err := env.NewPaths()
			if err != nil {
				return fmt.Errorf("getting paths: %w", err)
			}

			items := installer.Resolve(*cfg)

			if len(items) == 0 {
				if drifted {
					return errReported
				}
				ui.Fprint(out, ui.Success, "nothing to check", "")
				return nil
			}

			missing := 0
			for _, item := range items {
				if paths.CheckDir(item.Kind, item.Name, item.Version) {
					ui.Fprint(out, ui.Success, item.Name, item.Version)
				} else {
					ui.Fprint(out, ui.Fail, item.Name, item.Version+" not installed")
					missing++
				}
			}

			if !drifted && missing == 0 {
				ui.Fprint(out, ui.Success, "environment in sync", "")
				return nil
			}
			if missing > 0 {
				ui.Fprint(errOut, ui.Warning, "environment out of sync", "run 'compendium install' to update")
			}
			return errReported
		},
	}
}

func printChanges(w io.Writer, changes []lockfile.Change) {
	for _, c := range changes {
		section := "language"
		switch c.Section {
		case lockfile.SectionTool:
			section = "tool"
		case lockfile.SectionPackage:
			section = "package"
		}

		switch c.Kind {
		case lockfile.Added:
			ui.Fprint(w, ui.Warning, section+" "+c.Name, "+ "+c.NewSpec)
		case lockfile.Removed:
			ui.Fprint(w, ui.Warning, section+" "+c.Name, "- "+c.OldSpec)
		case lockfile.SpecChanged:
			ui.Fprint(w, ui.Warning, section+" "+c.Name, c.OldSpec+" → "+c.NewSpec)
		case lockfile.PlatformMissing:
			ui.Fprint(w, ui.Warning, section+" "+c.Name, runtime.GOOS+"/"+runtime.GOARCH+" missing")
		case lockfile.DigestChange:
			ui.Fprint(w, ui.Warning, section+" "+c.Name, c.NewSpec+" changed")
		}
	}
}
