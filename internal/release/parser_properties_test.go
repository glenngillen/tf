// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"debug/macho"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func TestPropertiesManifestSerialization(t *testing.T) {
	base := fixtureManifest(t, KindProduction)
	rapid.Check(t, func(t *rapid.T) {
		m := base
		m.Source.Revision = rapid.StringMatching(`[0-9a-f]{40}`).Draw(t, "revision")
		m.Notes = rapid.SliceOf(rapid.String()).Draw(t, "notes")
		m.CreatedAt = rapid.String().Draw(t, "created-at")
		b, err := MarshalManifest(m)
		if err != nil {
			t.Fatal(err)
		}
		back, err := ParseManifest(b)
		if err != nil || !reflect.DeepEqual(m, back) {
			t.Fatalf("roundtrip: %v", err)
		}
		back.Schema = "invalid"
		b, _ = MarshalManifest(back)
		if _, err := ParseManifest(b); err == nil {
			t.Fatal("invalid schema accepted")
		}
	})
}

func TestPropertiesInventorySerialization(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		inv, _ := fixtureInventory()
		inv.GeneratedBy = rapid.String().Draw(t, "generator")
		inv.Excluded = rapid.SliceOf(rapid.String()).Draw(t, "excluded")
		for i := range inv.Components {
			inv.Components[i].Version = rapid.String().Draw(t, "version")
			inv.Components[i].Source = rapid.String().Draw(t, "source")
			inv.Components[i].Files[0].Origin = rapid.String().Draw(t, "origin")
		}
		b, err := MarshalInventory(inv)
		if err != nil {
			t.Fatal(err)
		}
		back, err := ParseInventory(b)
		if err != nil || !reflect.DeepEqual(inv, back) {
			t.Fatalf("roundtrip: %v", err)
		}
		again, err := MarshalInventory(back)
		if err != nil || string(again) != string(b) {
			t.Fatalf("unstable serialization: %v", err)
		}
		back.Project.SHA256 = strings.Repeat("0", 64)
		bad, _ := MarshalInventory(back)
		if _, err := ParseInventory(bad); err == nil {
			t.Fatal("changed project digest accepted")
		}
	})
}

func TestPropertiesGoInputExtraction(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		version := fmt.Sprintf("1.%d.%d", rapid.IntRange(0, 99).Draw(t, "minor"), rapid.IntRange(0, 999).Draw(t, "patch"))
		whitespace := rapid.SampledFrom([]string{" ", "\t", "  "}).Draw(t, "whitespace")
		mod := "module example.com/test\n// go 0.0.0\ngo" + whitespace + version + "\ntoolchain" + whitespace + "go" + version + "\n"
		g, tc := ParseGoMod([]byte(mod))
		if g != version || tc != "go"+version {
			t.Fatalf("directives lost: %q %q", g, tc)
		}
		sum := "h1:" + rapid.StringMatching(`[A-Za-z0-9+/]{43}=`).Draw(t, "sum")
		path := "example.com/" + rapid.StringMatching(`[a-z]{1,16}`).Draw(t, "module")
		key := path + "@v" + version
		input := path + whitespace + "v" + version + whitespace + sum + "\n" + path + " v" + version + "/go.mod h1:ignored=\ninvalid line\n"
		got := ParseGoSum([]byte(input))
		if len(got) != 1 || got[key] != sum {
			t.Fatalf("checksum extraction: %v", got)
		}
	})
}

func TestPropertiesCodesignExtraction(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.StringMatching(`[A-Za-z0-9.=]{1,40}`).Draw(t, "identifier")
		authorities := rapid.SliceOf(rapid.StringMatching(`[A-Za-z0-9.=]{1,40}`)).Draw(t, "authorities")
		linker := rapid.Bool().Draw(t, "linker")
		flags := "adhoc"
		if linker {
			flags += ",linker-signed"
		}
		input := "Identifier=" + id + "\nFormat=Mach-O thin (arm64)\nCodeDirectory v=20400 flags=(" + flags + ")\nSignature=adhoc\nTeamIdentifier=not set\n"
		for _, a := range authorities {
			input += "Authority=" + a + "\n"
		}
		got := ParseCodesignDisplay(input)
		if got.Identifier != id || !got.Adhoc || got.LinkerSigned != linker || strings.Join(got.Authorities, "\n") != strings.Join(authorities, "\n") {
			t.Fatalf("fields lost: %+v", got)
		}
		if (CheckAdhoc(got) == nil) != (len(authorities) == 0) {
			t.Fatal("authority signing policy violated")
		}
	})
}

func TestPropertiesMachODecoding(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		major := rapid.IntRange(1, 40).Draw(t, "major")
		minor := rapid.IntRange(0, 255).Draw(t, "minor")
		patch := rapid.IntRange(0, 255).Draw(t, "patch")
		cpu := rapid.SampledFrom([]macho.Cpu{macho.CpuArm64, macho.CpuAmd64}).Draw(t, "cpu")
		executable := rapid.Bool().Draw(t, "executable")
		kind := macho.TypeExec
		if !executable {
			kind = macho.TypeDylib
		}
		platform := rapid.SampledFrom([]uint32{platformMacOS, 2}).Draw(t, "platform")
		min := uint32(major<<16 | minor<<8 | patch)
		got, err := InspectMachOBytes(fixtureMachO(cpu, kind, platform, min))
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("%d.%d.%d", major, minor, patch)
		if got.MinOS != want || got.CPU != cpuName(cpu) {
			t.Fatalf("decode: %+v, want %s", got, want)
		}
		allowed := cpu == macho.CpuArm64 && executable && platform == platformMacOS && (major < 14 || major == 14 && minor == 0 && patch == 0)
		if (CheckMachO(got, SupportedMinMacOS) == nil) != allowed {
			t.Fatalf("policy: %+v", got)
		}
	})
}
