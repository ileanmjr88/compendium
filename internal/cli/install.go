// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ileanmjr88/compendium/internal/buildinfo"
	"github.com/ileanmjr88/compendium/internal/config"
	"github.com/ileanmjr88/compendium/internal/env"
	"github.com/ileanmjr88/compendium/internal/installer"
	"github.com/ileanmjr88/compendium/internal/lockfile"
	"github.com/ileanmjr88/compendium/internal/pkglock"
	"github.com/ileanmjr88/compendium/internal/registry"
	"github.com/ileanmjr88/compendium/internal/ui"
	"github.com/spf13/cobra"
)

// installOpts holds the flag values for one `compendium install` run. Each
// newInstallCmd call gets its own, so tests never share flag state.
type installOpts struct {
	// frozen fails the install if compendium.toml has drifted from
	// compendium.lock. Set by --frozen and its alias --locked.
	frozen bool

	// allowPartial lets an install proceed when the registry has no build of
	// a requested version for a platform the lock already covers. Off by
	// default: silently narrowing platform coverage is the failure ION-29
	// exists to prevent.
	allowPartial bool
}

// newInstallCmd returns the `compendium install` command, which resolves new
// lockfile entries against indexURL.
func newInstallCmd(indexURL string) *cobra.Command {
	var opts installOpts

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install everything declared in compendium.toml",
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			errOut := cmd.ErrOrStderr()

			// 1. Load config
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
			for _, w := range result.Warnings {
				ui.Fprint(errOut, ui.Warning, w, "")
			}

			// 2. Load the lock (empty on a first run, fail if corrupt) and diff the
			// toml against it to see what changed.
			lock := &lockfile.Lockfile{}
			lockExisted := false
			lfLoaded, err := lockfile.Load("compendium.lock")
			switch {
			case err == nil:
				lock = lfLoaded
				lockExisted = true
			case errors.Is(err, os.ErrNotExist):
				// no lock file → first run, keep the empty lock
			default:
				return fmt.Errorf("loading lockfile: %w", err)
			}

			// Hash every declared ecosystem lockfile before diffing: Diff compares
			// these against what the lock recorded, and buildResolved writes the new
			// values back. A missing or unreadable file is fatal during install.
			pkgs, missingPkgs, err := resolvePackages(".", cfg.Packages)
			if err != nil {
				return fmt.Errorf("checking package lockfiles: %w", errors.Join(append(missingPkgs, err)...))
			}
			if opts.frozen && len(missingPkgs) > 0 {
				return fmt.Errorf("checking package lockfiles: %w", errors.Join(missingPkgs...))
			}

			changes := lockfile.Diff(*cfg, lock, pkgDigests(pkgs), runtime.GOOS, runtime.GOARCH)
			filtered := make([]lockfile.Change, 0, len(changes))
			for _, c := range changes {
				_, ok := pkgs[c.Name]
				if c.Section == lockfile.SectionPackage && !ok {
					switch c.Kind {
					case lockfile.Added, lockfile.DigestChange:
						continue // drop it
					case lockfile.SpecChanged:
						c.Kind = lockfile.Removed
					}
				}
				filtered = append(filtered, c)
			}
			changes = filtered
			needsLockUpdate := len(changes) > 0 || !lockExisted
			if opts.frozen && needsLockUpdate {
				return errors.New("compendium.lock is out of date: run `compendium install` to update it")
			}

			// Resolve project name: explicit or cwd basename
			if cfg.Compendium.Name == "" {
				dir, _ := os.Getwd()
				cfg.Compendium.Name = filepath.Base(dir)
			}

			// 3. Resolve lockfile changes in memory before touching disk.
			if needsLockUpdate {
				items := installer.Resolve(*cfg)

				ui.Fprint(out, ui.Action, "fetching index", "public")
				client, err := registry.NewClient(indexURL)
				if err != nil {
					return err // NewClient already prefixes "fetching index: "
				}
				ui.Fprint(out, ui.Success, "index ok", "")

				if err := installer.ValidateDeps(items, client, *cfg); err != nil {
					return fmt.Errorf("dependency check: %w", err)
				}

				platforms := unionPlatforms(lock.Meta.Platforms, []string{runtime.GOOS + "-" + runtime.GOARCH})
				resolved, err := buildResolved(errOut, changes, client, pkgs, platforms, opts.allowPartial)
				if err != nil {
					return fmt.Errorf("resolving lockfile entries: %w", err)
				}
				lock.Apply(changes, resolved)
				// Rebuild meta (schema/project/version/registry) but preserve the
				// grow-only platform set. buildMeta seeds only the current platform;
				// folding it into what the lock already carried — from Apply and from
				// other machines — keeps us from dropping platforms on every install.
				meta := buildMeta(*cfg, client)
				meta.Platforms = unionPlatforms(lock.Meta.Platforms, meta.Platforms)
				lock.Meta = meta

			}

			// 4. Set up paths
			paths, err := env.NewPaths()
			if err != nil {
				return fmt.Errorf("setting up paths: %w", err)
			}
			if err := paths.EnsureDirs(); err != nil {
				return fmt.Errorf("creating directories: %w", err)
			}

			// 5. Build download items from the lockfile and filter out already installed
			items, err := buildDownloadItems(lock, runtime.GOOS, runtime.GOARCH)
			if err != nil {
				return fmt.Errorf("building download items: %w", err)
			}
			items = installer.FilterInstalled(items, paths)

			// 6. Download, verify, and extract (skip if nothing to install)
			if len(items) == 0 {
				ui.Fprint(out, ui.Success, "languages/tools already installed", "")
			} else {
				if err := installer.DownloadVerify(items, paths); err != nil {
					return fmt.Errorf("install failed: %w", err)
				}
			}

			// 7. Set up project dirs (venvs, etc.) — always runs so project-level
			// state (venv version, go workspace) reflects the current config even
			// when all languages/tools were already installed globally.
			if err := ensureProjectDirs(errOut, *cfg, paths); err != nil {
				return fmt.Errorf("creating project directories: %w", err)
			}

			// 8. Write the updated lockfile only after downloads succeed. A true no-op
			// leaves the file untouched: no rewrite, no meta drift.
			if needsLockUpdate {
				if err := lockfile.Write("compendium.lock", lock); err != nil {
					return fmt.Errorf("writing lockfile: %w", err)
				}
			} else if len(missingPkgs) == 0 {
				ui.Fprint(out, ui.Success, "lockfile up to date", "")
			}

			if len(missingPkgs) > 0 {
				for _, m := range missingPkgs {
					ui.Fprint(errOut, ui.Warning, m.Error(), "")
				}
			}

			ui.Fprint(out, ui.Success, "environment ready", "")
			return nil
		},
	}

	cmd.Flags().BoolVar(&opts.frozen, "frozen", false, "fail if compendium.toml has drifted from compendium.lock")
	cmd.Flags().BoolVar(&opts.frozen, "locked", false, "alias for --frozen")
	cmd.Flags().BoolVar(&opts.allowPartial, "allow-partial", false, "allow a version with no build for a platform the lock already covers")

	return cmd
}

func ensureProjectDirs(w io.Writer, cfg config.Config, paths *env.Paths) error {
	projectDir := paths.ProjectDir(cfg.Compendium.Name)

	// Go workspace
	if cfg.Languages["go"] != "" {
		for _, sub := range []string{"go", "go/bin"} {
			dir := filepath.Join(projectDir, sub)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("creating go dir: %w", err)
			}
		}
	}

	// Python venv
	if cfg.Languages["python"] != "" {
		venvDir := filepath.Join(projectDir, "venv")
		desired := cfg.Languages["python"]

		needsCreate := true
		versionChanged := false
		if actual, err := readVenvVersion(filepath.Join(venvDir, "pyvenv.cfg")); err == nil {
			if strings.HasPrefix(actual, desired) {
				needsCreate = false
			} else {
				versionChanged = true
			}
		}

		if needsCreate {
			if versionChanged {
				ui.Fprint(w, ui.Warning, "python version changed", "venv recreated — reinstall packages")
			}
			_ = os.RemoveAll(venvDir)
			pythonBin := filepath.Join(paths.LanguageDir("python", desired), "bin", "python3")
			cmd := exec.Command(pythonBin, "-m", "venv", venvDir)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("creating python venv: %s: %w", string(out), err)
			}
		}
	}

	// vcpkg installed packages
	if cfg.Packages["vcpkg"] != "" {
		dir := filepath.Join(projectDir, "vcpkg-installed")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating vcpkg-installed dir: %w", err)
		}
	}

	return nil
}

func readVenvVersion(cfgPath string) (string, error) {
	f, err := os.Open(cfgPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) == "version" {
			return strings.TrimSpace(value), nil
		}
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("reading %s: %w", cfgPath, err)
	}

	return "", fmt.Errorf("version not found in %s", cfgPath)
}

// buildResolved looks up registry artifacts for each non-Removed change and
// converts them into lockfile entries grouped by section so (*Lockfile).Apply
// can upsert each into the right slice. Added and SpecChanged resolve every
// platform in platforms; PlatformMissing resolves only the current platform so
// already-locked platforms keep their pinned URLs and checksums.
func buildResolved(w io.Writer, changes []lockfile.Change, client *registry.Client, pkgs map[string]pkglock.Result, platforms []string, allowPartial bool) (lockfile.Resolved, error) {
	res := lockfile.Resolved{
		Languages: map[string]lockfile.Entry{},
		Tools:     map[string]lockfile.Entry{},
		Packages:  map[string]lockfile.EcoLockRef{},
	}

	for _, c := range changes {
		if c.Kind == lockfile.Removed {
			continue // nothing to resolve for a removal
		}

		localPlats := platforms
		if c.Kind == lockfile.PlatformMissing {
			localPlats = []string{runtime.GOOS + "-" + runtime.GOARCH}
		}

		switch c.Section {
		case lockfile.SectionLanguage, lockfile.SectionTool:
			// Look up by the registry name/version parsed from the spec
			// ("gcc@12.2.1" -> gcc, 12.2.1), but keep the config key as the
			// entry Name and the raw value as Spec so Diff stays stable.
			name, version := c.Name, c.NewSpec
			if strings.Contains(c.NewSpec, "@") {
				parts := strings.SplitN(c.NewSpec, "@", 2)
				name, version = parts[0], parts[1]
			}

			kind := "languages"
			if c.Section == lockfile.SectionTool {
				kind = "tools"
			}

			arts, skipped, err := resolvePlatform(client, kind, name, version, localPlats)
			if err != nil {
				return res, fmt.Errorf("looking up %s %q: %w", kind, c.Name, err)
			}

			// The registry has no build of this version for a platform the lock
			// already covers. That is a platform the team demonstrably uses, so
			// pinning this version would hand a teammate something they cannot
			// install. Fail here, where the person choosing the version can still
			// choose a different one, rather than warn and let them find out.
			for _, p := range skipped {
				ui.Fprint(w, ui.Warning, c.Name, "no artifact for "+p)
			}
			if len(skipped) > 0 && !allowPartial {
				return res, fmt.Errorf(
					"%s %q version %s has no build for %s\n"+
						"  compendium.lock already covers that platform, so a teammate there could not install it\n"+
						"  hint: choose a version the registry builds for every platform, or pass --allow-partial",
					kind, c.Name, version, strings.Join(skipped, ", "),
				)
			}

			entry := lockfile.Entry{
				Name:      c.Name,
				Spec:      c.NewSpec,
				Version:   version,
				Source:    lockfile.SourceRegistry,
				Artifacts: arts,
			}

			if c.Section == lockfile.SectionLanguage {
				res.Languages[c.Name] = entry
			} else {
				res.Tools[c.Name] = entry
			}

		case lockfile.SectionPackage:
			// Ecosystem lockfiles aren't registry artifacts. Their digests were
			// already computed by resolvePackages before Diff ran, so this only
			// records what that pass found.
			r := pkgs[c.Name]
			res.Packages[c.Name] = lockfile.EcoLockRef{
				Ecosystem: c.Name,
				Path:      c.NewSpec,
				Digest:    r.Digest,
				Covers:    r.Covers,
			}
		}
	}

	return res, nil
}

func resolvePlatform(client *registry.Client, kind, name, version string, platforms []string) ([]lockfile.Artifact, []string, error) {
	platformArt := make([]lockfile.Artifact, 0, len(platforms))
	var skippedPlatform []string
	for _, p := range platforms {
		platform, arch, ok := strings.Cut(p, "-")
		if !ok {
			return nil, nil, fmt.Errorf(
				"meta.platforms contains a malformed entry %q (expected \"<platform>-<arch>\")\n"+
					"  hint: fix it in compendium.lock, or delete the file and re-run install",
				p,
			)
		}
		art, _, err := client.Lookup(kind, name, version, platform, arch)
		if errors.Is(err, registry.ErrPlatformUnavailable) {
			skippedPlatform = append(skippedPlatform, p)
		} else if err != nil {
			return nil, nil, err
		} else {
			platformArt = append(platformArt, lockfile.Artifact{
				Platform:    platform,
				Arch:        arch,
				URL:         art.URL,
				Checksum:    art.Checksum,
				Size:        art.Size,
				Strip:       art.Strip,
				LinkBinFrom: art.LinkBinFrom,
			})
		}
	}

	return platformArt, skippedPlatform, nil
}

// pkgDigests narrows resolvePackages' output to what Diff needs: ecosystem ->
// digest. Diff has no use for the covered-path list.
func pkgDigests(pkgs map[string]pkglock.Result) map[string]string {
	out := make(map[string]string, len(pkgs))
	for eco, r := range pkgs {
		out[eco] = r.Digest
	}
	return out
}

func allNotFound(err error) bool {
	if err == nil {
		return false
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		subs := joined.Unwrap()
		if len(subs) == 0 {
			return false
		}
		for _, sub := range subs {
			if !allNotFound(sub) {
				return false
			}
		}
		return true
	}
	return errors.Is(err, pkglock.ErrNotFound)
}

func resolvePackages(root string, pkgs config.Packages) (map[string]pkglock.Result, []error, error) {
	out := make(map[string]pkglock.Result, len(pkgs))
	var errs []error
	var missing []error
	for eco, declared := range pkgs {
		r, err := pkglock.Resolve(root, eco, declared)
		if allNotFound(err) {
			missing = append(missing, err)
		} else if err != nil {
			errs = append(errs, err)
		} else {
			out[eco] = r
		}
	}
	return out, missing, errors.Join(errs...)
}

// buildMeta assembles the lock's [meta] block from the current config, the
// running binary's version, and the resolved registry index version.
func buildMeta(cfg config.Config, client *registry.Client) lockfile.Meta {
	platform := runtime.GOOS + "-" + runtime.GOARCH // e.g. "darwin-arm64"
	return lockfile.Meta{
		Schema:            lockfile.CurrentSchema,
		Project:           cfg.Compendium.Name,
		CompendiumVersion: buildinfo.Version,
		Platforms:         []string{platform},
		Registry: lockfile.RegistryMeta{
			Source:       cfg.Registry.Source,
			IndexVersion: client.IndexVersion(),
		},
	}
}

// unionPlatforms appends any platform in `add` not already in `base`,
// preserving order. Grow-only: platforms are never removed here — that is a
// deliberate future command, not a side effect of install (see ION-16).
func unionPlatforms(base, add []string) []string {
	for _, p := range add {
		if !slices.Contains(base, p) {
			base = append(base, p)
		}
	}
	return base
}

// buildDownloadItems converts the lockfile's language and tool entries into
// InstallItems populated with the locked artifact for (platform, arch).
func buildDownloadItems(lock *lockfile.Lockfile, platform, arch string) ([]installer.InstallItem, error) {
	langs, err := buildSectionItems(lock.Languages, "languages", platform, arch)
	if err != nil {
		return nil, err
	}
	tools, err := buildSectionItems(lock.Tools, "tools", platform, arch)
	if err != nil {
		return nil, err
	}
	return append(langs, tools...), nil
}

func buildSectionItems(entries []lockfile.Entry, kind, platform, arch string) ([]installer.InstallItem, error) {
	items := make([]installer.InstallItem, 0, len(entries))
	for _, entry := range entries {
		idx := slices.IndexFunc(entry.Artifacts, func(a lockfile.Artifact) bool {
			return a.Platform == platform && a.Arch == arch
		})
		if idx == -1 {
			return nil, fmt.Errorf("%s entry not found for platform: %s-%s", entry.Name, platform, arch)
		}
		matched := entry.Artifacts[idx]
		name := entry.Name
		if before, _, ok := strings.Cut(entry.Spec, "@"); ok {
			name = before
		}
		items = append(items, installer.InstallItem{
			Name:        name,
			Version:     entry.Version,
			Platform:    platform,
			Arch:        arch,
			Kind:        kind,
			URL:         matched.URL,
			Checksum:    matched.Checksum,
			Strip:       matched.Strip,
			LinkBinFrom: matched.LinkBinFrom,
		})
	}
	return items, nil
}
