// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

func TestParseGoVersion(t *testing.T) {
	cases := map[string]Version{
		"go1.25.13": {1, 25, 13},
		"1.25.0":    {1, 25, 0},
		"1.25":      {1, 25, 0},
		"go1.26":    {1, 26, 0},
	}
	for in, want := range cases {
		got, err := ParseGoVersion(in)
		if err != nil || got != want {
			t.Errorf("ParseGoVersion(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "go", "go1.26rc1", "go1.25beta2", "1", "go1.x", "devel go1.26"} {
		if _, err := ParseGoVersion(bad); err == nil {
			t.Errorf("ParseGoVersion(%q) succeeded; want error", bad)
		}
	}
}

func TestParseMacOSVersion(t *testing.T) {
	got, err := ParseMacOSVersion("27.0")
	if err != nil || got != (Version{27, 0, 0}) {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := ParseMacOSVersion("27.a"); err == nil {
		t.Fatal("want error")
	}
}

func TestMachOVersionDecoding(t *testing.T) {
	// 12.0.0 is the value Go's internal linker writes for darwin/arm64.
	if got := DecodeMachOVersion(0x000c0000); got != (Version{12, 0, 0}) {
		t.Fatalf("got %v", got)
	}
	if got := DecodeMachOVersion(0x001b0201); got != (Version{27, 2, 1}) {
		t.Fatalf("got %v", got)
	}
}

func TestPropertiesVersion(t *testing.T) {
	gen := rapid.Custom(func(t *rapid.T) Version {
		return Version{rapid.IntRange(0, 999).Draw(t, "major"), rapid.IntRange(0, 255).Draw(t, "minor"), rapid.IntRange(0, 255).Draw(t, "patch")}
	})
	rapid.Check(t, func(t *rapid.T) {
		a, b := gen.Draw(t, "a"), gen.Draw(t, "b")
		// Antisymmetry and reflexivity of the ordering.
		if a.Compare(b) != -b.Compare(a) || a.Compare(a) != 0 {
			t.Fatalf("ordering inconsistent for %v %v", a, b)
		}
		// Roundtrip through the canonical string forms.
		if got, err := ParseGoVersion("go" + a.String()); err != nil || got != a {
			t.Fatalf("go roundtrip %v -> %v %v", a, got, err)
		}
		if got, err := ParseMacOSVersion(a.String()); err != nil || got != a {
			t.Fatalf("macOS roundtrip %v -> %v %v", a, got, err)
		}
		if a.Major < 65536 {
			enc := uint32(a.Major)<<16 | uint32(a.Minor)<<8 | uint32(a.Patch)
			if DecodeMachOVersion(enc) != a {
				t.Fatalf("mach-o roundtrip %v", a)
			}
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		_, _ = ParseGoVersion(s) // must not panic
		_, _ = ParseMacOSVersion(s)
		_ = fmt.Sprint(s)
	})
}
