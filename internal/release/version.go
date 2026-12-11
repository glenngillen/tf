// SPDX-License-Identifier: GPL-3.0-only

// Package release contains the nonpublishing tooling used to prepare tf's
// darwin/arm64 release artifact, its licensing bundle and Homebrew formula.
package release

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a numeric major.minor.patch triple used for Go toolchains and
// macOS releases. Prerelease toolchains are intentionally unrepresentable.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for _, d := range [3]int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d < 0 {
			return -1
		}
		if d > 0 {
			return 1
		}
	}
	return 0
}

// ParseGoVersion accepts "go1.25.13", "1.25.0" or "1.25". Release builds refuse
// prerelease (rc/beta) and development toolchains.
func ParseGoVersion(s string) (Version, error) {
	v, err := parseNumeric(strings.TrimPrefix(s, "go"), 2)
	if err != nil {
		return Version{}, fmt.Errorf("unsupported Go version %q: %w", s, err)
	}
	return v, nil
}

// ParseMacOSVersion accepts "27", "27.0" or "27.0.1".
func ParseMacOSVersion(s string) (Version, error) {
	v, err := parseNumeric(s, 1)
	if err != nil {
		return Version{}, fmt.Errorf("invalid macOS version %q: %w", s, err)
	}
	return v, nil
}

// DecodeMachOVersion decodes the xxxx.yy.zz nibble encoding used by
// LC_BUILD_VERSION and LC_VERSION_MIN_MACOSX.
func DecodeMachOVersion(v uint32) Version {
	return Version{int(v >> 16), int(v >> 8 & 0xff), int(v & 0xff)}
}

func parseNumeric(s string, minParts int) (Version, error) {
	parts := strings.Split(s, ".")
	if len(parts) < minParts || len(parts) > 3 {
		return Version{}, fmt.Errorf("expected %d to 3 numeric components", minParts)
	}
	var out [3]int
	for i, p := range parts {
		if p == "" || strings.TrimLeft(p, "0123456789") != "" || len(p) > 9 {
			return Version{}, fmt.Errorf("component %q is not numeric", p)
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, err
		}
		out[i] = n
	}
	return Version{out[0], out[1], out[2]}, nil
}
