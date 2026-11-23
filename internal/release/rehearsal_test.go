// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
	"tf/packaging/homebrew"
)

// fakeBrew simulates an isolated Homebrew installation and the installed tf
// executable so the runner's control flow and evidence can be tested without
// spawning processes.
type fakeBrew struct {
	t           *testing.T
	prefix      string
	osVersion   string
	arch        string
	ignoreSum   bool
	failInstall bool
	installs    int
	calls       []Command
}

func (b *fakeBrew) Run(_ context.Context, c Command) Result {
	b.calls = append(b.calls, c)
	switch {
	case c.Name == "sw_vers" && c.Args[0] == "-productVersion":
		return Result{Stdout: []byte(b.osVersion + "\n")}
	case c.Name == "sw_vers":
		return Result{Stdout: []byte("27A100\n")}
	case c.Name == "uname":
		return Result{Stdout: []byte(b.arch + "\n")}
	case c.Name == "git":
		switch c.Args[2] {
		case "rev-parse":
			return Result{Stdout: []byte(strings.Repeat("b", 40))}
		case "status":
			return Result{}
		case "show":
			return Result{Stdout: []byte(homebrew.FormulaTemplate)}
		}
	case c.Name == "codesign":
		return Result{}
	case strings.HasSuffix(c.Name, "/brew"):
		return b.brew(c.Args)
	case strings.Contains(c.Name, "/Cellar/tf/"):
		return b.tf(c)
	}
	return Result{ExitCode: 127, Err: fmt.Errorf("unexpected command %s", c)}
}

func (b *fakeBrew) tapDir() string {
	return filepath.Join(b.prefix, "Library", "Taps", "tfrehearsal", "homebrew-local")
}

func (b *fakeBrew) cellar() string { return filepath.Join(b.prefix, "Cellar", "tf") }

func (b *fakeBrew) brew(args []string) Result {
	switch strings.Join(args, " ") {
	case "--prefix", "--repository":
		return Result{Stdout: []byte(b.prefix + "\n")}
	case "--cellar":
		return Result{Stdout: []byte(filepath.Join(b.prefix, "Cellar") + "\n")}
	case "--version":
		return Result{Stdout: []byte("Homebrew 5.0.0\n")}
	case "--repository tfrehearsal/local":
		return Result{Stdout: []byte(b.tapDir() + "\n")}
	case "tap-new --no-git tfrehearsal/local":
		_ = os.MkdirAll(b.tapDir(), 0o755)
		return Result{}
	case "test tfrehearsal/local/tf":
		return Result{}
	case "list --versions tf":
		entries, err := os.ReadDir(b.cellar())
		if err != nil || len(entries) == 0 {
			return Result{ExitCode: 1}
		}
		var v []string
		for _, e := range entries {
			v = append(v, e.Name())
		}
		sort.Sort(sort.Reverse(sort.StringSlice(v)))
		return Result{Stdout: []byte("tf " + strings.Join(v, " ") + "\n")}
	case "uninstall --formula --force tf":
		_ = os.RemoveAll(b.cellar())
		_ = os.Remove(filepath.Join(b.prefix, "bin", "tf"))
		_ = os.Remove(filepath.Join(b.prefix, "opt", "tf"))
		return Result{}
	case "info --json=v2 tfrehearsal/local/tf":
		text, _ := os.ReadFile(filepath.Join(b.tapDir(), "Formula", "tf.rb"))
		f := FormulaFields(string(text))
		var reqs []map[string]any
		if strings.Contains(string(text), "depends_on arch: :arm64") {
			reqs = append(reqs, map[string]any{"name": "arch", "version": "arm64"})
		}
		if strings.Contains(string(text), "depends_on macos: :golden_gate") {
			reqs = append(reqs, map[string]any{"name": "macos", "version": "27"})
		}
		out, _ := json.Marshal(map[string]any{"formulae": []any{map[string]any{"versions": map[string]any{"stable": f["version"][0]}, "license": f["license"][0], "requirements": reqs}}})
		return Result{Stdout: out}
	case "install --formula tfrehearsal/local/tf", "upgrade --formula tfrehearsal/local/tf":
		return b.install(args[0] == "upgrade")
	}
	return Result{ExitCode: 1, Stderr: []byte("unexpected brew " + strings.Join(args, " "))}
}

func (b *fakeBrew) install(upgrade bool) Result {
	b.installs++
	if b.failInstall {
		return Result{ExitCode: 1, Stderr: []byte("Error: simulated failure")}
	}
	text, _ := os.ReadFile(filepath.Join(b.tapDir(), "Formula", "tf.rb"))
	f := FormulaFields(string(text))
	archive, err := os.ReadFile(strings.TrimPrefix(f["url"][0], "file://"))
	if err != nil {
		return Result{ExitCode: 1, Stderr: []byte("Error: Failed to download resource \"tf\"\ncurl: (37) Couldn't open file")}
	}
	if !b.ignoreSum && SHA256Hex(archive) != f["sha256"][0] {
		return Result{ExitCode: 1, Stderr: []byte("Error: SHA256 mismatch\nExpected: x\n  Actual: y")}
	}
	if _, err := os.Stat(b.cellar()); err == nil && !upgrade {
		return Result{Stdout: []byte("already installed and up-to-date")}
	}
	entries, data, err := ReadTarGz(bytes.NewReader(archive))
	if err != nil {
		return Result{ExitCode: 1, Stderr: []byte(err.Error())}
	}
	keg := filepath.Join(b.cellar(), f["version"][0])
	for _, e := range entries {
		if e.Dir {
			continue
		}
		rel := e.Path[strings.Index(e.Path, "/")+1:]
		dst := filepath.Join(keg, "share", "doc", "tf", rel)
		switch rel {
		case "tf":
			dst = filepath.Join(keg, "bin", "tf")
		case "LICENSE":
			dst = filepath.Join(keg, "LICENSE")
		}
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		_ = os.WriteFile(dst, data[e.Path], 0o755)
	}
	for _, d := range []string{"bin", "opt"} {
		_ = os.MkdirAll(filepath.Join(b.prefix, d), 0o755)
	}
	_ = os.Remove(filepath.Join(b.prefix, "bin", "tf"))
	_ = os.Remove(filepath.Join(b.prefix, "opt", "tf"))
	_ = os.Symlink(filepath.Join(keg, "bin", "tf"), filepath.Join(b.prefix, "bin", "tf"))
	_ = os.Symlink(keg, filepath.Join(b.prefix, "opt", "tf"))
	return Result{Stdout: []byte("==> Installing tf\n")}
}

// tf emulates the wrapper's engine selection and delegation contract.
func (b *fakeBrew) tf(c Command) Result {
	env := map[string]string{}
	for _, kv := range c.Env {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	engine, args := "terraform", c.Args
	if v := env["TF_ENGINE"]; v != "" {
		engine = v
	}
	if strings.HasPrefix(args[0], "--engine=") {
		engine, args = strings.TrimPrefix(args[0], "--engine="), args[1:]
	}
	for _, dir := range strings.Split(env["PATH"], ":") {
		if _, err := os.Stat(filepath.Join(dir, engine)); err == nil {
			code := 0
			fmt.Sscan(env["FAKE_ENGINE_EXIT"], &code)
			return Result{Stdout: []byte("fake-" + engine + " args: " + strings.Join(args, " ") + "\n"), ExitCode: code}
		}
	}
	return Result{ExitCode: 1, Stderr: []byte(fmt.Sprintf("tf: find engine %q: exec: %q: executable file not found in $PATH\n", engine, engine))}
}

type rehearsalFixture struct {
	cfg  RehearsalConfig
	brew *fakeBrew
}

func newRehearsalFixture(t *testing.T) *rehearsalFixture {
	t.Helper()
	repo := t.TempDir()
	art := filepath.Join(repo, "dist")
	inputs := map[Kind]ArtifactInput{}
	for _, kind := range []Kind{KindProduction, KindPredecessor} {
		f := newPackageFixture(t)
		f.opts.Kind = kind
		res, err := Package(context.Background(), f.runner, f.opts)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(art, string(kind))
		_ = os.MkdirAll(dir, 0o755)
		in := ArtifactInput{Manifest: filepath.Join(dir, "manifest.json"), Archive: filepath.Join(dir, res.Manifest.Identity.Archive)}
		for src, dst := range map[string]string{res.ManifestPath: in.Manifest, res.ArchivePath: in.Archive} {
			b, _ := os.ReadFile(src)
			_ = os.WriteFile(dst, b, 0o644)
		}
		inputs[kind] = in
	}
	prefix := filepath.Join(repo, ".tmp", "homebrew")
	fb := &fakeBrew{t: t, prefix: prefix, osVersion: "27.0", arch: "arm64"}
	return &rehearsalFixture{brew: fb, cfg: RehearsalConfig{
		Repo: repo, Stage: filepath.Join(repo, ".tmp", "rehearsal"), Brew: filepath.Join(prefix, "bin", "brew"),
		Production: inputs[KindProduction], Predecessor: inputs[KindPredecessor], Now: func() time.Time { return epoch },
	}}
}

func scenario(s RehearsalSummary, name string) ScenarioResult {
	for _, sc := range s.Scenarios {
		if sc.Name == name {
			return sc
		}
	}
	return ScenarioResult{}
}

func TestRehearsalPassesOnlyWhenEveryScenarioPasses(t *testing.T) {
	f := newRehearsalFixture(t)
	s, err := Rehearse(context.Background(), f.brew, f.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Passed() {
		t.Fatalf("expected pass:\n%s", RenderRehearsalSummary(s))
	}
	if !strings.Contains(s.InstalledExecutable, filepath.Join("Cellar", "tf", "0.1.0", "bin", "tf")) {
		t.Fatalf("installed executable %s", s.InstalledExecutable)
	}
	if s.Host["macos_version"] != "27.0" || s.Homebrew["version"] != "Homebrew 5.0.0" || len(s.Artifacts) != 2 || len(s.Formulas) != 4 {
		t.Fatalf("summary identity incomplete: %+v", s)
	}
	ev := filepath.Join(f.cfg.Stage, "evidence")
	log, err := os.ReadFile(filepath.Join(ev, "commands.jsonl"))
	if err != nil || bytes.Count(log, []byte("\n")) != len(f.brew.calls) {
		t.Fatalf("commands.jsonl does not record every command: %v", err)
	}
	var first CommandRecord
	_ = json.Unmarshal(log[:bytes.IndexByte(log, '\n')], &first)
	if first.Argv[0] != "sw_vers" || first.StdoutFile == "" {
		t.Fatalf("first record %+v", first)
	}
	if b, _ := os.ReadFile(filepath.Join(ev, first.StdoutFile)); string(b) != "27.0\n" {
		t.Fatalf("stdout not captured: %q", b)
	}
	md, _ := os.ReadFile(filepath.Join(ev, "summary.md"))
	if !strings.Contains(string(md), "LOCAL REHEARSAL") || !strings.Contains(string(md), "synthetic") {
		t.Fatal("summary does not label the rehearsal")
	}
	up := scenario(s, "upgrade")
	if up.Status != "passed" {
		t.Fatalf("upgrade %+v", up)
	}
}

func TestRehearsalRefusesUnsupportedHostsAndUnsafeHomebrew(t *testing.T) {
	cases := map[string]func(f *rehearsalFixture){
		"old macOS":     func(f *rehearsalFixture) { f.brew.osVersion = "26.6.2" },
		"intel":         func(f *rehearsalFixture) { f.brew.arch = "x86_64" },
		"standard brew": func(f *rehearsalFixture) { f.cfg.Brew = "/opt/homebrew/bin/brew" },
		"prefix outside repo": func(f *rehearsalFixture) {
			f.brew.prefix = t.TempDir()
			f.cfg.Brew = filepath.Join(f.brew.prefix, "bin", "brew")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newRehearsalFixture(t)
			mutate(f)
			s, err := Rehearse(context.Background(), f.brew, f.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if s.Status != "refused" || s.Passed() {
				t.Fatalf("status %s", s.Status)
			}
			if f.brew.installs != 0 {
				t.Fatal("brew install ran on a refused host")
			}
			if scenario(s, "clean-install").Status != "unexecuted" {
				t.Fatal("later scenarios not marked unexecuted")
			}
		})
	}
}

func TestRehearsalFailurePropagation(t *testing.T) {
	cases := map[string]struct {
		mutate   func(f *rehearsalFixture)
		scenario string
	}{
		"checksum not enforced": {func(f *rehearsalFixture) { f.brew.ignoreSum = true }, "checksum-failure"},
		"install fails":         {func(f *rehearsalFixture) { f.brew.failInstall = true }, "clean-install"},
		"tampered archive": {func(f *rehearsalFixture) {
			_ = os.WriteFile(f.cfg.Production.Archive, []byte("tampered"), 0o644)
		}, "artifacts"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newRehearsalFixture(t)
			tc.mutate(f)
			s, err := Rehearse(context.Background(), f.brew, f.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if s.Passed() || s.Status != "incomplete" {
				t.Fatalf("status %s", s.Status)
			}
			if got := scenario(s, tc.scenario).Status; got != "failed" {
				t.Fatalf("%s status %s", tc.scenario, got)
			}
			md, _ := os.ReadFile(filepath.Join(f.cfg.Stage, "evidence", "summary.md"))
			if !strings.Contains(string(md), "not a successful proof") {
				t.Fatal("failed run summary lacks warning")
			}
		})
	}
}

func TestRehearsalRefusesReusedStage(t *testing.T) {
	f := newRehearsalFixture(t)
	writeFile(t, filepath.Join(f.cfg.Stage, "old"), "x")
	if _, err := Rehearse(context.Background(), f.brew, f.cfg); err == nil {
		t.Fatal("non-empty stage accepted")
	}
}

func TestPropertiesSummarizeStatus(t *testing.T) {
	statuses := []string{statusPassed, statusFailed, statusUnrun, statusRefused}
	rapid.Check(t, func(t *rapid.T) {
		var scenarios []ScenarioResult
		allPassed, anyRefused := true, false
		for _, name := range RequiredScenarios {
			if rapid.Bool().Draw(t, "omit") {
				allPassed = false
				continue
			}
			st := rapid.SampledFrom(statuses).Draw(t, "status")
			cst := rapid.SampledFrom(statuses).Draw(t, "check")
			allPassed = allPassed && st == statusPassed && cst == statusPassed
			anyRefused = anyRefused || st == statusRefused
			scenarios = append(scenarios, ScenarioResult{Name: name, Status: st, Checks: []Check{{Name: "c", Status: cst}}})
		}
		got := SummarizeStatus(scenarios)
		switch {
		case anyRefused && got != statusRefused:
			t.Fatalf("refusal not propagated: %s", got)
		case !anyRefused && (got == summaryPassed) != allPassed:
			t.Fatalf("passed=%v but status %s", allPassed, got)
		}
	})
}

func TestRehearsalFormulaProvenance(t *testing.T) {
	f := newRehearsalFixture(t)
	s, err := Rehearse(context.Background(), f.brew, f.cfg)
	if err != nil || !s.Passed() {
		t.Fatalf("%v: %+v", err, s)
	}
	if s.FormulaSourceRev != strings.Repeat("b", 40) || s.Artifacts[0].Revision != fixtureRevision {
		t.Fatalf("formula and binary revisions conflated: %+v", s)
	}
}

func TestRehearsalCleanInstallRejectsExistingKeg(t *testing.T) {
	f := newRehearsalFixture(t)
	existing := filepath.Join(f.brew.cellar(), ReleaseVersion, "bin", "tf")
	writeFile(t, existing, "existing")
	s, err := Rehearse(context.Background(), f.brew, f.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s.Passed() || scenario(s, "clean-install").Status != statusFailed {
		t.Fatalf("accepted existing installation: %+v", s)
	}
	// The existing keg must survive untouched.
	if b, err := os.ReadFile(existing); err != nil || string(b) != "existing" {
		t.Fatalf("existing keg modified or removed: %q, %v", b, err)
	}
	// Precondition inspected; no mutating brew command ran afterwards.
	inspected := false
	for _, c := range f.brew.calls {
		if c.Name != f.cfg.Brew || len(c.Args) == 0 {
			continue
		}
		switch c.Args[0] {
		case "list":
			inspected = true
		case "install", "upgrade", "uninstall", "reinstall":
			t.Fatalf("mutating command ran after rejected precondition: %v", c.Args)
		}
	}
	if !inspected {
		t.Fatal("initial installation was not inspected")
	}
	if f.brew.installs != 0 {
		t.Fatalf("install invoked %d times", f.brew.installs)
	}
	// Every later scenario stays explicitly unexecuted.
	after := false
	for _, sc := range s.Scenarios {
		if after && sc.Status != statusUnrun {
			t.Fatalf("scenario %s ran after rejected precondition: %+v", sc.Name, sc)
		}
		if sc.Name == "clean-install" {
			after = true
		}
	}
	for _, name := range []string{"engine-delegation", "upgrade", "checksum-failure", "download-failure"} {
		if scenario(s, name).Status != statusUnrun {
			t.Fatalf("%s not unexecuted: %+v", name, scenario(s, name))
		}
	}
}

func TestRehearsalEvidenceWriteFailures(t *testing.T) {
	for _, target := range []string{"stdout", "stderr", "commands.jsonl"} {
		t.Run(target, func(t *testing.T) {
			f := newRehearsalFixture(t)
			ev := t.TempDir()
			log, err := os.Create(filepath.Join(ev, "commands.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			if target == "commands.jsonl" {
				if err := log.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Mkdir(filepath.Join(ev, "001-preflight."+target), 0755); err != nil {
					t.Fatal(err)
				}
			}
			sc := ScenarioResult{Name: "preflight", Status: statusPassed}
			h := &rehearsal{ctx: context.Background(), r: f.brew, cfg: f.cfg, evidence: ev, log: log, current: &sc}
			res := h.run("sw_vers", []string{"-productVersion"}, nil)
			if res.OK() || h.evidenceErr == nil || SummarizeStatus([]ScenarioResult{sc}) == summaryPassed {
				t.Fatal("missing command evidence accepted")
			}
			if len(sc.Checks) != 1 || sc.Checks[0].Status != statusFailed {
				t.Fatalf("missing failure check: %+v", sc)
			}
		})
	}
}

func TestRehearsalRefusesSymlinkEscapes(t *testing.T) {
	cases := map[string]func(f *rehearsalFixture, outside string){
		"symlinked stage": func(f *rehearsalFixture, outside string) {
			_ = os.MkdirAll(filepath.Dir(f.cfg.Stage), 0o755)
			if err := os.Symlink(outside, f.cfg.Stage); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked prefix": func(f *rehearsalFixture, outside string) {
			_ = os.MkdirAll(filepath.Dir(f.brew.prefix), 0o755)
			if err := os.Symlink(outside, f.brew.prefix); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked cellar": func(f *rehearsalFixture, outside string) {
			_ = os.MkdirAll(f.brew.prefix, 0o755)
			if err := os.Symlink(outside, filepath.Join(f.brew.prefix, "Cellar")); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked bin": func(f *rehearsalFixture, outside string) {
			_ = os.MkdirAll(f.brew.prefix, 0o755)
			if err := os.Symlink(outside, filepath.Join(f.brew.prefix, "bin")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newRehearsalFixture(t)
			outside := t.TempDir()
			mutate(f, outside)
			s, err := Rehearse(context.Background(), f.brew, f.cfg)
			if err == nil && (s.Status != "refused" || s.Passed()) {
				t.Fatalf("status %s", s.Status)
			}
			if f.brew.installs != 0 {
				t.Fatal("brew install ran with an escaping destination")
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Fatalf("wrote outside the repository: %v", entries)
			}
		})
	}
}
