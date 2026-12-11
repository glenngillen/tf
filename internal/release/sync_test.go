// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type stubRunner struct {
	handle func(c Command) Result
	calls  []Command
}

func (s *stubRunner) Run(_ context.Context, c Command) Result {
	s.calls = append(s.calls, c)
	return s.handle(c)
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSyncLicensesCollectsLinkedModulesAndToolchain(t *testing.T) {
	root := t.TempDir()
	repo, goroot, mod := filepath.Join(root, "repo"), filepath.Join(root, "goroot"), filepath.Join(root, "mod")
	writeFile(t, filepath.Join(repo, "go.sum"), "example.com/a v1.0.0 h1:aaa=\n")
	writeFile(t, filepath.Join(goroot, "LICENSE"), bsdText)
	writeFile(t, filepath.Join(goroot, "PATENTS"), "patent grant")
	writeFile(t, filepath.Join(mod, "LICENSE"), mitText)
	writeFile(t, filepath.Join(mod, "README.md"), "not a notice")
	r := &stubRunner{handle: func(c Command) Result {
		if c.Args[0] == "env" {
			return Result{Stdout: []byte("go1.25.13\n" + goroot + "\n")}
		}
		return Result{Stdout: []byte("example.com/a\tv1.0.0\t" + mod + "\t\n")}
	}}
	out, err := SyncLicenses(context.Background(), r, "go", repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	inv := out.Inventory
	if len(inv.Components) != 2 || inv.Components[0].Path != "go" || inv.Components[1].License != "MIT" || inv.Components[1].Sum != "h1:aaa=" {
		t.Fatalf("inventory %+v", inv.Components)
	}
	if len(inv.Components[0].Files) != 2 {
		t.Fatal("toolchain PATENTS not collected")
	}
	if _, ok := out.Files["example.com/a@v1.0.0/README.md"]; ok {
		t.Fatal("README collected as notice")
	}
	for _, c := range r.calls {
		if !strings.Contains(strings.Join(c.Env, " "), "GOOS=darwin") || !strings.Contains(strings.Join(c.Env, " "), "GOARCH=arm64") {
			t.Fatalf("command not run for darwin/arm64: %v", c.Env)
		}
	}
	fsys := fstest.MapFS{}
	for p, b := range out.Files {
		fsys[p] = &fstest.MapFile{Data: b}
	}
	if p := FileProblems(fsys, inv); len(p) != 0 {
		t.Fatalf("synced files fail verification: %v", p)
	}
}

func TestSyncLicensesFailsOnMissingMaterial(t *testing.T) {
	root := t.TempDir()
	repo, goroot, mod := filepath.Join(root, "repo"), filepath.Join(root, "goroot"), filepath.Join(root, "mod")
	writeFile(t, filepath.Join(repo, "go.sum"), "example.com/a v1.0.0 h1:aaa=\n")
	writeFile(t, filepath.Join(mod, "README.md"), "x")
	r := &stubRunner{handle: func(c Command) Result {
		if c.Args[0] == "env" {
			return Result{Stdout: []byte("go1.25.13\n" + goroot + "\n")}
		}
		return Result{Stdout: []byte("example.com/a\tv1.0.0\t" + mod + "\t\n")}
	}}
	if _, err := SyncLicenses(context.Background(), r, "go", repo, nil); err == nil || !strings.Contains(err.Error(), "official golang.org/toolchain") {
		t.Fatalf("toolchain without LICENSE accepted: %v", err)
	}
	writeFile(t, filepath.Join(goroot, "PATENTS"), "grant")
	writeFile(t, filepath.Join(goroot, "LICENSE"), bsdText)
	if _, err := SyncLicenses(context.Background(), r, "go", repo, nil); err == nil || !strings.Contains(err.Error(), "no license text") {
		t.Fatalf("module without license accepted: %v", err)
	}
}
