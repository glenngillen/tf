// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BuildEnv is the fixed cross-target environment overlay used for dependency
// inspection and release builds.
func BuildEnv() []string {
	return []string{"GOOS=" + TargetGOOS, "GOARCH=" + TargetGOARCH, "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly"}
}

// MergeEnv overlays KEY=VALUE pairs on base.
func MergeEnv(base []string, overlay ...string) []string {
	keys := map[string]bool{}
	for _, kv := range overlay {
		k, _, _ := strings.Cut(kv, "=")
		keys[k] = true
	}
	var out []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !keys[k] {
			out = append(out, kv)
		}
	}
	return append(out, overlay...)
}

// SyncResult is the inventory plus the files to place under third_party/.
type SyncResult struct {
	Inventory Inventory
	Files     map[string][]byte // path relative to third_party/
}

const listFormat = `{{with .Module}}{{if not .Main}}{{.Path}}	{{.Version}}	{{.Dir}}	{{if .Replace}}replaced{{end}}{{end}}{{end}}`

// SyncLicenses inspects the packages actually linked into ./cmd/tf for
// darwin/arm64 with the given Go toolchain and collects their license and
// notice texts plus the toolchain's own LICENSE and PATENTS.
func SyncLicenses(ctx context.Context, r Runner, goBin, repo string, baseEnv []string) (SyncResult, error) {
	env := MergeEnv(baseEnv, BuildEnv()...)
	res := r.Run(ctx, Command{Name: goBin, Args: []string{"env", "GOVERSION", "GOROOT"}, Dir: repo, Env: env})
	if !res.OK() {
		return SyncResult{}, fmt.Errorf("go env failed (exit %d): %s %v", res.ExitCode, res.Stderr, res.Err)
	}
	lines := strings.Split(strings.TrimSpace(string(res.Stdout)), "\n")
	if len(lines) != 2 {
		return SyncResult{}, fmt.Errorf("unexpected go env output %q", res.Stdout)
	}
	goVersion, goroot := strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1])
	if _, err := ParseGoVersion(goVersion); err != nil {
		return SyncResult{}, err
	}

	res = r.Run(ctx, Command{Name: goBin, Args: []string{"list", "-deps", "-f", listFormat, "./cmd/tf"}, Dir: repo, Env: env})
	if !res.OK() {
		return SyncResult{}, fmt.Errorf("go list failed (exit %d): %s %v", res.ExitCode, res.Stderr, res.Err)
	}
	goSum, err := os.ReadFile(filepath.Join(repo, "go.sum"))
	if err != nil {
		return SyncResult{}, err
	}
	sums := ParseGoSum(goSum)

	out := SyncResult{Files: map[string][]byte{}, Inventory: Inventory{
		Schema: InventorySchema, Target: TargetGOOS + "/" + TargetGOARCH,
		GeneratedBy: "go run ./cmd/tf-release licenses sync --go <toolchain>",
		Project:     ProjectLicense{Name: Product, License: ProjectLicenseSPDX, File: "LICENSE", SHA256: ProjectLicenseSHA256},
		Excluded: []string{
			"Terraform and OpenTofu: separately installed engines resolved at run time; never bundled.",
			"Test-only modules (for example pgregory.net/rapid) and modules not linked for darwin/arm64.",
		},
	}}

	toolchain := Component{Path: "go", Version: goVersion, Kind: "toolchain", Source: fmt.Sprintf("https://go.dev/dl/ (golang.org/toolchain v0.0.1-%s.%s-%s)", goVersion, TargetGOOS, TargetGOARCH)}
	if err := collect(&toolchain, goroot, []string{"LICENSE", "PATENTS"}, out.Files); err != nil {
		return SyncResult{}, fmt.Errorf("Go toolchain %s at %s: %w (use the official golang.org/toolchain distribution)", goVersion, goroot, err)
	}
	out.Inventory.Components = append(out.Inventory.Components, toolchain)

	seen := map[string]bool{}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return SyncResult{}, fmt.Errorf("unexpected go list line %q", line)
		}
		if seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		if f[3] != "" {
			return SyncResult{}, fmt.Errorf("module %s is replaced; release builds require unreplaced modules", f[0])
		}
		sum, ok := sums[f[0]+"@"+f[1]]
		if !ok {
			return SyncResult{}, fmt.Errorf("go.sum has no module hash for %s@%s", f[0], f[1])
		}
		c := Component{Path: f[0], Version: f[1], Kind: "module", Sum: sum, Source: fmt.Sprintf("https://proxy.golang.org/%s/@v/%s.zip", strings.ToLower(f[0]), f[1])}
		entries, err := os.ReadDir(f[2])
		if err != nil {
			return SyncResult{}, err
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && IsNoticeFile(e.Name()) {
				names = append(names, e.Name())
			}
		}
		if err := collect(&c, f[2], names, out.Files); err != nil {
			return SyncResult{}, fmt.Errorf("module %s@%s: %w", c.Path, c.Version, err)
		}
		out.Inventory.Components = append(out.Inventory.Components, c)
	}
	sort.Slice(out.Inventory.Components, func(i, j int) bool {
		return componentKey(out.Inventory.Components[i]) < componentKey(out.Inventory.Components[j])
	})
	out.Files["NOTICES.md"] = []byte(RenderNotices(out.Inventory))
	inv, err := MarshalInventory(out.Inventory)
	if err != nil {
		return SyncResult{}, err
	}
	out.Files["inventory.json"] = inv
	return out, nil
}

func collect(c *Component, dir string, names []string, files map[string][]byte) error {
	sort.Strings(names)
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("missing %s: %w", name, err)
		}
		rel := ComponentDir(*c) + "/" + name
		files[rel] = b
		c.Files = append(c.Files, LicenseFile{Path: rel, Origin: name, SHA256: SHA256Hex(b)})
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "LICENSE") || strings.HasPrefix(upper, "LICENCE") || strings.HasPrefix(upper, "COPYING") {
			if c.License != "" {
				continue
			}
			c.License = ClassifyLicense(string(b))
			if c.License == "" {
				return fmt.Errorf("unrecognized license text in %s", name)
			}
		}
	}
	if c.License == "" {
		return fmt.Errorf("no license text found")
	}
	return nil
}
