// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"os"
	"runtime/debug"
	"strings"
	"testing"
	"testing/fstest"
)

const mitText = "MIT License\n\nCopyright (c) 2020 X\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\n"
const bsdText = "Redistribution and use in source and binary forms, with or without modification...\n* Neither the name of Google Inc. nor ...\n"

func fixtureInventory() (Inventory, fstest.MapFS) {
	inv := Inventory{
		Schema: InventorySchema, Target: "darwin/arm64",
		Project: ProjectLicense{Name: "tf", License: ProjectLicenseSPDX, File: "LICENSE", SHA256: ProjectLicenseSHA256},
		Components: []Component{
			{Path: "go", Version: "go1.25.13", Kind: "toolchain", License: "BSD-3-Clause", Files: []LicenseFile{{Path: "go@go1.25.13/LICENSE", Origin: "LICENSE", SHA256: SHA256Hex([]byte(bsdText))}}},
			{Path: "example.com/a", Version: "v1.0.0", Kind: "module", Sum: "h1:aaa", License: "MIT", Files: []LicenseFile{{Path: "example.com/a@v1.0.0/LICENSE", Origin: "LICENSE", SHA256: SHA256Hex([]byte(mitText))}}},
		},
	}
	fsys := fstest.MapFS{
		"go@go1.25.13/LICENSE":         {Data: []byte(bsdText)},
		"example.com/a@v1.0.0/LICENSE": {Data: []byte(mitText)},
	}
	fsys["NOTICES.md"] = &fstest.MapFile{Data: []byte(RenderNotices(inv))}
	return inv, fsys
}

func TestClassifyLicense(t *testing.T) {
	if ClassifyLicense(mitText) != "MIT" || ClassifyLicense(bsdText) != "BSD-3-Clause" || ClassifyLicense("all rights reserved") != "" {
		t.Fatal("classification failed")
	}
	if ClassifyLicense("Apache License\n Version 2.0, January 2004") != "Apache-2.0" {
		t.Fatal("apache")
	}
}

func TestCoverageExactMatch(t *testing.T) {
	inv, _ := fixtureInventory()
	bi := &debug.BuildInfo{GoVersion: "go1.25.13", Deps: []*debug.Module{{Path: "example.com/a", Version: "v1.0.0", Sum: "h1:aaa"}}}
	if p := CoverageProblems(bi, inv); len(p) != 0 {
		t.Fatalf("unexpected problems %v", p)
	}
}

func TestCoverageReportsEveryGap(t *testing.T) {
	inv, _ := fixtureInventory()
	bi := &debug.BuildInfo{GoVersion: "go1.25.5", Deps: []*debug.Module{
		{Path: "example.com/a", Version: "v1.0.1", Sum: "h1:bbb"},
		{Path: "example.com/unlisted", Version: "v0.1.0"},
		{Path: "example.com/replaced", Version: "v1.0.0", Replace: &debug.Module{Path: "../fork"}},
	}}
	got := strings.Join(CoverageProblems(bi, inv), "\n")
	for _, want := range []string{"built with go1.25.5", "linked at v1.0.1", "example.com/unlisted@v0.1.0 has no licensing material", "replacements are not allowed"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	inv.Components = inv.Components[1:]
	if !strings.Contains(strings.Join(CoverageProblems(&debug.BuildInfo{GoVersion: "go1.25.13"}, inv), "\n"), "no Go toolchain") {
		t.Error("missing toolchain not reported")
	}
}

func TestFileProblems(t *testing.T) {
	inv, fsys := fixtureInventory()
	if p := FileProblems(fsys, inv); len(p) != 0 {
		t.Fatalf("unexpected %v", p)
	}
	delete(fsys, "example.com/a@v1.0.0/LICENSE")
	fsys["go@go1.25.13/LICENSE"] = &fstest.MapFile{Data: []byte("tampered")}
	fsys["NOTICES.md"] = &fstest.MapFile{Data: []byte("stale")}
	got := strings.Join(FileProblems(fsys, inv), "\n")
	for _, want := range []string{"missing licensing file third_party/example.com/a@v1.0.0/LICENSE", "differs from inventory", "NOTICES.md is stale"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestInventoryRoundTripAndProjectLicenseGuard(t *testing.T) {
	inv, _ := fixtureInventory()
	b, err := MarshalInventory(inv)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseInventory(b)
	if err != nil || len(back.Components) != 2 || back.Components[0].Kind != "toolchain" {
		t.Fatalf("roundtrip %v %+v", err, back)
	}
	inv.Project.License = "MIT"
	b, _ = MarshalInventory(inv)
	if _, err := ParseInventory(b); err == nil {
		t.Fatal("changed project license accepted")
	}
}

func TestParseGoSum(t *testing.T) {
	sums := ParseGoSum([]byte("example.com/a v1.0.0 h1:aaa=\nexample.com/a v1.0.0/go.mod h1:mod=\n"))
	if len(sums) != 1 || sums["example.com/a@v1.0.0"] != "h1:aaa=" {
		t.Fatalf("got %v", sums)
	}
}

func TestIsNoticeFile(t *testing.T) {
	for _, n := range []string{"LICENSE", "LICENSE.txt", "license-mit", "NOTICE", "PATENTS", "COPYING"} {
		if !IsNoticeFile(n) {
			t.Errorf("%s not recognized", n)
		}
	}
	if IsNoticeFile("README.md") {
		t.Error("README treated as notice")
	}
}

// TestCommittedThirdPartyIsConsistent guards the staged licensing bundle in
// the repository: every inventory file exists with its recorded digest and
// NOTICES.md is current. Coverage of the linked code is checked by
// `tf-release licenses verify` and again by the packager on the built binary.
func TestCommittedThirdPartyIsConsistent(t *testing.T) {
	raw, err := os.ReadFile("../../third_party/inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := ParseInventory(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p := FileProblems(os.DirFS("../../third_party"), inv); len(p) != 0 {
		t.Fatalf("committed third_party is inconsistent:\n%s", strings.Join(p, "\n"))
	}
	license, err := os.ReadFile("../../LICENSE")
	if err != nil || SHA256Hex(license) != ProjectLicenseSHA256 {
		t.Fatal("repository LICENSE is not the complete GPL-3.0 text")
	}
	if tc, ok := inv.Toolchain(); !ok || tc.Version == "" {
		t.Fatal("inventory lacks the Go toolchain")
	}
}
