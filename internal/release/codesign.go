// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"errors"
	"fmt"
	"strings"
)

// CodesignInfo is parsed from `codesign -dv --verbose=4` (written to stderr).
type CodesignInfo struct {
	Identifier     string   `json:"identifier"`
	Format         string   `json:"format"`
	CodeDirectory  string   `json:"code_directory"`
	Signature      string   `json:"signature"`
	TeamIdentifier string   `json:"team_identifier"`
	Authorities    []string `json:"authorities,omitempty"`
	LinkerSigned   bool     `json:"linker_signed"`
	Adhoc          bool     `json:"adhoc"`
}

// ParseCodesignDisplay extracts the identity-relevant fields.
func ParseCodesignDisplay(out string) CodesignInfo {
	var info CodesignInfo
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "Identifier":
			info.Identifier = value
		case "Format":
			info.Format = value
		case "CodeDirectory v":
			info.CodeDirectory = value
			info.LinkerSigned = strings.Contains(value, "linker-signed")
			info.Adhoc = info.Adhoc || strings.Contains(value, "adhoc")
		case "Signature":
			info.Signature = value
			info.Adhoc = info.Adhoc || value == "adhoc"
		case "TeamIdentifier":
			info.TeamIdentifier = value
		case "Authority":
			info.Authorities = append(info.Authorities, value)
		}
	}
	return info
}

// CheckAdhoc enforces the approved signing policy: an ad-hoc signature for
// a thin arm64 image, with no Developer ID authority or team.
func CheckAdhoc(info CodesignInfo) error {
	var errs []error
	if info.Signature != "adhoc" {
		errs = append(errs, fmt.Errorf("signature %q is not ad-hoc", info.Signature))
	}
	if len(info.Authorities) > 0 {
		errs = append(errs, fmt.Errorf("unexpected signing authority %q (policy is ad-hoc only)", info.Authorities))
	}
	if info.TeamIdentifier != "" && info.TeamIdentifier != "not set" {
		errs = append(errs, fmt.Errorf("unexpected team identifier %q", info.TeamIdentifier))
	}
	if !strings.Contains(info.Format, "arm64") {
		errs = append(errs, fmt.Errorf("signed format %q is not arm64", info.Format))
	}
	if strings.Contains(info.Format, "universal") {
		errs = append(errs, errors.New("signed image is universal"))
	}
	return errors.Join(errs...)
}
