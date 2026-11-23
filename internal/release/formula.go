// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"text/template"

	"tf/packaging/homebrew"
)

// Variant distinguishes the published-route formula from local rehearsals.
type Variant string

const (
	VariantProduction Variant = "production"
	VariantRehearsal  Variant = "rehearsal"
)

const (
	productionBanner = "Owned-tap formula for glenngillen/homebrew-tap (Formula/tf.rb)."
	rehearsalBanner  = "LOCAL REHEARSAL FORMULA - file:// artifact; NOT the published glenngillen/tap route."
)

var formulaTmpl = template.Must(template.New("tf.rb").Parse(homebrew.FormulaTemplate))

// FormulaInput carries the values rendered into the template.
type FormulaInput struct {
	Banner, URL, Version, SHA256, MinMacOS, MacOSSymbol, Revision, ManifestSHA256, PredecessorMarker string
	Predecessor                                                                                      bool
}

// RenderFormula renders the formula for a validated manifest. The production
// variant always uses the manifest's GitHub Release URL; the rehearsal variant
// requires an absolute file:// URL whose final element is the archive name.
func RenderFormula(m Manifest, manifestSHA256 string, variant Variant, rehearsalURL string) (string, error) {
	if err := m.Validate(); err != nil {
		return "", fmt.Errorf("refusing invalid manifest: %w", err)
	}
	if !hexSHA256.MatchString(manifestSHA256) {
		return "", fmt.Errorf("manifest digest %q is not a sha256", manifestSHA256)
	}
	in := FormulaInput{
		Version: m.Identity.Version, SHA256: m.Archive.SHA256, MinMacOS: m.Identity.MinMacOS,
		MacOSSymbol: HomebrewMacOSSymbol, Revision: m.Source.Revision, ManifestSHA256: manifestSHA256,
		Predecessor: m.Identity.Kind == KindPredecessor, PredecessorMarker: PredecessorMarker,
	}
	switch variant {
	case VariantProduction:
		if m.Identity.Kind != KindProduction {
			return "", errors.New("only the production artifact may have a production formula")
		}
		if rehearsalURL != "" {
			return "", errors.New("the production formula URL comes from the manifest and cannot be overridden")
		}
		in.Banner, in.URL = productionBanner, m.Identity.ReleaseURL
	case VariantRehearsal:
		if err := checkRehearsalURL(rehearsalURL, m.Identity.Archive); err != nil {
			return "", err
		}
		in.Banner, in.URL = rehearsalBanner, rehearsalURL
	default:
		return "", fmt.Errorf("unknown formula variant %q", variant)
	}
	var b strings.Builder
	if err := formulaTmpl.Execute(&b, in); err != nil {
		return "", err
	}
	out := b.String()
	if err := VerifyFormula(out, m, variant); err != nil {
		return "", fmt.Errorf("rendered formula failed verification: %w", err)
	}
	return out, nil
}

func checkRehearsalURL(raw, archive string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || !path.IsAbs(u.Path) || u.Host != "" {
		return fmt.Errorf("rehearsal URL %q must be an absolute file:// URL", raw)
	}
	if path.Base(u.Path) != archive {
		return fmt.Errorf("rehearsal URL %q does not name archive %s", raw, archive)
	}
	if strings.ContainsAny(raw, "\"\\#{}") {
		return fmt.Errorf("rehearsal URL %q contains characters unsafe in a Ruby string", raw)
	}
	return nil
}

var formulaField = regexp.MustCompile(`(?m)^  (url|version|sha256|license) "([^"]*)"$`)

// FormulaFields extracts the quoted top-level stanza values.
func FormulaFields(text string) map[string][]string {
	out := map[string][]string{}
	for _, m := range formulaField.FindAllStringSubmatch(text, -1) {
		out[m[1]] = append(out[m[1]], m[2])
	}
	return out
}

// VerifyFormula statically checks a formula against a manifest: identity,
// checksum, license, platform guards, engine handling and variant labelling.
func VerifyFormula(text string, m Manifest, variant Variant) error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	fields := FormulaFields(text)
	one := func(k string) string {
		if len(fields[k]) != 1 {
			add("formula must declare exactly one %s, found %d", k, len(fields[k]))
			return ""
		}
		return fields[k][0]
	}
	if v := one("version"); v != "" && v != m.Identity.Version {
		add("formula version %s differs from manifest %s", v, m.Identity.Version)
	}
	if s := one("sha256"); s != "" && s != m.Archive.SHA256 {
		add("formula sha256 %s differs from manifest archive %s", s, m.Archive.SHA256)
	}
	if l := one("license"); l != "" && l != ProjectLicenseSPDX {
		add("formula license %s, want %s", l, ProjectLicenseSPDX)
	}
	u := one("url")
	switch variant {
	case VariantProduction:
		if m.Identity.Kind != KindProduction {
			add("production formula for a %s artifact", m.Identity.Kind)
		}
		if u != m.Identity.ReleaseURL {
			add("formula url %s differs from release asset %s", u, m.Identity.ReleaseURL)
		}
		if !strings.Contains(text, productionBanner) || strings.Contains(text, rehearsalBanner) {
			add("production formula is not labelled as the owned-tap formula")
		}
	case VariantRehearsal:
		if err := checkRehearsalURL(u, m.Identity.Archive); err != nil {
			errs = append(errs, err)
		}
		if !strings.Contains(text, rehearsalBanner) {
			add("rehearsal formula is not labelled as a local rehearsal")
		}
	default:
		add("unknown formula variant %q", variant)
	}
	if !strings.Contains(text, "\nclass Tf < Formula\n") {
		add("formula class must be Tf")
	}
	for _, guard := range []string{"\n  depends_on arch: :arm64\n", "\n  depends_on macos: :" + HomebrewMacOSSymbol + "\n"} {
		if !strings.Contains(text, guard) {
			add("formula lacks platform guard %q", strings.TrimSpace(guard))
		}
	}
	if regexp.MustCompile(`depends_on\s+"(terraform|opentofu|tofu)"`).MatchString(text) {
		add("formula must not bundle or select an engine")
	}
	if regexp.MustCompile(`(?m)^\s*depends_on\s+(macos|arch):`).FindAllString(text, -1) == nil || strings.Contains(text, "depends_on :linux") {
		add("formula platform guards are missing or relaxed")
	}
	if !strings.Contains(text, "bin.install \"tf\"") || !strings.Contains(text, "prefix.install \"LICENSE\"") || !strings.Contains(text, "\"third_party\"") {
		add("formula does not install the binary and licensing material")
	}
	if !strings.Contains(text, "test do") || !strings.Contains(text, "fake-engine") {
		add("formula test must exercise an isolated fake engine")
	}
	return errors.Join(errs...)
}
