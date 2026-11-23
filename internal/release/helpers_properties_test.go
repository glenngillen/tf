// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var (
	envKey     = rapid.SampledFrom([]string{"PATH", "HOME", "LANG", "TERM", "TF_ENGINE", "A"})
	envValue   = rapid.StringMatching(`[a-z0-9/=:]{0,6}`)
	pathSeg    = rapid.StringMatching(`[a-z][a-z0-9]{0,4}`)
	versionTok = rapid.StringMatching(`[0-9]{1,2}(\.[0-9]{1,2}){0,2}`)
)

func envPair(t *rapid.T, label string) string {
	return envKey.Draw(t, label+"-key") + "=" + envValue.Draw(t, label+"-value")
}

// Overlay keys replace every matching base entry; unrelated base entries keep
// their order; overlay entries follow verbatim.
func TestPropertiesMergeEnv(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		base := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) string { return envPair(t, "base") }), 0, 8).Draw(t, "base")
		overlay := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) string { return envPair(t, "overlay") }), 0, 4).Draw(t, "overlay")
		baseCopy := append([]string(nil), base...)
		got := MergeEnv(base, overlay...)

		if strings.Join(base, "\x00") != strings.Join(baseCopy, "\x00") {
			t.Fatalf("base mutated: %q -> %q", baseCopy, base)
		}
		overlaid := map[string]bool{}
		for _, kv := range overlay {
			k, _, _ := strings.Cut(kv, "=")
			overlaid[k] = true
		}
		var kept []string
		for _, kv := range base {
			if k, _, _ := strings.Cut(kv, "="); !overlaid[k] {
				kept = append(kept, kv)
			}
		}
		if len(got) != len(kept)+len(overlay) {
			t.Fatalf("MergeEnv(%q, %q) = %q", base, overlay, got)
		}
		for i, kv := range kept {
			if got[i] != kv {
				t.Fatalf("unrelated base entry %d: got %q want %q (%q)", i, got[i], kv, got)
			}
		}
		for i, kv := range overlay {
			if got[len(kept)+i] != kv {
				t.Fatalf("overlay entry %d: got %q want %q (%q)", i, got[len(kept)+i], kv, got)
			}
		}
		// The effective (last) value of each overlaid key is the overlay's.
		last := map[string]string{}
		for _, kv := range got {
			k, v, _ := strings.Cut(kv, "=")
			last[k] = v
		}
		for _, kv := range overlay {
			k, _, _ := strings.Cut(kv, "=")
			want := ""
			for _, o := range overlay {
				if ok, ov, _ := strings.Cut(o, "="); ok == k {
					want = ov
				}
			}
			if last[k] != want {
				t.Fatalf("key %s resolves to %q, want overlay %q", k, last[k], want)
			}
		}
	})
}

// Containment is decided on cleaned paths: descendants (including names that
// merely start with "..") are inside; parents, siblings sharing a prefix and
// ".." escapes are not.
func TestPropertiesInsideDir(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dirSegs := rapid.SliceOfN(pathSeg, 1, 4).Draw(t, "dir")
		dir := "/" + strings.Join(dirSegs, "/")
		child := rapid.SliceOfN(pathSeg, 1, 3).Draw(t, "child")
		noise := rapid.SampledFrom([]string{"", "/", "/.", "/./"}).Draw(t, "noise")
		dirArg := dir + noise

		inside := []string{
			dir,
			filepath.Join(dir, strings.Join(child, "/")),
			dir + "/./" + strings.Join(child, "/./"),
			dir + "/" + child[0] + "/../" + strings.Join(child, "/"),
			dir + "/.." + child[0],
		}
		for _, p := range inside {
			if !InsideDir(dirArg, p) {
				t.Fatalf("InsideDir(%q, %q) = false, want true", dirArg, p)
			}
		}
		suffix := pathSeg.Draw(t, "suffix")
		outside := []string{
			filepath.Dir(dir),
			dir + suffix,
			dir + suffix + "/" + strings.Join(child, "/"),
			dir + "/../" + dirSegs[len(dirSegs)-1] + suffix,
			dir + "/" + child[0] + "/../../" + dirSegs[len(dirSegs)-1] + suffix,
			dir + "/" + strings.Join(child, "/") + strings.Repeat("/..", len(child)+1),
		}
		for _, p := range outside {
			if InsideDir(dirArg, p) {
				t.Fatalf("InsideDir(%q, %q) = true, want false", dirArg, p)
			}
		}
	})
}

// A version matches only as an exact token after the "tf" name; prefixes,
// suffixes and other formulae never match.
func TestPropertiesHasVersion(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		versions := rapid.SliceOfN(versionTok, 0, 4).Draw(t, "versions")
		want := versionTok.Draw(t, "want")
		list := strings.Join(append([]string{"tf"}, versions...), " ") + rapid.SampledFrom([]string{"", "\n", " \n"}).Draw(t, "eol")

		present := false
		for _, v := range versions {
			present = present || v == want
		}
		if got := hasVersion(list, want); got != present {
			t.Fatalf("hasVersion(%q, %q) = %t, want %t", list, want, got, present)
		}
		affix := rapid.StringMatching(`[0-9._a-z]{1,3}`).Draw(t, "affix")
		for _, l := range []string{"tf " + want + affix, "tf " + affix + want, "tfx " + want, "other " + want, want} {
			if hasVersion(l, want) {
				t.Fatalf("hasVersion(%q, %q) matched a non-exact token", l, want)
			}
		}
		// Arbitrary input never panics, and an empty version never matches.
		if hasVersion(rapid.String().Draw(t, "arbitrary"), "") {
			t.Fatal("empty version matched")
		}
	})
}
