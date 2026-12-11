// SPDX-License-Identifier: GPL-3.0-only

package release

import "fmt"

// Approved release identity (specs/requirements-handoff.md; macOS 14 floor
// approved by the owner on 2026-12-11, superseding the earlier macOS 27 floor).
const (
	Product              = "tf"
	SourceRepository     = "glenngillen/tf"
	TapRepository        = "glenngillen/homebrew-tap"
	TapName              = "glenngillen/tap"
	FormulaName          = "tf"
	ReleaseVersion       = "0.1.0"
	PredecessorVersion   = "0.0.0-rehearsal"
	SupportedMinMacOS    = "14.0"
	HomebrewMacOSSymbol  = "sonoma" // Homebrew MacOSVersion::RELEASES maps this to "14".
	ProjectLicenseSPDX   = "GPL-3.0-only"
	ProjectLicenseSHA256 = "3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986"
	TargetGOOS           = "darwin"
	TargetGOARCH         = "arm64"
	SigningPolicy        = "ad-hoc only (Go linker signature); no Developer ID signing; not notarized"
	PredecessorMarker    = "REHEARSAL-PREDECESSOR.txt"
)

// Kind distinguishes the release candidate from the synthetic upgrade
// predecessor, which is never an official release.
type Kind string

const (
	KindProduction  Kind = "production"
	KindPredecessor Kind = "synthetic-predecessor"
)

// Identity is the expected naming for one artifact kind.
type Identity struct {
	Kind        Kind   `json:"kind"`
	Version     string `json:"version"`
	Tag         string `json:"tag,omitempty"`
	Archive     string `json:"archive"`
	TopLevelDir string `json:"top_level_dir"`
	ReleaseURL  string `json:"release_url,omitempty"`
	MinMacOS    string `json:"supported_min_macos"`
}

// IdentityFor returns the only identity accepted for kind.
func IdentityFor(kind Kind) (Identity, error) {
	switch kind {
	case KindProduction:
		dir := fmt.Sprintf("tf_%s_%s_%s", ReleaseVersion, TargetGOOS, TargetGOARCH)
		return Identity{
			Kind: kind, Version: ReleaseVersion, Tag: "v" + ReleaseVersion,
			Archive: dir + ".tar.gz", TopLevelDir: dir, MinMacOS: SupportedMinMacOS,
			ReleaseURL: fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s.tar.gz", SourceRepository, ReleaseVersion, dir),
		}, nil
	case KindPredecessor:
		dir := fmt.Sprintf("tf_%s_%s_%s", PredecessorVersion, TargetGOOS, TargetGOARCH)
		return Identity{
			Kind: kind, Version: PredecessorVersion, Archive: dir + ".tar.gz",
			TopLevelDir: dir, MinMacOS: SupportedMinMacOS,
		}, nil
	}
	return Identity{}, fmt.Errorf("unknown artifact kind %q", kind)
}

// Validate refuses any identity that differs from the approved one.
func (id Identity) Validate() error {
	want, err := IdentityFor(id.Kind)
	if err != nil {
		return err
	}
	if id != want {
		return fmt.Errorf("identity mismatch: got %+v, want %+v", id, want)
	}
	return nil
}
