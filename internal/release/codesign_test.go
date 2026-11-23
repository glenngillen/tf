// SPDX-License-Identifier: GPL-3.0-only

package release

import "testing"

const goLinkerSigned = `Executable=/work/tf
Identifier=a.out
Format=Mach-O thin (arm64)
CodeDirectory v=20400 size=41233 flags=0x20002(adhoc,linker-signed) hashes=1286+0 location=embedded
Hash type=sha256 size=32
CandidateCDHash sha256=0123
Signature=adhoc
Info.plist=not bound
TeamIdentifier=not set
Sealed Resources=none
Internal requirements=none
`

func TestParseCodesignAdhoc(t *testing.T) {
	info := ParseCodesignDisplay(goLinkerSigned)
	if !info.Adhoc || !info.LinkerSigned || info.Identifier != "a.out" || info.TeamIdentifier != "not set" {
		t.Fatalf("unexpected %+v", info)
	}
	if err := CheckAdhoc(info); err != nil {
		t.Fatal(err)
	}
}

func TestCheckAdhocRejectsDeveloperIDAndUnsigned(t *testing.T) {
	devID := ParseCodesignDisplay("Format=Mach-O thin (arm64)\nAuthority=Developer ID Application: X\nTeamIdentifier=ABCDE12345\nSignature size=9000\n")
	if CheckAdhoc(devID) == nil {
		t.Fatal("Developer ID signature accepted")
	}
	if CheckAdhoc(ParseCodesignDisplay("/work/tf: code object is not signed at all\n")) == nil {
		t.Fatal("unsigned binary accepted")
	}
	if CheckAdhoc(ParseCodesignDisplay("Format=Mach-O thin (x86_64)\nSignature=adhoc\n")) == nil {
		t.Fatal("x86_64 accepted")
	}
}
