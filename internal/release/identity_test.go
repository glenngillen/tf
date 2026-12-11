// SPDX-License-Identifier: GPL-3.0-only

package release

import "testing"

func TestProductionIdentity(t *testing.T) {
	id, err := IdentityFor(KindProduction)
	if err != nil {
		t.Fatal(err)
	}
	if id.Version != "0.1.0" || id.Tag != "v0.1.0" || id.Archive != "tf_0.1.0_darwin_arm64.tar.gz" || id.MinMacOS != "14.0" {
		t.Fatalf("unexpected identity %+v", id)
	}
	if id.ReleaseURL != "https://github.com/glenngillen/tf/releases/download/v0.1.0/tf_0.1.0_darwin_arm64.tar.gz" {
		t.Fatalf("url %s", id.ReleaseURL)
	}
	if err := id.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestIdentityRejectsMismatch(t *testing.T) {
	id, _ := IdentityFor(KindProduction)
	for _, mutate := range []func(*Identity){
		func(i *Identity) { i.Version = "0.1.1" },
		func(i *Identity) { i.Tag = "0.1.0" },
		func(i *Identity) { i.Archive = "tf_0.1.0_darwin_amd64.tar.gz" },
		func(i *Identity) { i.MinMacOS = "26.0" },
		func(i *Identity) { i.Kind = "beta" },
	} {
		bad := id
		mutate(&bad)
		if bad.Validate() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestPredecessorIdentityHasNoReleaseTag(t *testing.T) {
	id, _ := IdentityFor(KindPredecessor)
	if id.Tag != "" || id.ReleaseURL != "" || id.Version == ReleaseVersion {
		t.Fatalf("predecessor must not look official: %+v", id)
	}
}
