// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"archive/tar"
	"bytes"
	"context"
	"debug/macho"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

const fixtureRevision = "0123456789abcdef0123456789abcdef01234567"

type packageFixture struct {
	opts     PackageOptions
	runner   *stubRunner
	override map[string]func(c Command) (Result, bool)
	binary   []byte
	source   map[string][]byte
	bi       *debug.BuildInfo
}

func newPackageFixture(t *testing.T) *packageFixture {
	t.Helper()
	license, err := os.ReadFile("../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	inv, fsys := fixtureInventory()
	invBytes, _ := MarshalInventory(inv)
	src := map[string][]byte{
		"go.mod":                     []byte("module tf\n\ngo 1.25.0\n"),
		"LICENSE":                    license,
		"cmd/tf/main.go":             []byte("package main\n"),
		"third_party/inventory.json": invBytes,
	}
	for p, f := range fsys {
		src["third_party/"+p] = f.Data
	}
	repo := t.TempDir()
	f := &packageFixture{
		binary:   fixtureMachO(macho.CpuArm64, macho.TypeExec, platformMacOS, 0x000c0000),
		source:   src,
		override: map[string]func(c Command) (Result, bool){},
		bi:       &debug.BuildInfo{GoVersion: "go1.25.13", Deps: []*debug.Module{{Path: "example.com/a", Version: "v1.0.0", Sum: "h1:aaa"}}},
	}
	f.runner = &stubRunner{handle: f.handle}
	f.opts = PackageOptions{
		Kind: KindProduction, Revision: fixtureRevision, Repo: repo, GoBin: "go",
		OutDir: filepath.Join(repo, "dist", "out"), WorkDir: filepath.Join(repo, ".tmp", "work"),
		ModuleProxy: "file:///cache", Now: func() time.Time { return epoch },
		ReadBuildInfo: func(string) (*debug.BuildInfo, error) { return f.bi, nil },
	}
	return f
}

func (f *packageFixture) handle(c Command) Result {
	key := c.Name
	if c.Name == "git" {
		key += " " + c.Args[2]
	} else if len(c.Args) > 0 {
		key += " " + c.Args[0]
	}
	if o, ok := f.override[key]; ok {
		if r, handled := o(c); handled {
			return r
		}
	}
	switch key {
	case "git rev-parse":
		return Result{Stdout: []byte(fixtureRevision + "\n")}
	case "git status":
		return Result{}
	case "git show":
		return Result{Stdout: []byte("1790000000\n")}
	case "git archive":
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": fixtureRevision}})
		for p, b := range f.source {
			_ = tw.WriteHeader(&tar.Header{Name: p, Mode: 0o644, Size: int64(len(b)), Typeflag: tar.TypeReg})
			_, _ = tw.Write(b)
		}
		_ = tw.Close()
		return Result{Stdout: buf.Bytes()}
	case "go env":
		return Result{Stdout: []byte("go1.25.13\n/goroot\n")}
	case "go build":
		out := c.Args[len(c.Args)-2]
		_ = os.MkdirAll(filepath.Dir(out), 0o755)
		_ = os.WriteFile(out, f.binary, 0o755)
		return Result{}
	case "codesign --verify":
		return Result{Stderr: []byte(c.Args[len(c.Args)-1] + ": valid on disk\n")}
	case "codesign -dv":
		return Result{Stderr: []byte(goLinkerSigned)}
	}
	return Result{ExitCode: 127, Stderr: []byte("unexpected command " + c.String())}
}

func TestPackageProducesVerifiedManifest(t *testing.T) {
	f := newPackageFixture(t)
	res, err := Package(context.Background(), f.runner, f.opts)
	if err != nil {
		t.Fatal(err)
	}
	m := res.Manifest
	if m.Identity.Archive != "tf_0.1.0_darwin_arm64.tar.gz" || m.Source.Revision != fixtureRevision || m.Toolchain.GoVersion != "go1.25.13" {
		t.Fatalf("identity %+v", m.Identity)
	}
	if !m.Binary.MinOSBelowFloor || m.Binary.MachO.MinOS != "12.0.0" {
		t.Fatalf("binary minimum not recorded: %+v", m.Binary)
	}
	raw, err := os.ReadFile(res.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseManifest(raw)
	if err != nil {
		t.Fatalf("written manifest invalid: %v", err)
	}
	archive, _ := os.ReadFile(res.ArchivePath)
	if SHA256Hex(archive) != back.Archive.SHA256 {
		t.Fatal("archive digest mismatch")
	}
	for _, want := range []string{"/tf", "/LICENSE", "/SOURCE.md", "/third_party/NOTICES.md", "/third_party/example.com/a@v1.0.0/LICENSE", "/third_party/go@go1.25.13/LICENSE"} {
		if _, ok := back.Entry(m.Identity.TopLevelDir + want); !ok {
			t.Errorf("archive lacks %s", want)
		}
	}
	sums, _ := os.ReadFile(filepath.Join(f.opts.OutDir, "SHA256SUMS"))
	if string(sums) != back.Archive.SHA256+"  tf_0.1.0_darwin_arm64.tar.gz\n" {
		t.Fatalf("SHA256SUMS %q", sums)
	}
	for _, c := range f.runner.calls {
		for _, a := range c.Args {
			if a == "push" || a == "tag" || a == "upload" || a == "release" {
				t.Fatalf("publishing command issued: %s", c)
			}
		}
		if c.Name == "go" && c.Args[0] == "build" {
			env := strings.Join(c.Env, " ")
			for _, want := range []string{"GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOCACHE=" + f.opts.WorkDir} {
				if !strings.Contains(env, want) {
					t.Errorf("build env lacks %s", want)
				}
			}
		}
	}
	// A second run must refuse to overwrite the produced artifacts.
	if _, err := Package(context.Background(), f.runner, f.opts); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("overwrite accepted: %v", err)
	}
}

func TestPackagePredecessorIsMarked(t *testing.T) {
	f := newPackageFixture(t)
	f.opts.Kind = KindPredecessor
	res, err := Package(context.Background(), f.runner, f.opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Manifest.Entry(res.Manifest.Identity.TopLevelDir + "/" + PredecessorMarker); !ok || res.Manifest.Identity.Tag != "" {
		t.Fatal("predecessor not marked")
	}
}

func TestPackageRefusals(t *testing.T) {
	cases := map[string]struct {
		mutate func(f *packageFixture)
		want   string
	}{
		"short revision":    {func(f *packageFixture) { f.opts.Revision = "0123456" }, "full 40-character"},
		"unknown kind":      {func(f *packageFixture) { f.opts.Kind = "beta" }, "unknown artifact kind"},
		"unsafe out dir":    {func(f *packageFixture) { f.opts.OutDir = "/tmp/elsewhere" }, "inside the repository"},
		"dirty tree":        {func(f *packageFixture) { f.override["git status"] = fixed(Result{Stdout: []byte(" M LICENSE\n")}) }, "dirty source"},
		"missing commit":    {func(f *packageFixture) { f.override["git rev-parse"] = fixed(Result{ExitCode: 128}) }, "not a commit"},
		"old toolchain":     {func(f *packageFixture) { f.override["go env"] = fixed(Result{Stdout: []byte("go1.24.9\n/goroot\n")}) }, "does not satisfy go.mod"},
		"rc toolchain":      {func(f *packageFixture) { f.override["go env"] = fixed(Result{Stdout: []byte("go1.26rc1\n/goroot\n")}) }, "unsupported Go version"},
		"truncated license": {func(f *packageFixture) { f.source["LICENSE"] = []byte("... (644 more lines)") }, "complete GPL-3.0"},
		"missing notice":    {func(f *packageFixture) { delete(f.source, "third_party/example.com/a@v1.0.0/LICENSE") }, "missing or inconsistent notices"},
		"missing inventory": {func(f *packageFixture) { delete(f.source, "third_party/inventory.json") }, "missing notices"},
		"failed build": {func(f *packageFixture) {
			f.override["go build"] = fixed(Result{ExitCode: 1, Stderr: []byte("compile error")})
		}, "build failed"},
		"intel binary": {func(f *packageFixture) {
			f.binary = fixtureMachO(macho.CpuAmd64, macho.TypeExec, platformMacOS, 0x000c0000)
		}, "not arm64"},
		"min above floor": {func(f *packageFixture) {
			f.binary = fixtureMachO(macho.CpuArm64, macho.TypeExec, platformMacOS, 0x001c0000)
		}, "exceeds approved floor"},
		"unlisted module": {func(f *packageFixture) {
			f.bi.Deps = append(f.bi.Deps, &debug.Module{Path: "example.com/new", Version: "v1"})
		}, "no licensing material"},
		"invalid signature": {func(f *packageFixture) {
			f.override["codesign --verify"] = fixed(Result{ExitCode: 1, Stderr: []byte("invalid signature (code or signature have been modified)")})
		}, "invalid signature"},
		"developer id": {func(f *packageFixture) {
			f.override["codesign -dv"] = fixed(Result{Stderr: []byte("Format=Mach-O thin (arm64)\nAuthority=Developer ID Application: X\nTeamIdentifier=ABC\n")})
		}, "not ad-hoc"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newPackageFixture(t)
			tc.mutate(f)
			_, err := Package(context.Background(), f.runner, f.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
			if f.opts.OutDir != "/tmp/elsewhere" {
				if _, statErr := os.Stat(filepath.Join(f.opts.OutDir, "manifest.json")); statErr == nil {
					t.Fatal("manifest written for a failed package run")
				}
			}
		})
	}
}

func fixed(r Result) func(Command) (Result, bool) {
	return func(Command) (Result, bool) { return r, true }
}

func TestCheckToolchain(t *testing.T) {
	if err := CheckToolchain("go1.25.13", "1.25.0", ""); err != nil {
		t.Fatal(err)
	}
	if CheckToolchain("go1.25.13", "1.25.0", "go1.26.0") == nil {
		t.Fatal("toolchain directive ignored")
	}
	if g, tc := ParseGoMod([]byte("module tf\n\ngo 1.25.0\ntoolchain go1.25.4\n")); g != "1.25.0" || tc != "go1.25.4" {
		t.Fatalf("%s %s", g, tc)
	}
}

func TestInsideDir(t *testing.T) {
	if !InsideDir("/r", "/r/a/b") || InsideDir("/r", "/r/../x") || InsideDir("/r", "/rx") || InsideDir("/r", "/") {
		t.Fatal("InsideDir")
	}
}

func TestPackageRefusesSymlinkEscapes(t *testing.T) {
	cases := map[string]func(f *packageFixture, outside string){
		"empty symlinked out dir": func(f *packageFixture, outside string) {
			if err := os.Symlink(outside, f.opts.OutDir); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked ancestor of work dir": func(f *packageFixture, outside string) {
			link := filepath.Join(f.opts.Repo, "escape")
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			f.opts.WorkDir = filepath.Join(link, "nested", "work")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newPackageFixture(t)
			outside := t.TempDir()
			_ = os.MkdirAll(filepath.Dir(f.opts.OutDir), 0o755)
			mutate(f, outside)
			_, err := Package(context.Background(), f.runner, f.opts)
			if err == nil || !strings.Contains(err.Error(), "resolves outside") {
				t.Fatalf("want symlink escape refusal, got %v", err)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Fatalf("wrote outside the repository: %v", entries)
			}
		})
	}
}

func TestResolvePath(t *testing.T) {
	root := t.TempDir()
	real, _ := filepath.EvalSymlinks(root)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	got, err := ResolvePath(filepath.Join(root, "a", "b"))
	if err != nil || got != filepath.Join(real, "a", "b") {
		t.Fatalf("%s %v", got, err)
	}
	if ok, _ := ResolvedInside(root, filepath.Join(root, "a", "b")); !ok {
		t.Fatal("plain descendant rejected")
	}
	if ok, _ := ResolvedInside(root, filepath.Join(root, "link", "x")); ok {
		t.Fatal("symlink escape accepted")
	}
	if ok, _ := ResolvedInside(root, filepath.Join(root, "..", filepath.Base(outside))); ok {
		t.Fatal("parent escape accepted")
	}
}
