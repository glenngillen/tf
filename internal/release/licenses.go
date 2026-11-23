// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"runtime/debug"
	"sort"
	"strings"
)

// InventorySchema identifies third_party/inventory.json.
const InventorySchema = "tf-third-party-inventory/v1"

// LicenseFile is one staged license or notice text.
type LicenseFile struct {
	Path   string `json:"path"`   // relative to third_party/
	Origin string `json:"origin"` // file name within the upstream module/toolchain
	SHA256 string `json:"sha256"`
}

// Component is one piece of third-party code linked into the binary.
type Component struct {
	Path    string        `json:"path"`
	Version string        `json:"version"`
	Kind    string        `json:"kind"` // "toolchain" or "module"
	Sum     string        `json:"sum,omitempty"`
	License string        `json:"license"`
	Source  string        `json:"source"`
	Files   []LicenseFile `json:"files"`
}

// ProjectLicense records the project's own declared license.
type ProjectLicense struct {
	Name    string `json:"name"`
	License string `json:"license"`
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
}

// Inventory is the provenance record for every component linked into the
// darwin/arm64 binary.
type Inventory struct {
	Schema      string         `json:"schema"`
	Target      string         `json:"target"`
	GeneratedBy string         `json:"generated_by"`
	Project     ProjectLicense `json:"project"`
	Excluded    []string       `json:"excluded"`
	Components  []Component    `json:"components"`
}

// ParseInventory decodes and structurally validates an inventory.
func ParseInventory(b []byte) (Inventory, error) {
	var inv Inventory
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&inv); err != nil {
		return inv, fmt.Errorf("parse inventory: %w", err)
	}
	if inv.Schema != InventorySchema {
		return inv, fmt.Errorf("inventory schema %q, want %q", inv.Schema, InventorySchema)
	}
	if inv.Project.License != ProjectLicenseSPDX || inv.Project.SHA256 != ProjectLicenseSHA256 {
		return inv, fmt.Errorf("inventory project license %s/%s does not match %s/%s", inv.Project.License, inv.Project.SHA256, ProjectLicenseSPDX, ProjectLicenseSHA256)
	}
	return inv, nil
}

// MarshalInventory encodes deterministically.
func MarshalInventory(inv Inventory) ([]byte, error) {
	sort.Slice(inv.Components, func(i, j int) bool { return componentKey(inv.Components[i]) < componentKey(inv.Components[j]) })
	b, err := json.MarshalIndent(inv, "", "  ")
	return append(b, '\n'), err
}

func componentKey(c Component) string {
	if c.Kind == "toolchain" {
		return "\x00" + c.Path
	}
	return c.Path
}

// Toolchain returns the Go toolchain component.
func (inv Inventory) Toolchain() (Component, bool) {
	for _, c := range inv.Components {
		if c.Kind == "toolchain" {
			return c, true
		}
	}
	return Component{}, false
}

// ClassifyLicense identifies the SPDX identifier for the license texts that
// occur in this dependency graph. Unknown text returns "" and must fail.
func ClassifyLicense(text string) string {
	norm := strings.Join(strings.Fields(text), " ")
	switch {
	case strings.Contains(norm, "Apache License") && strings.Contains(norm, "Version 2.0"):
		return "Apache-2.0"
	case strings.Contains(norm, "Permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(norm, "Redistribution and use in source and binary forms") && strings.Contains(norm, "Neither the name"):
		return "BSD-3-Clause"
	case strings.Contains(norm, "Redistribution and use in source and binary forms"):
		return "BSD-2-Clause"
	}
	return ""
}

// IsNoticeFile reports whether a top-level upstream file carries license or
// attribution text that must accompany the binary.
func IsNoticeFile(name string) bool {
	upper := strings.ToUpper(name)
	for _, prefix := range []string{"LICENSE", "LICENCE", "COPYING", "NOTICE", "PATENTS"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

// ParseGoSum maps "path@version" to its h1 module hash.
func ParseGoSum(b []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 && !strings.HasSuffix(f[1], "/go.mod") {
			out[f[0]+"@"+f[1]] = f[2]
		}
	}
	return out
}

// CoverageProblems compares the modules actually linked into a binary (from
// its embedded build info) against the inventory. The inventory must list
// exactly the linked modules, at the same versions and sums, plus the same Go
// toolchain.
func CoverageProblems(bi *debug.BuildInfo, inv Inventory) []string {
	var problems []string
	linked := map[string]*debug.Module{}
	for _, d := range bi.Deps {
		if d.Replace != nil {
			problems = append(problems, fmt.Sprintf("module %s is replaced by %s; replacements are not allowed in release builds", d.Path, d.Replace.Path))
			continue
		}
		linked[d.Path] = d
	}
	listed := map[string]bool{}
	sawToolchain := false
	for _, c := range inv.Components {
		if c.Kind == "toolchain" {
			sawToolchain = true
			if c.Version != bi.GoVersion {
				problems = append(problems, fmt.Sprintf("binary built with %s but inventory records toolchain %s", bi.GoVersion, c.Version))
			}
			continue
		}
		listed[c.Path] = true
		d, ok := linked[c.Path]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("inventory lists %s@%s, which is not linked into the binary", c.Path, c.Version))
		case d.Version != c.Version:
			problems = append(problems, fmt.Sprintf("module %s linked at %s but inventory records %s", c.Path, d.Version, c.Version))
		case d.Sum != "" && d.Sum != c.Sum:
			problems = append(problems, fmt.Sprintf("module %s@%s sum %s differs from inventory %s", c.Path, c.Version, d.Sum, c.Sum))
		}
	}
	if !sawToolchain {
		problems = append(problems, "inventory has no Go toolchain component")
	}
	for p, d := range linked {
		if !listed[p] {
			problems = append(problems, fmt.Sprintf("linked module %s@%s has no licensing material in the inventory", p, d.Version))
		}
	}
	sort.Strings(problems)
	return problems
}

// FileProblems verifies that every inventory file exists in fsys (rooted at
// third_party/) with the recorded digest, that each component has a license
// file of a known type, and that NOTICES.md matches the inventory.
func FileProblems(fsys fs.FS, inv Inventory) []string {
	var problems []string
	for _, c := range inv.Components {
		if c.License == "" {
			problems = append(problems, fmt.Sprintf("%s@%s has no identified license", c.Path, c.Version))
		}
		hasLicense := false
		for _, f := range c.Files {
			if err := SafeArchivePath(f.Path); err != nil {
				problems = append(problems, err.Error())
				continue
			}
			b, err := fs.ReadFile(fsys, f.Path)
			if err != nil {
				problems = append(problems, fmt.Sprintf("missing licensing file third_party/%s for %s", f.Path, c.Path))
				continue
			}
			if got := SHA256Hex(b); got != f.SHA256 {
				problems = append(problems, fmt.Sprintf("third_party/%s digest %s differs from inventory %s", f.Path, got, f.SHA256))
			}
			if strings.HasPrefix(strings.ToUpper(f.Origin), "LICENSE") || strings.HasPrefix(strings.ToUpper(f.Origin), "COPYING") {
				hasLicense = true
				if got := ClassifyLicense(string(b)); got != c.License {
					problems = append(problems, fmt.Sprintf("third_party/%s classifies as %q but inventory records %q", f.Path, got, c.License))
				}
			}
		}
		if !hasLicense {
			problems = append(problems, fmt.Sprintf("%s@%s has no license text", c.Path, c.Version))
		}
	}
	notices, err := fs.ReadFile(fsys, "NOTICES.md")
	if err != nil {
		problems = append(problems, "missing third_party/NOTICES.md")
	} else if string(notices) != RenderNotices(inv) {
		problems = append(problems, "third_party/NOTICES.md is stale; regenerate it from inventory.json")
	}
	return problems
}

// ComponentDir is the staging directory for a component's texts.
func ComponentDir(c Component) string { return path.Clean(c.Path + "@" + c.Version) }

// RenderNotices produces the human-readable third-party notice index.
func RenderNotices(inv Inventory) string {
	var b strings.Builder
	b.WriteString("# Third-party notices for tf (" + inv.Target + ")\n\n")
	b.WriteString("tf is licensed under " + inv.Project.License + "; see `LICENSE`.\n")
	b.WriteString("The distributed binary also contains the following third-party code.\n")
	b.WriteString("Each component's complete license and notice texts are in the listed files.\n")
	b.WriteString("Generated from `third_party/inventory.json`; do not edit by hand.\n\n")
	b.WriteString("| Component | Version | License | Files |\n|---|---|---|---|\n")
	comps := append([]Component(nil), inv.Components...)
	sort.Slice(comps, func(i, j int) bool { return componentKey(comps[i]) < componentKey(comps[j]) })
	for _, c := range comps {
		var files []string
		for _, f := range c.Files {
			files = append(files, "`third_party/"+f.Path+"`")
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", c.Path, c.Version, c.License, strings.Join(files, ", "))
	}
	if len(inv.Excluded) > 0 {
		b.WriteString("\nNot distributed with tf:\n\n")
		for _, e := range inv.Excluded {
			b.WriteString("- " + e + "\n")
		}
	}
	return b.String()
}
