// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/ileanmjr88/compendium/internal/registry"
	"github.com/spf13/cobra"
)

// newVersionsCmd returns the `compendium versions [tool]` command, which
// reads the registry index at indexURL.
func newVersionsCmd(indexURL string) *cobra.Command {
	return &cobra.Command{
		Use:   "versions [tool]",
		Short: "List available versions of tools in the registry",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			client, err := registry.NewClient(indexURL)
			if err != nil {
				return err // registry already prefixes "fetching index:"
			}

			if len(args) == 0 {
				printAll(out, client.ListAll())
				return nil
			}

			result, err := client.ListVersions(args[0])
			if err != nil {
				return fmt.Errorf("lookup: %w", err)
			}
			printOne(out, result)
			return nil
		},
	}
}

func printOne(out io.Writer, t *registry.ToolVersions) {
	fmt.Fprintln(out)
	fmt.Fprintf(out, "  %s available versions:\n\n", t.Name)
	for _, v := range t.Versions {
		if v == t.Latest {
			fmt.Fprintf(out, "  %s   ← latest\n", v)
		} else {
			fmt.Fprintf(out, "  %s\n", v)
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "  run 'compendium install' after updating compendium.toml")
}

func printAll(out io.Writer, rows []registry.IndexRow) {
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)

	var currentKind string
	for _, r := range rows {
		if r.Kind != currentKind {
			if currentKind != "" {
				_ = w.Flush()
				fmt.Fprintln(out)
			}
			title := "Languages"
			if r.Kind == "tools" {
				title = "Tools"
			}
			fmt.Fprintf(out, "  %s:\n", title)
			currentKind = r.Kind
		}
		plural := "versions"
		if r.Count == 1 {
			plural = "version"
		}
		_, _ = fmt.Fprintf(w, "    %s\t%s\t(%d %s)\n", r.Name, r.Latest, r.Count, plural)
	}
	_ = w.Flush()
	fmt.Fprintln(out)
	fmt.Fprintln(out, "  run 'compendium versions <tool>' to see all versions of one tool")
}
