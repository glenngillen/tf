// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	lcBuildVersion     = 0x32
	lcVersionMinMacOSX = 0x24
	platformMacOS      = 1
)

// MachOInfo is what the binary itself declares, independent of any
// deployment-target environment variable used during the build.
type MachOInfo struct {
	Fat      bool   `json:"fat"`
	CPU      string `json:"cpu"`
	FileType string `json:"file_type"`
	Platform string `json:"platform"`
	MinOS    string `json:"min_os"`
	SDK      string `json:"sdk"`
	LoadCmd  string `json:"load_command"`
}

// InspectMachO parses a thin Mach-O image. Universal (fat) binaries are
// reported, not unpacked: the release must be a single arm64 slice.
func InspectMachO(r io.ReaderAt) (MachOInfo, error) {
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], 0); err != nil {
		return MachOInfo{}, fmt.Errorf("read Mach-O magic: %w", err)
	}
	if binary.BigEndian.Uint32(magic[:]) == macho.MagicFat {
		return MachOInfo{Fat: true}, nil
	}
	f, err := macho.NewFile(r)
	if err != nil {
		return MachOInfo{}, fmt.Errorf("not a Mach-O binary: %w", err)
	}
	info := MachOInfo{CPU: cpuName(f.Cpu), FileType: f.Type.String()}
	for _, l := range f.Loads {
		raw := l.Raw()
		if len(raw) < 16 {
			continue
		}
		cmd := f.ByteOrder.Uint32(raw[0:4])
		switch {
		case cmd == lcBuildVersion && len(raw) >= 20:
			platform := f.ByteOrder.Uint32(raw[8:12])
			info.Platform = platformName(platform)
			info.MinOS = DecodeMachOVersion(f.ByteOrder.Uint32(raw[12:16])).String()
			info.SDK = DecodeMachOVersion(f.ByteOrder.Uint32(raw[16:20])).String()
			info.LoadCmd = "LC_BUILD_VERSION"
		case cmd == lcVersionMinMacOSX && info.LoadCmd == "":
			info.Platform = "macOS"
			info.MinOS = DecodeMachOVersion(f.ByteOrder.Uint32(raw[8:12])).String()
			info.SDK = DecodeMachOVersion(f.ByteOrder.Uint32(raw[12:16])).String()
			info.LoadCmd = "LC_VERSION_MIN_MACOSX"
		}
	}
	return info, nil
}

// InspectMachOBytes is a convenience wrapper.
func InspectMachOBytes(b []byte) (MachOInfo, error) { return InspectMachO(bytes.NewReader(b)) }

// CheckMachO enforces the packaging rule: a single arm64 macOS executable
// whose declared minimum OS does not exceed the approved support floor. A
// lower declared minimum is acceptable; the formula enforces the floor.
func CheckMachO(info MachOInfo, floor string) error {
	var errs []error
	if info.Fat {
		return errors.New("universal (fat) binary: release must be a single arm64 slice")
	}
	if info.CPU != "arm64" {
		errs = append(errs, fmt.Errorf("cpu %q is not arm64", info.CPU))
	}
	if info.FileType != macho.TypeExec.String() {
		errs = append(errs, fmt.Errorf("file type %q is not an executable", info.FileType))
	}
	if info.Platform != "macOS" {
		errs = append(errs, fmt.Errorf("platform %q is not macOS", info.Platform))
	}
	if info.MinOS == "" {
		errs = append(errs, errors.New("binary declares no minimum macOS version"))
	} else {
		limit, err := ParseMacOSVersion(floor)
		minOS, err2 := ParseMacOSVersion(info.MinOS)
		if err != nil || err2 != nil {
			errs = append(errs, errors.Join(err, err2))
		} else if minOS.Compare(limit) > 0 {
			errs = append(errs, fmt.Errorf("binary minimum macOS %s exceeds approved floor %s", info.MinOS, floor))
		}
	}
	return errors.Join(errs...)
}

// MinOSBelowFloor reports whether the binary's own minimum is lower than the
// approved support floor (recorded and documented; it does not widen support).
func (info MachOInfo) MinOSBelowFloor(floor string) bool {
	limit, err := ParseMacOSVersion(floor)
	minOS, err2 := ParseMacOSVersion(info.MinOS)
	return err == nil && err2 == nil && minOS.Compare(limit) < 0
}

func cpuName(c macho.Cpu) string {
	switch c {
	case macho.CpuArm64:
		return "arm64"
	case macho.CpuAmd64:
		return "x86_64"
	}
	return c.String()
}

func platformName(p uint32) string {
	if p == platformMacOS {
		return "macOS"
	}
	return fmt.Sprintf("platform-%d", p)
}
