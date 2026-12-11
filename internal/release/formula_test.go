// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"context"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

const manifestDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func fixtureManifest(t *testing.T, kind Kind) Manifest {
	t.Helper()
	f := newPackageFixture(t)
	f.opts.Kind = kind
	res, err := Package(context.Background(), f.runner, f.opts)
	if err != nil {
		t.Fatal(err)
	}
	return res.Manifest
}

func TestRenderProductionFormula(t *testing.T) {
	m := fixtureManifest(t, KindProduction)
	text, err := RenderFormula(m, manifestDigest, VariantProduction, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`url "https://github.com/glenngillen/tf/releases/download/v0.1.0/tf_0.1.0_darwin_arm64.tar.gz"`,
		`version "0.1.0"`, `sha256 "` + m.Archive.SHA256 + `"`, `license "GPL-3.0-only"`,
		"depends_on arch: :arm64", "depends_on macos: :golden_gate", "does not install Terraform or OpenTofu",
		fixtureRevision,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("formula lacks %q", want)
		}
	}
	if strings.Contains(text, PredecessorMarker) {
		t.Error("production formula installs predecessor marker")
	}
}

func TestRenderRehearsalVariants(t *testing.T) {
	m := fixtureManifest(t, KindProduction)
	text, err := RenderFormula(m, manifestDigest, VariantRehearsal, "file:///stage/artifacts/tf_0.1.0_darwin_arm64.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "LOCAL REHEARSAL") || VerifyFormula(text, m, VariantProduction) == nil {
		t.Fatal("rehearsal formula indistinguishable from production")
	}
	for _, bad := range []string{"https://example.com/tf_0.1.0_darwin_arm64.tar.gz", "file://relative/tf_0.1.0_darwin_arm64.tar.gz", "file:///stage/other.tar.gz", `file:///st"age/tf_0.1.0_darwin_arm64.tar.gz`} {
		if _, err := RenderFormula(m, manifestDigest, VariantRehearsal, bad); err == nil {
			t.Errorf("accepted rehearsal url %s", bad)
		}
	}
	if _, err := RenderFormula(m, manifestDigest, VariantProduction, "file:///x/tf_0.1.0_darwin_arm64.tar.gz"); err == nil {
		t.Error("production url override accepted")
	}
	pred := fixtureManifest(t, KindPredecessor)
	if _, err := RenderFormula(pred, manifestDigest, VariantProduction, ""); err == nil {
		t.Error("production formula for predecessor accepted")
	}
	ptext, err := RenderFormula(pred, manifestDigest, VariantRehearsal, "file:///stage/tf_0.0.0-rehearsal_darwin_arm64.tar.gz")
	if err != nil || !strings.Contains(ptext, `version "0.0.0-rehearsal"`) || !strings.Contains(ptext, PredecessorMarker) {
		t.Fatalf("predecessor formula: %v", err)
	}
}

func TestVerifyFormulaDetectsMismatchAndRelaxedGuards(t *testing.T) {
	m := fixtureManifest(t, KindProduction)
	good, _ := RenderFormula(m, manifestDigest, VariantProduction, "")
	cases := map[string]func(string) string{
		"sha256 ":              func(s string) string { return strings.Replace(s, m.Archive.SHA256, strings.Repeat("0", 64), 1) },
		"formula version":      func(s string) string { return strings.Replace(s, `version "0.1.0"`, `version "0.1.1"`, 1) },
		"differs from release": func(s string) string { return strings.Replace(s, "/v0.1.0/", "/v0.0.9/", 1) },
		"arch: :arm64":         func(s string) string { return strings.Replace(s, "  depends_on arch: :arm64\n", "", 1) },
		"macos: :golden_gate":  func(s string) string { return strings.Replace(s, ":golden_gate\n", ":tahoe\n", 1) },
		"bundle or select": func(s string) string {
			return strings.Replace(s, "  def install", "  depends_on \"terraform\"\n\n  def install", 1)
		},
		"formula license":    func(s string) string { return strings.Replace(s, `license "GPL-3.0-only"`, `license "MIT"`, 1) },
		"licensing material": func(s string) string { return strings.Replace(s, `prefix.install "LICENSE"`, "", 1) },
		"exactly one sha256": func(s string) string { return strings.Replace(s, "  sha256 ", "  sha256 \"x\"\n  sha256 ", 1) },
	}
	for want, mutate := range cases {
		if err := VerifyFormula(mutate(good), m, VariantProduction); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("mutation %q: got %v", want, err)
		}
	}
	other := m
	other.Archive.SHA256 = strings.Repeat("b", 64)
	if VerifyFormula(good, other, VariantProduction) == nil {
		t.Error("formula accepted against a different manifest")
	}
}

func TestPropertiesFormula(t *testing.T) {
	m := fixtureManifest(t, KindProduction)
	good, _ := RenderFormula(m, manifestDigest, VariantProduction, "")
	hex := rapid.StringMatching(`[0-9a-f]{64}`)
	rapid.Check(t, func(t *rapid.T) {
		// Any formula whose checksum differs from the manifest is rejected.
		sum := hex.Draw(t, "sum")
		mutated := strings.Replace(good, m.Archive.SHA256, sum, 1)
		if err := VerifyFormula(mutated, m, VariantProduction); (err == nil) != (sum == m.Archive.SHA256) {
			t.Fatalf("sum %s: err=%v", sum, err)
		}
		// Rendering then extracting fields roundtrips for any manifest digest.
		mm := m
		mm.Archive.SHA256 = sum
		mm.Validate()
		fields := FormulaFields(strings.Replace(good, m.Archive.SHA256, sum, 1))
		if fields["sha256"][0] != sum || fields["version"][0] != ReleaseVersion {
			t.Fatalf("fields %v", fields)
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		_ = VerifyFormula(s, m, VariantRehearsal) // no panic on arbitrary text
		_ = checkRehearsalURL(s, m.Identity.Archive)
	})
}

func TestVerifyFormulaRejectsEmptyIdentity(t *testing.T) {
	m := fixtureManifest(t, KindProduction)
	good, _ := RenderFormula(m, manifestDigest, VariantProduction, "")
	for field, values := range FormulaFields(good) {
		t.Run(field, func(t *testing.T) {
			bad := strings.Replace(good, field+` "`+values[0]+`"`, field+` ""`, 1)
			if VerifyFormula(bad, m, VariantProduction) == nil {
				t.Fatal("accepted empty " + field)
			}
		})
	}
}
