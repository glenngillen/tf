// SPDX-License-Identifier: GPL-3.0-only

// Command tf-release prepares tf's darwin/arm64 Homebrew release locally. It
// never uploads, tags, pushes, changes repository visibility or contacts an
// infrastructure provider.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tf/internal/release"
)

const usage = `usage: tf-release <command> [flags]

commands:
  licenses sync     stage third_party/ license texts for the linked darwin/arm64 code
  licenses verify   check third_party/ against the linked code and recorded digests
  package           build, verify and archive one artifact from a pinned commit
  formula           render a Homebrew formula from a release manifest
  verify-formula    check a formula file against a release manifest
  rehearse          run the isolated Homebrew install/upgrade rehearsal (macOS 14+ arm64)
`

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "tf-release:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return errors.New("missing command")
	}
	r := release.OSRunner{}
	switch args[0] {
	case "licenses":
		if len(args) < 2 || (args[1] != "sync" && args[1] != "verify") {
			return errors.New("usage: tf-release licenses sync|verify --go <go>")
		}
		return licenses(ctx, r, args[1], args[2:], stdout)
	case "package":
		return pkg(ctx, r, args[1:], stdout)
	case "formula":
		return formula(args[1:], stdout)
	case "verify-formula":
		return verifyFormula(args[1:], stdout)
	case "rehearse":
		return rehearse(ctx, r, args[1:], stdout)
	}
	fmt.Fprint(stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

func repoRoot(ctx context.Context, r release.Runner) (string, error) {
	res := r.Run(ctx, release.Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}})
	if !res.OK() {
		return "", fmt.Errorf("not inside a git repository: %s", res.Stderr)
	}
	return filepath.EvalSymlinks(strings.TrimSpace(string(res.Stdout)))
}

func abs(p string) string {
	if p == "" {
		return ""
	}
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(a)); err == nil {
		return filepath.Join(dir, filepath.Base(a))
	}
	return a
}

func licenses(ctx context.Context, r release.Runner, mode string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("licenses "+mode, flag.ContinueOnError)
	goBin := fs.String("go", "go", "Go toolchain executable (the release toolchain)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	repo, err := repoRoot(ctx, r)
	if err != nil {
		return err
	}
	res, err := release.SyncLicenses(ctx, r, *goBin, repo, os.Environ())
	if err != nil {
		return err
	}
	dir := filepath.Join(repo, "third_party")
	paths := make([]string, 0, len(res.Files))
	for p := range res.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if mode == "sync" {
		for _, p := range paths {
			dst := filepath.Join(dir, filepath.FromSlash(p))
			if !release.InsideDir(dir, dst) {
				return fmt.Errorf("refusing to write outside third_party: %s", p)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, res.Files[p], 0o644); err != nil {
				return err
			}
		}
		fmt.Fprintf(stdout, "staged %d files for %d components in %s\n", len(paths), len(res.Inventory.Components), dir)
		return nil
	}
	var problems []string
	for _, p := range paths {
		have, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil || !bytes.Equal(have, res.Files[p]) {
			problems = append(problems, "third_party/"+p+" is missing or differs from the linked code's material")
		}
	}
	committed, err := os.ReadFile(filepath.Join(dir, "inventory.json"))
	if err == nil {
		inv, perr := release.ParseInventory(committed)
		if perr != nil {
			problems = append(problems, perr.Error())
		} else {
			problems = append(problems, release.FileProblems(os.DirFS(dir), inv)...)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("licensing material incomplete:\n%s", strings.Join(problems, "\n"))
	}
	fmt.Fprintf(stdout, "verified %d files for %d components (toolchain %s)\n", len(paths), len(res.Inventory.Components), res.Inventory.Components[0].Version)
	return nil
}

func pkg(ctx context.Context, r release.Runner, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("package", flag.ContinueOnError)
	kind := fs.String("kind", string(release.KindProduction), "production or synthetic-predecessor")
	rev := fs.String("revision", "", "full commit hash to build (required)")
	goBin := fs.String("go", "go", "Go toolchain executable")
	out := fs.String("out", "", "fresh output directory inside the repository (required)")
	work := fs.String("work", "", "fresh work directory inside the repository (required)")
	proxy := fs.String("module-proxy", "", "GOPROXY for the worktree-local module cache (default: file:// of the host module download cache)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *rev == "" || *out == "" || *work == "" {
		return errors.New("--revision, --out and --work are required")
	}
	repo, err := repoRoot(ctx, r)
	if err != nil {
		return err
	}
	if *proxy == "" {
		res := r.Run(ctx, release.Command{Name: *goBin, Args: []string{"env", "GOMODCACHE"}})
		if !res.OK() {
			return fmt.Errorf("go env GOMODCACHE failed: %s", res.Stderr)
		}
		*proxy = "file://" + filepath.Join(strings.TrimSpace(string(res.Stdout)), "cache", "download")
	}
	goPath := *goBin
	if strings.Contains(goPath, string(filepath.Separator)) {
		goPath = abs(goPath)
	}
	res, err := release.Package(ctx, r, release.PackageOptions{
		Kind: release.Kind(*kind), Revision: *rev, Repo: repo, GoBin: goPath,
		OutDir: abs(*out), WorkDir: abs(*work), ModuleProxy: *proxy, BaseEnv: os.Environ(),
	})
	if err != nil {
		return err
	}
	m := res.Manifest
	fmt.Fprintf(stdout, "archive   %s\nsha256    %s\nsize      %d\nbinary    %s (%d bytes)\nmin macOS (binary) %s; supported floor %s\nmanifest  %s\n",
		res.ArchivePath, m.Archive.SHA256, m.Archive.Size, m.Binary.SHA256, m.Binary.Size, m.Binary.MachO.MinOS, m.Identity.MinMacOS, res.ManifestPath)
	return nil
}

func loadManifest(path string) (release.Manifest, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return release.Manifest{}, "", err
	}
	m, err := release.ParseManifest(raw)
	return m, release.SHA256Hex(raw), err
}

func formula(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("formula", flag.ContinueOnError)
	manifest := fs.String("manifest", "", "release manifest (required)")
	variant := fs.String("variant", string(release.VariantProduction), "production or rehearsal")
	url := fs.String("url", "", "absolute file:// archive URL (rehearsal only)")
	out := fs.String("out", "", "output file; must not exist (default stdout)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	m, digest, err := loadManifest(*manifest)
	if err != nil {
		return err
	}
	text, err := release.RenderFormula(m, digest, release.Variant(*variant), *url)
	if err != nil {
		return err
	}
	if *out == "" {
		_, err = io.WriteString(stdout, text)
		return err
	}
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.WriteString(f, text); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s sha256 %s\n", *out, release.SHA256Hex([]byte(text)))
	return nil
}

func verifyFormula(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("verify-formula", flag.ContinueOnError)
	manifest := fs.String("manifest", "", "release manifest (required)")
	variant := fs.String("variant", string(release.VariantProduction), "production or rehearsal")
	path := fs.String("formula", "", "formula file (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	m, _, err := loadManifest(*manifest)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(*path)
	if err != nil {
		return err
	}
	if err := release.VerifyFormula(string(text), m, release.Variant(*variant)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s matches manifest %s (%s %s, archive %s)\n", *path, *manifest, m.Identity.Kind, m.Identity.Version, m.Archive.SHA256)
	return nil
}

func rehearse(ctx context.Context, r release.Runner, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("rehearse", flag.ContinueOnError)
	brew := fs.String("brew", "", "isolated Homebrew brew executable inside the repository (required)")
	stage := fs.String("stage", "", "fresh staging directory inside the repository (required)")
	pm := fs.String("production-manifest", "", "0.1.0 manifest.json (required)")
	pa := fs.String("production-archive", "", "0.1.0 archive (required)")
	qm := fs.String("predecessor-manifest", "", "synthetic predecessor manifest.json (required)")
	qa := fs.String("predecessor-archive", "", "synthetic predecessor archive (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	for _, v := range []string{*brew, *stage, *pm, *pa, *qm, *qa} {
		if v == "" {
			return errors.New("--brew, --stage and all four artifact flags are required")
		}
	}
	repo, err := repoRoot(ctx, r)
	if err != nil {
		return err
	}
	s, err := release.Rehearse(ctx, r, release.RehearsalConfig{
		Repo: repo, Stage: abs(*stage), Brew: abs(*brew),
		Production:  release.ArtifactInput{Manifest: abs(*pm), Archive: abs(*pa)},
		Predecessor: release.ArtifactInput{Manifest: abs(*qm), Archive: abs(*qa)},
	})
	if err != nil {
		return err
	}
	fmt.Fprint(stdout, release.RenderRehearsalSummary(s))
	if !s.Passed() {
		return fmt.Errorf("rehearsal %s; evidence in %s", s.Status, filepath.Join(abs(*stage), "evidence"))
	}
	return nil
}
