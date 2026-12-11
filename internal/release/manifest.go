// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// ManifestSchema identifies release manifests.
const ManifestSchema = "tf-release-manifest/v1"

var (
	hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hexCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Manifest is the machine-readable identity of one packaged artifact.
type Manifest struct {
	Schema    string        `json:"schema"`
	Identity  Identity      `json:"identity"`
	Source    SourceInfo    `json:"source"`
	Toolchain ToolchainInfo `json:"toolchain"`
	Build     BuildRecord   `json:"build"`
	Binary    BinaryInfo    `json:"binary"`
	Signing   SigningInfo   `json:"signing"`
	Licensing LicensingInfo `json:"licensing"`
	Archive   ArchiveInfo   `json:"archive"`
	Checks    []Check       `json:"checks"`
	Notes     []string      `json:"notes"`
	CreatedAt string        `json:"created_at"`
}

// SourceInfo pins the immutable source.
type SourceInfo struct {
	Repository       string `json:"repository"`
	Revision         string `json:"revision"`
	CommitTime       string `json:"commit_time"`
	TrackedTreeClean bool   `json:"tracked_tree_clean"`
	Export           string `json:"export"`
}

// ToolchainInfo records the Go toolchain actually used.
type ToolchainInfo struct {
	GoBinary       string `json:"go_binary"`
	GoVersion      string `json:"go_version"`
	GoRoot         string `json:"goroot"`
	GoModGo        string `json:"go_mod_go"`
	GoModToolchain string `json:"go_mod_toolchain,omitempty"`
}

// BuildRecord is the exact build invocation.
type BuildRecord struct {
	Command          []string `json:"command"`
	EnvOverlay       []string `json:"env_overlay"`
	DeploymentTarget string   `json:"deployment_target"`
}

// BinaryInfo identifies the packaged executable.
type BinaryInfo struct {
	Path            string    `json:"path"`
	SHA256          string    `json:"sha256"`
	Size            int64     `json:"size"`
	Mode            string    `json:"mode"`
	MachO           MachOInfo `json:"macho"`
	MinOSBelowFloor bool      `json:"min_os_below_supported_floor"`
}

// SigningInfo is the ad-hoc signature evidence.
type SigningInfo struct {
	Policy        string       `json:"policy"`
	Notarized     bool         `json:"notarized"`
	VerifyCommand string       `json:"verify_command"`
	VerifyOutput  string       `json:"verify_output"`
	Display       CodesignInfo `json:"display"`
	DisplayRaw    string       `json:"display_raw"`
}

// LicensingInfo summarizes the shipped licensing bundle.
type LicensingInfo struct {
	ProjectLicense       string `json:"project_license"`
	ProjectLicenseSHA256 string `json:"project_license_sha256"`
	InventorySHA256      string `json:"inventory_sha256"`
	Components           int    `json:"components"`
}

// ArchiveInfo identifies the archive and every entry in it.
type ArchiveInfo struct {
	Name    string         `json:"name"`
	SHA256  string         `json:"sha256"`
	Size    int64          `json:"size"`
	Entries []ArchiveEntry `json:"entries"`
}

// Check is one packaging validation outcome.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // passed | failed
	Detail string `json:"detail,omitempty"`
}

// MarshalManifest encodes a manifest.
func MarshalManifest(m Manifest) ([]byte, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	return append(b, '\n'), err
}

// ParseManifest decodes and validates a manifest.
func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("parse manifest: %w", err)
	}
	return m, m.Validate()
}

// Entry returns the archive entry at path.
func (m Manifest) Entry(path string) (ArchiveEntry, bool) {
	for _, e := range m.Archive.Entries {
		if e.Path == path {
			return e, true
		}
	}
	return ArchiveEntry{}, false
}

// Validate refuses inconsistent or incomplete identities.
func (m Manifest) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if m.Schema != ManifestSchema {
		add("manifest schema %q, want %q", m.Schema, ManifestSchema)
	}
	if err := m.Identity.Validate(); err != nil {
		errs = append(errs, err)
	}
	if m.Source.Repository != SourceRepository {
		add("source repository %q, want %q", m.Source.Repository, SourceRepository)
	}
	if !hexCommit.MatchString(m.Source.Revision) {
		add("source revision %q is not a full commit hash", m.Source.Revision)
	}
	if !m.Source.TrackedTreeClean {
		add("source tree was not clean")
	}
	for name, sum := range map[string]string{"archive": m.Archive.SHA256, "binary": m.Binary.SHA256, "inventory": m.Licensing.InventorySHA256} {
		if !hexSHA256.MatchString(sum) {
			add("%s sha256 %q is not a 64-character lowercase hex digest", name, sum)
		}
	}
	if m.Archive.Name != m.Identity.Archive {
		add("archive name %q differs from identity %q", m.Archive.Name, m.Identity.Archive)
	}
	if m.Archive.Size <= 0 || m.Binary.Size <= 0 {
		add("archive and binary sizes must be positive")
	}
	top := m.Identity.TopLevelDir
	if m.Binary.Path != top+"/tf" || m.Binary.Mode != "0755" {
		add("binary must be %s/tf with mode 0755, got %s %s", top, m.Binary.Path, m.Binary.Mode)
	}
	if e, ok := m.Entry(m.Binary.Path); !ok || e.SHA256 != m.Binary.SHA256 || e.Mode != "0755" || e.Size != m.Binary.Size {
		add("archive entry for the binary does not match the binary identity")
	}
	if e, ok := m.Entry(top + "/LICENSE"); !ok || e.SHA256 != ProjectLicenseSHA256 {
		add("archive lacks the complete GPL-3.0 LICENSE (sha256 %s)", ProjectLicenseSHA256)
	}
	if m.Licensing.ProjectLicense != ProjectLicenseSPDX || m.Licensing.ProjectLicenseSHA256 != ProjectLicenseSHA256 {
		add("licensing summary does not declare %s", ProjectLicenseSPDX)
	}
	for _, p := range []string{"SOURCE.md", "third_party/NOTICES.md", "third_party/inventory.json"} {
		if _, ok := m.Entry(top + "/" + p); !ok {
			add("archive lacks %s", p)
		}
	}
	if e, ok := m.Entry(top + "/third_party/inventory.json"); ok && e.SHA256 != m.Licensing.InventorySHA256 {
		add("inventory digest differs from archive entry")
	}
	_, marker := m.Entry(top + "/" + PredecessorMarker)
	if (m.Identity.Kind == KindPredecessor) != marker {
		add("predecessor marker presence does not match artifact kind %s", m.Identity.Kind)
	}
	if err := CheckMachO(m.Binary.MachO, m.Identity.MinMacOS); err != nil {
		errs = append(errs, err)
	}
	if m.Binary.MinOSBelowFloor != m.Binary.MachO.MinOSBelowFloor(m.Identity.MinMacOS) {
		add("min_os_below_supported_floor disagrees with the recorded Mach-O minimum")
	}
	if m.Signing.Notarized {
		add("0.1.0 policy is ad-hoc only; notarized=true is not expected")
	}
	if err := CheckAdhoc(m.Signing.Display); err != nil {
		errs = append(errs, err)
	}
	if len(m.Checks) == 0 {
		add("manifest records no checks")
	}
	for _, c := range m.Checks {
		if c.Status != "passed" {
			add("check %s is %s", c.Name, c.Status)
		}
	}
	return errors.Join(errs...)
}
