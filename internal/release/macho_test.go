// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"debug/macho"
	"encoding/binary"
	"strings"
	"testing"
)

// fixtureMachO builds a minimal 64-bit Mach-O header with one
// LC_BUILD_VERSION load command.
func fixtureMachO(cpu macho.Cpu, ftype macho.Type, platform, minos uint32) []byte {
	b := make([]byte, 32+24)
	le := binary.LittleEndian
	le.PutUint32(b[0:], macho.Magic64)
	le.PutUint32(b[4:], uint32(cpu))
	le.PutUint32(b[12:], uint32(ftype))
	le.PutUint32(b[16:], 1)
	le.PutUint32(b[20:], 24)
	le.PutUint32(b[32:], lcBuildVersion)
	le.PutUint32(b[36:], 24)
	le.PutUint32(b[40:], platform)
	le.PutUint32(b[44:], minos)
	le.PutUint32(b[48:], 0x001a0000)
	return b
}

func TestInspectMachOAcceptsLowerMinimum(t *testing.T) {
	info, err := InspectMachOBytes(fixtureMachO(macho.CpuArm64, macho.TypeExec, platformMacOS, 0x000c0000))
	if err != nil {
		t.Fatal(err)
	}
	if info.CPU != "arm64" || info.MinOS != "12.0.0" || info.Platform != "macOS" || info.SDK != "26.0.0" {
		t.Fatalf("unexpected %+v", info)
	}
	if err := CheckMachO(info, SupportedMinMacOS); err != nil {
		t.Fatal(err)
	}
	if !info.MinOSBelowFloor(SupportedMinMacOS) {
		t.Fatal("12.0 should be recorded as below the 27.0 floor")
	}
}

func TestCheckMachORejections(t *testing.T) {
	cases := map[string][]byte{
		"exceeds approved floor": fixtureMachO(macho.CpuArm64, macho.TypeExec, platformMacOS, 0x001c0000),
		"is not arm64":           fixtureMachO(macho.CpuAmd64, macho.TypeExec, platformMacOS, 0x000c0000),
		"not an executable":      fixtureMachO(macho.CpuArm64, macho.TypeDylib, platformMacOS, 0x000c0000),
		"is not macOS":           fixtureMachO(macho.CpuArm64, macho.TypeExec, 2, 0x000c0000),
	}
	for want, b := range cases {
		info, err := InspectMachOBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckMachO(info, SupportedMinMacOS); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestInspectMachORejectsFatAndGarbage(t *testing.T) {
	fat := make([]byte, 8)
	binary.BigEndian.PutUint32(fat, macho.MagicFat)
	info, err := InspectMachOBytes(fat)
	if err != nil || !info.Fat || CheckMachO(info, SupportedMinMacOS) == nil {
		t.Fatalf("fat binary must be refused: %+v %v", info, err)
	}
	if _, err := InspectMachOBytes([]byte("#!/bin/sh\necho hi\n")); err == nil {
		t.Fatal("script accepted as Mach-O")
	}
}
