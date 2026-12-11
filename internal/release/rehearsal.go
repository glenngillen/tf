// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"tf/packaging/homebrew"
)

// RehearsalSchema identifies rehearsal summaries.
const RehearsalSchema = "tf-homebrew-rehearsal/v1"

// RehearsalLabel states what a rehearsal proves and does not prove.
const RehearsalLabel = "LOCAL REHEARSAL: isolated worktree-local Homebrew prefix with file:// artifacts. " +
	"This is not the published `brew install glenngillen/tap/tf` route, and the upgrade " +
	"predecessor is synthetic, not an earlier official release."

const (
	rehearsalTap   = "tfrehearsal/local"
	rehearsalTF    = rehearsalTap + "/tf"
	missingEngine  = "tf-rehearsal-missing-engine"
	statusPassed   = "passed"
	statusFailed   = "failed"
	statusUnrun    = "unexecuted"
	statusRefused  = "refused"
	summaryPassed  = "passed"
	summaryPartial = "incomplete"
)

// RequiredScenarios are the checks a successful proof must pass, in order.
var RequiredScenarios = []string{
	"preflight", "artifacts", "tap-setup", "platform-guards", "clean-install",
	"engine-delegation", "upgrade", "checksum-failure", "download-failure",
}

// ArtifactInput locates one packaged artifact.
type ArtifactInput struct {
	Manifest string `json:"manifest"`
	Archive  string `json:"archive"`
}

// RehearsalConfig configures one rehearsal run.
type RehearsalConfig struct {
	Repo        string // repository root; staging and the Homebrew prefix must be inside it
	Stage       string // fresh staging directory for formulas, artifacts, HOME, caches and evidence
	Brew        string // isolated Homebrew's brew executable
	Production  ArtifactInput
	Predecessor ArtifactInput
	Now         func() time.Time
}

// CommandRecord is one executed command with its captured output.
type CommandRecord struct {
	Seq        int      `json:"seq"`
	Scenario   string   `json:"scenario"`
	Argv       []string `json:"argv"`
	EnvOverlay []string `json:"env_overlay,omitempty"`
	ExitCode   int      `json:"exit_code"`
	StartError string   `json:"start_error,omitempty"`
	StdoutFile string   `json:"stdout_file"`
	StderrFile string   `json:"stderr_file"`
	Started    string   `json:"started"`
	Finished   string   `json:"finished"`
}

// ScenarioResult records a scenario and its individual checks.
type ScenarioResult struct {
	Name     string  `json:"name"`
	Required bool    `json:"required"`
	Status   string  `json:"status"`
	Checks   []Check `json:"checks"`
}

// FormulaRecord identifies a formula file used during the rehearsal.
type FormulaRecord struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	Version string `json:"version"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
}

// ArtifactRecord identifies an input artifact.
type ArtifactRecord struct {
	Kind           Kind   `json:"kind"`
	Version        string `json:"version"`
	Revision       string `json:"revision"`
	ManifestSHA256 string `json:"manifest_sha256"`
	ArchiveSHA256  string `json:"archive_sha256"`
	BinarySHA256   string `json:"binary_sha256"`
}

// RehearsalSummary is the evidence index written at the end of a run.
type RehearsalSummary struct {
	Schema              string            `json:"schema"`
	Status              string            `json:"status"`
	Label               string            `json:"label"`
	Host                map[string]string `json:"host"`
	Homebrew            map[string]string `json:"homebrew"`
	FormulaSourceRev    string            `json:"formula_source_revision"`
	Artifacts           []ArtifactRecord  `json:"artifacts"`
	Formulas            []FormulaRecord   `json:"formulas"`
	InstalledExecutable string            `json:"installed_executable,omitempty"`
	Scenarios           []ScenarioResult  `json:"scenarios"`
	StartedAt           string            `json:"started_at"`
	FinishedAt          string            `json:"finished_at"`
}

// Passed is true only when every required scenario passed.
func (s RehearsalSummary) Passed() bool { return s.Status == summaryPassed }

// SummarizeStatus derives the overall status: any refused scenario makes the
// run refused; any failed, unexecuted or missing required scenario makes it
// incomplete.
func SummarizeStatus(scenarios []ScenarioResult) string {
	byName := map[string]ScenarioResult{}
	for _, s := range scenarios {
		if s.Status == statusRefused {
			return statusRefused
		}
		byName[s.Name] = s
	}
	for _, name := range RequiredScenarios {
		s, ok := byName[name]
		if !ok || s.Status != statusPassed || len(s.Checks) == 0 {
			return summaryPartial
		}
		for _, c := range s.Checks {
			if c.Status != statusPassed {
				return summaryPartial
			}
		}
	}
	return summaryPassed
}

type rehearsal struct {
	ctx         context.Context
	r           Runner
	cfg         RehearsalConfig
	evidence    string
	seq         int
	log         *os.File
	evidenceErr error
	current     *ScenarioResult
	summary     RehearsalSummary
	prefix      string
	cellar      string // Homebrew's actual Cellar (brew --cellar)
	tapDir      string
	prod        Manifest
	pred        Manifest
	brewEnv     []string
	formulas    map[string]string // purpose -> formula text
	url         map[string]string // kind -> file:// URL
}

// Rehearse runs the isolated install/upgrade rehearsal and writes evidence
// under cfg.Stage/evidence. It returns the summary even when checks fail; the
// error is non-nil only when evidence itself could not be written.
func Rehearse(ctx context.Context, r Runner, cfg RehearsalConfig) (RehearsalSummary, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if err := requireFreshDir(cfg.Repo, cfg.Stage, "staging directory"); err != nil {
		return RehearsalSummary{}, err
	}
	h := &rehearsal{ctx: ctx, r: r, cfg: cfg, evidence: filepath.Join(cfg.Stage, "evidence"), formulas: map[string]string{}, url: map[string]string{}}
	for _, d := range []string{h.evidence, "home", "cache", "logs", "tmp", "artifacts", "formulas", "engines/bin"} {
		p := d
		if d != h.evidence {
			p = filepath.Join(cfg.Stage, d)
		}
		if err := os.MkdirAll(p, 0o755); err != nil {
			return RehearsalSummary{}, err
		}
	}
	log, err := os.Create(filepath.Join(h.evidence, "commands.jsonl"))
	if err != nil {
		return RehearsalSummary{}, err
	}
	h.log = log
	h.summary = RehearsalSummary{Schema: RehearsalSchema, Label: RehearsalLabel, Host: map[string]string{}, Homebrew: map[string]string{}, StartedAt: cfg.Now().UTC().Format(time.RFC3339)}
	h.brewEnv = []string{
		"PATH=" + filepath.Dir(cfg.Brew) + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + filepath.Join(cfg.Stage, "home"),
		"HOMEBREW_CACHE=" + filepath.Join(cfg.Stage, "cache"),
		"HOMEBREW_LOGS=" + filepath.Join(cfg.Stage, "logs"),
		"HOMEBREW_TEMP=" + filepath.Join(cfg.Stage, "tmp"),
		"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1", "HOMEBREW_NO_ENV_HINTS=1",
		"HOMEBREW_NO_INSTALL_CLEANUP=1", "HOMEBREW_NO_GITHUB_API=1", "HOMEBREW_NO_INSTALL_FROM_API=1",
		"LANG=en_US.UTF-8",
	}

	steps := []struct {
		name string
		fn   func() error
	}{
		{"preflight", h.preflight}, {"artifacts", h.artifacts}, {"tap-setup", h.tapSetup},
		{"platform-guards", h.platformGuards}, {"clean-install", h.cleanInstall},
		{"engine-delegation", h.engineDelegation}, {"upgrade", h.upgrade},
		{"checksum-failure", h.checksumFailure}, {"download-failure", h.downloadFailure},
	}
	blocked := ""
	for _, s := range steps {
		res := ScenarioResult{Name: s.name, Required: true, Status: statusUnrun}
		if blocked != "" {
			res.Checks = []Check{{Name: "not run", Status: statusUnrun, Detail: "blocked by " + blocked}}
			h.summary.Scenarios = append(h.summary.Scenarios, res)
			continue
		}
		h.current = &res
		err := s.fn()
		if h.evidenceErr != nil {
			err = errors.Join(err, h.evidenceErr)
			blocked = s.name
		}
		switch {
		case errors.Is(err, errRefused):
			res.Status = statusRefused
			blocked = s.name
		case err != nil:
			res.Status = statusFailed
			res.Checks = append(res.Checks, Check{Name: "scenario", Status: statusFailed, Detail: err.Error()})
			// Later scenarios uninstall and reinstall tf; they must not run
			// when setup failed or an existing installation was found.
			if s.name == "artifacts" || s.name == "tap-setup" || errors.Is(err, errPrecondition) {
				blocked = s.name
			}
		default:
			res.Status = statusPassed
			for _, c := range res.Checks {
				if c.Status != statusPassed {
					res.Status = statusFailed
				}
			}
		}
		h.summary.Scenarios = append(h.summary.Scenarios, res)
	}
	if err := h.log.Close(); err != nil {
		h.evidenceErr = errors.Join(h.evidenceErr, fmt.Errorf("close command log: %w", err))
		h.current.Checks = append(h.current.Checks, Check{Name: "command evidence", Status: statusFailed, Detail: err.Error()})
		// current points to the last executed scenario's local result.
		for i := range h.summary.Scenarios {
			if h.summary.Scenarios[i].Name == h.current.Name {
				h.summary.Scenarios[i].Status = statusFailed
				h.summary.Scenarios[i].Checks = h.current.Checks
			}
		}
	}
	h.summary.Status = SummarizeStatus(h.summary.Scenarios)
	h.summary.FinishedAt = cfg.Now().UTC().Format(time.RFC3339)
	return h.summary, errors.Join(h.evidenceErr, h.writeSummary())
}

var errRefused = errors.New("refused")

// errPrecondition marks a scenario precondition failure that makes every
// later, mutating scenario unsafe to run.
var errPrecondition = errors.New("precondition failed")

func (h *rehearsal) check(name string, ok bool, detail string, args ...any) bool {
	status := statusPassed
	if !ok {
		status = statusFailed
	}
	h.current.Checks = append(h.current.Checks, Check{Name: name, Status: status, Detail: fmt.Sprintf(detail, args...)})
	return ok
}

func (h *rehearsal) refuse(name, detail string, args ...any) error {
	h.current.Checks = append(h.current.Checks, Check{Name: name, Status: statusRefused, Detail: fmt.Sprintf(detail, args...)})
	return errRefused
}

// run executes a command, records it and its output, and returns the result.
func (h *rehearsal) run(name string, args []string, env []string) Result {
	h.seq++
	started := h.cfg.Now().UTC()
	res := h.r.Run(h.ctx, Command{Name: name, Args: args, Env: env})
	base := fmt.Sprintf("%03d-%s", h.seq, h.current.Name)
	stdoutErr := os.WriteFile(filepath.Join(h.evidence, base+".stdout"), res.Stdout, 0o644)
	stderrErr := os.WriteFile(filepath.Join(h.evidence, base+".stderr"), res.Stderr, 0o644)
	rec := CommandRecord{Seq: h.seq, Scenario: h.current.Name, Argv: append([]string{name}, args...), EnvOverlay: envOverlay(env, h.brewEnv), ExitCode: res.ExitCode,
		StdoutFile: base + ".stdout", StderrFile: base + ".stderr", Started: started.Format(time.RFC3339), Finished: h.cfg.Now().UTC().Format(time.RFC3339)}
	if res.Err != nil {
		rec.StartError = res.Err.Error()
	}
	b, marshalErr := json.Marshal(rec)
	_, logErr := h.log.Write(append(b, '\n'))
	if err := errors.Join(stdoutErr, stderrErr, marshalErr, logErr); err != nil {
		err = fmt.Errorf("record command %d evidence: %w", h.seq, err)
		h.evidenceErr = errors.Join(h.evidenceErr, err)
		h.check("command evidence", false, "%v", err)
		res.Err = errors.Join(res.Err, err)
	}
	return res
}

func envOverlay(env, brewEnv []string) []string {
	if env == nil {
		return nil
	}
	common := map[string]bool{}
	for _, kv := range brewEnv {
		common[kv] = true
	}
	var out []string
	for _, kv := range env {
		if !common[kv] {
			out = append(out, kv)
		}
	}
	return out
}

func (h *rehearsal) brew(args ...string) Result { return h.run(h.cfg.Brew, args, h.brewEnv) }

func trim(b []byte) string { return strings.TrimSpace(string(b)) }

func (h *rehearsal) preflight() error {
	ver := h.run("sw_vers", []string{"-productVersion"}, nil)
	build := h.run("sw_vers", []string{"-buildVersion"}, nil)
	arch := h.run("uname", []string{"-m"}, nil)
	h.summary.Host["macos_version"] = trim(ver.Stdout)
	h.summary.Host["macos_build"] = trim(build.Stdout)
	h.summary.Host["arch"] = trim(arch.Stdout)
	if !ver.OK() || !arch.OK() {
		return h.refuse("host", "could not identify host: sw_vers exit %d, uname exit %d (unsupported host)", ver.ExitCode, arch.ExitCode)
	}
	have, err := ParseMacOSVersion(trim(ver.Stdout))
	floor, _ := ParseMacOSVersion(SupportedMinMacOS)
	if err != nil || have.Compare(floor) < 0 || trim(arch.Stdout) != "arm64" {
		return h.refuse("host", "host macOS %s on %s is outside the supported target (macOS %s+ arm64); the production guard is not relaxed", trim(ver.Stdout), trim(arch.Stdout), SupportedMinMacOS)
	}
	h.check("host", true, "macOS %s (%s) arm64", trim(ver.Stdout), trim(build.Stdout))

	for _, std := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew", "/home/linuxbrew/.linuxbrew/bin/brew"} {
		if filepath.Clean(h.cfg.Brew) == std {
			return h.refuse("homebrew-isolation", "%s is a standard Homebrew installation; the rehearsal never modifies the user's Homebrew", std)
		}
	}
	prefix := h.brew("--prefix")
	repo := h.brew("--repository")
	cellar := h.brew("--cellar")
	version := h.brew("--version")
	h.prefix = trim(prefix.Stdout)
	h.cellar = trim(cellar.Stdout)
	h.summary.Homebrew["brew"] = h.cfg.Brew
	h.summary.Homebrew["prefix"] = h.prefix
	h.summary.Homebrew["repository"] = trim(repo.Stdout)
	h.summary.Homebrew["cellar"] = h.cellar
	h.summary.Homebrew["version"] = strings.SplitN(trim(version.Stdout), "\n", 2)[0]
	if !prefix.OK() || !repo.OK() || !cellar.OK() || !version.OK() {
		return h.refuse("homebrew-isolation", "isolated brew at %s is not usable (exit %d)", h.cfg.Brew, prefix.ExitCode)
	}
	// Validate lexical and resolved locations: Homebrew writes through any
	// symlinked prefix, Cellar or link directory, so each must resolve to a
	// dedicated directory inside the repository and outside the staging area.
	paths := []string{h.prefix, trim(repo.Stdout), h.cellar}
	for _, d := range prefixWriteDirs {
		paths = append(paths, filepath.Join(h.prefix, d))
	}
	realStage, stageErr := ResolvePath(h.cfg.Stage)
	for _, p := range paths {
		inside, resolved := ResolvedInside(h.cfg.Repo, p)
		if !filepath.IsAbs(p) || !InsideDir(h.cfg.Repo, p) || InsideDir(h.cfg.Stage, p) ||
			!inside || stageErr != nil || InsideDir(realStage, resolved) {
			return h.refuse("homebrew-isolation", "Homebrew path %s (resolved %q) must be a dedicated directory inside the repository %s (unsafe destination)", p, resolved, h.cfg.Repo)
		}
	}
	h.check("homebrew-cellar", true, "Cellar %s resolves inside the repository", h.cellar)
	h.check("homebrew-isolation", true, "isolated prefix %s (Homebrew %s)", h.prefix, h.summary.Homebrew["version"])
	return nil
}

// prefixWriteDirs are prefix subdirectories Homebrew may create or link into.
var prefixWriteDirs = []string{
	"bin", "sbin", "opt", "Cellar", "Caskroom", "etc", "include", "lib", "share", "var",
	"Frameworks", filepath.Join("Library", "Taps"),
}

func (h *rehearsal) loadArtifact(in ArtifactInput, kind Kind) (Manifest, ArtifactRecord, []byte, error) {
	raw, err := os.ReadFile(in.Manifest)
	if err != nil {
		return Manifest{}, ArtifactRecord{}, nil, err
	}
	m, err := ParseManifest(raw)
	if err != nil {
		return Manifest{}, ArtifactRecord{}, nil, err
	}
	if m.Identity.Kind != kind {
		return Manifest{}, ArtifactRecord{}, nil, fmt.Errorf("%s manifest has kind %s", in.Manifest, m.Identity.Kind)
	}
	archive, err := os.ReadFile(in.Archive)
	if err != nil {
		return Manifest{}, ArtifactRecord{}, nil, err
	}
	if SHA256Hex(archive) != m.Archive.SHA256 {
		return Manifest{}, ArtifactRecord{}, nil, fmt.Errorf("archive %s digest %s differs from manifest %s", in.Archive, SHA256Hex(archive), m.Archive.SHA256)
	}
	rec := ArtifactRecord{Kind: kind, Version: m.Identity.Version, Revision: m.Source.Revision, ManifestSHA256: SHA256Hex(raw), ArchiveSHA256: m.Archive.SHA256, BinarySHA256: m.Binary.SHA256}
	return m, rec, archive, nil
}

func (h *rehearsal) artifacts() error {
	var recs []ArtifactRecord
	for _, a := range []struct {
		in   ArtifactInput
		kind Kind
		dst  *Manifest
	}{{h.cfg.Production, KindProduction, &h.prod}, {h.cfg.Predecessor, KindPredecessor, &h.pred}} {
		m, rec, archive, err := h.loadArtifact(a.in, a.kind)
		if err != nil {
			return err
		}
		*a.dst = m
		dst := filepath.Join(h.cfg.Stage, "artifacts", m.Identity.Archive)
		if err := os.WriteFile(dst, archive, 0o644); err != nil {
			return err
		}
		h.url[string(a.kind)] = "file://" + dst
		recs = append(recs, rec)
		h.check("artifact-"+string(a.kind), true, "%s %s archive %s binary %s from %s", m.Identity.Kind, m.Identity.Version, m.Archive.SHA256, m.Binary.SHA256, m.Source.Revision)
	}
	h.summary.Artifacts = recs
	// Resolve the formula source independently of the binary's pinned build.
	revision := h.run("git", []string{"-C", h.cfg.Repo, "rev-parse", "--verify", "HEAD^{commit}"}, nil)
	if !revision.OK() || !hexCommit.MatchString(trim(revision.Stdout)) {
		return errors.New("cannot identify formula source revision")
	}
	rev := trim(revision.Stdout)
	clean := h.run("git", []string{"-C", h.cfg.Repo, "status", "--porcelain", "--", "internal/release/formula.go", "packaging/homebrew"}, nil)
	template := h.run("git", []string{"-C", h.cfg.Repo, "show", rev + ":packaging/homebrew/tf.rb.tmpl"}, nil)
	if !clean.OK() || len(clean.Stdout) != 0 || !template.OK() || string(template.Stdout) != homebrew.FormulaTemplate {
		return errors.New("formula source must be committed and match the executing template")
	}
	h.summary.FormulaSourceRev = rev
	if h.prod.Identity.Version == h.pred.Identity.Version || h.prod.Archive.SHA256 == h.pred.Archive.SHA256 {
		return errors.New("predecessor must have a distinct version and archive")
	}
	h.check("distinct-predecessor", true, "synthetic predecessor %s (%s) precedes %s; it is not an official release", h.pred.Identity.Version, h.pred.Archive.SHA256, h.prod.Identity.Version)

	digest := func(in ArtifactInput) string { b, _ := os.ReadFile(in.Manifest); return SHA256Hex(b) }
	prod, err := RenderFormula(h.prod, digest(h.cfg.Production), VariantRehearsal, h.url[string(KindProduction)])
	if err != nil {
		return err
	}
	pred, err := RenderFormula(h.pred, digest(h.cfg.Predecessor), VariantRehearsal, h.url[string(KindPredecessor)])
	if err != nil {
		return err
	}
	wrongSum := SHA256Hex([]byte("deliberately wrong checksum for the rehearsal"))
	badSum := strings.Replace(prod, `sha256 "`+h.prod.Archive.SHA256+`"`, `sha256 "`+wrongSum+`"`, 1)
	if VerifyFormula(badSum, h.prod, VariantRehearsal) == nil {
		return errors.New("checksum-failure formula unexpectedly matches the manifest")
	}
	missingURL := "file://" + filepath.Join(h.cfg.Stage, "artifacts", "absent", h.prod.Identity.Archive)
	missing, err := RenderFormula(h.prod, digest(h.cfg.Production), VariantRehearsal, missingURL)
	if err != nil {
		return err
	}
	for purpose, text := range map[string]string{"production-rehearsal": prod, "predecessor-rehearsal": pred, "checksum-failure": badSum, "download-failure": missing} {
		h.formulas[purpose] = text
		p := filepath.Join(h.cfg.Stage, "formulas", purpose+".rb")
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
		version := FormulaFields(text)["version"][0]
		h.summary.Formulas = append(h.summary.Formulas, FormulaRecord{Name: "tf", Purpose: purpose, Version: version, Path: p, SHA256: SHA256Hex([]byte(text))})
	}
	sort.Slice(h.summary.Formulas, func(i, j int) bool { return h.summary.Formulas[i].Purpose < h.summary.Formulas[j].Purpose })
	h.check("formulas", true, "rendered %d rehearsal formulas from the manifests", len(h.formulas))
	return nil
}

func (h *rehearsal) tapSetup() error {
	res := h.brew("tap-new", "--no-git", rehearsalTap)
	if !res.OK() {
		return fmt.Errorf("brew tap-new failed (exit %d)", res.ExitCode)
	}
	repo := h.brew("--repository", rehearsalTap)
	h.tapDir = trim(repo.Stdout)
	inside, _ := ResolvedInside(h.summary.Homebrew["repository"], h.tapDir)
	if !repo.OK() || !InsideDir(h.summary.Homebrew["repository"], h.tapDir) || !inside {
		return fmt.Errorf("tap directory %q is not inside the isolated Homebrew repository", h.tapDir)
	}
	h.check("tap", true, "local tap %s at %s", rehearsalTap, h.tapDir)
	return nil
}

func (h *rehearsal) useFormula(purpose string) error {
	dir := filepath.Join(h.tapDir, "Formula")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "tf.rb"), []byte(h.formulas[purpose]), 0o644)
}

func (h *rehearsal) platformGuards() error {
	if err := h.useFormula("production-rehearsal"); err != nil {
		return err
	}
	res := h.brew("info", "--json=v2", rehearsalTF)
	if !h.check("brew-info", res.OK(), "brew info exit %d", res.ExitCode) {
		return nil
	}
	var info struct {
		Formulae []struct {
			Versions     struct{ Stable string } `json:"versions"`
			License      string                  `json:"license"`
			Requirements []struct {
				Name    string `json:"name"`
				Version any    `json:"version"`
			} `json:"requirements"`
		} `json:"formulae"`
	}
	if err := json.Unmarshal(res.Stdout, &info); err != nil || len(info.Formulae) != 1 {
		h.check("brew-info-json", false, "unparseable brew info output: %v", err)
		return nil
	}
	f := info.Formulae[0]
	reqs := map[string]string{}
	for _, r := range f.Requirements {
		reqs[r.Name] = fmt.Sprint(r.Version)
	}
	h.check("formula-version", f.Versions.Stable == h.prod.Identity.Version, "stable version %q", f.Versions.Stable)
	h.check("formula-license", f.License == ProjectLicenseSPDX, "license %q", f.License)
	h.check("arch-guard", reqs["arch"] == "arm64", "arch requirement %q", reqs["arch"])
	h.check("macos-guard", reqs["macos"] == strings.TrimSuffix(SupportedMinMacOS, ".0"), "macOS requirement >= %q", reqs["macos"])
	_, maxOK := reqs["maximum_macos"]
	h.check("no-maximum", !maxOK, "no maximum macOS requirement")
	return nil
}

// verifyInstalled inspects the installed keg after an install or upgrade.
func (h *rehearsal) verifyInstalled(m Manifest) string {
	list := h.brew("list", "--versions", "tf")
	h.check("installed-version", list.OK() && hasVersion(trim(list.Stdout), m.Identity.Version), "brew list --versions tf: %q", trim(list.Stdout))
	link := filepath.Join(h.prefix, "bin", "tf")
	resolved, err := filepath.EvalSymlinks(link)
	keg := filepath.Join(h.cellar, "tf", m.Identity.Version)
	kegResolved, _ := filepath.EvalSymlinks(keg)
	h.check("selected-executable", err == nil && kegResolved != "" && InsideDir(kegResolved, resolved), "%s -> %s (expected inside %s)", link, resolved, keg)
	opt, optErr := filepath.EvalSymlinks(filepath.Join(h.prefix, "opt", "tf"))
	h.check("opt-link", optErr == nil && opt == kegResolved, "opt/tf -> %s", opt)
	h.compareFile("binary-identity", resolved, m.Binary.SHA256)
	h.compareFile("license-identity", filepath.Join(keg, "LICENSE"), ProjectLicenseSHA256)
	h.compareFile("inventory-identity", filepath.Join(keg, "share", "doc", "tf", "third_party", "inventory.json"), m.Licensing.InventorySHA256)
	for _, e := range m.Archive.Entries {
		rel := strings.TrimPrefix(e.Path, m.Identity.TopLevelDir+"/")
		if strings.HasPrefix(rel, "third_party/") && !e.Dir {
			h.compareFile("notice "+rel, filepath.Join(keg, "share", "doc", "tf", rel), e.SHA256)
		}
	}
	_, markerErr := os.Stat(filepath.Join(keg, "share", "doc", "tf", PredecessorMarker))
	h.check("predecessor-marker", (markerErr == nil) == (m.Identity.Kind == KindPredecessor), "marker present=%t for %s", markerErr == nil, m.Identity.Kind)
	sig := h.run("codesign", []string{"--verify", "--strict", "--verbose=2", resolved}, nil)
	h.check("installed-signature", sig.OK(), "codesign --verify exit %d: %s", sig.ExitCode, trim(sig.Stderr))
	return resolved
}

func hasVersion(listOutput, version string) bool {
	f := strings.Fields(listOutput)
	if len(f) < 2 || f[0] != "tf" {
		return false
	}
	for _, v := range f[1:] {
		if v == version {
			return true
		}
	}
	return false
}

func (h *rehearsal) compareFile(name, path, want string) {
	b, err := os.ReadFile(path)
	got := ""
	if err == nil {
		got = SHA256Hex(b)
	}
	h.check(name, err == nil && got == want, "%s sha256 %s (want %s)", path, got, want)
}

func (h *rehearsal) cleanInstall() error {
	installed := h.brew("list", "--versions", "tf")
	_, statErr := os.Lstat(filepath.Join(h.cellar, "tf"))
	empty := installed.Err == nil && (installed.ExitCode == 0 || installed.ExitCode == 1) && trim(installed.Stdout) == "" && trim(installed.Stderr) == "" && os.IsNotExist(statErr)
	if !h.check("initial-installation-empty", empty, "brew list exit %d, versions %q; Cellar/tf: %v", installed.ExitCode, trim(installed.Stdout), statErr) {
		return fmt.Errorf("%w: clean install requires no existing tf installation", errPrecondition)
	}
	if err := h.useFormula("production-rehearsal"); err != nil {
		return err
	}
	res := h.brew("install", "--formula", rehearsalTF)
	if !h.check("brew-install", res.OK(), "brew install exit %d", res.ExitCode) {
		return nil
	}
	h.summary.InstalledExecutable = h.verifyInstalled(h.prod)
	test := h.brew("test", rehearsalTF)
	h.check("brew-test", test.OK(), "brew test (formula fake-engine delegation) exit %d", test.ExitCode)
	return nil
}

const fakeEngine = `#!/bin/sh
echo "fake-$(basename "$0") args: $*"
if [ -n "$FAKE_ENGINE_EXIT" ]; then exit "$FAKE_ENGINE_EXIT"; fi
exit 0
`

func (h *rehearsal) engineDelegation() error {
	tf := h.summary.InstalledExecutable
	if tf == "" {
		return errors.New("no installed executable from clean-install")
	}
	bin := filepath.Join(h.cfg.Stage, "engines", "bin")
	for _, name := range []string{"terraform", "fake-tofu"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(fakeEngine), 0o755); err != nil {
			return err
		}
	}
	base := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + filepath.Join(h.cfg.Stage, "home"), "TERM=dumb"}
	cases := []struct {
		name     string
		args     []string
		env      []string
		exit     int
		stdout   string
		stderrRe string
	}{
		{"default-engine", []string{"version"}, nil, 0, "fake-terraform args: version", ""},
		{"native-version-flags", []string{"version", "-json"}, nil, 0, "fake-terraform args: version -json", ""},
		{"tf-engine-env", []string{"version"}, []string{"TF_ENGINE=fake-tofu"}, 0, "fake-fake-tofu args: version", ""},
		{"leading-engine-option", []string{"--engine=fake-tofu", "version"}, nil, 0, "fake-fake-tofu args: version", ""},
		{"missing-engine", []string{"version"}, []string{"TF_ENGINE=" + missingEngine}, 1, "", `find engine "` + missingEngine + `".*executable file not found`},
		{"engine-exit-code", []string{"fmt", "-check"}, []string{"FAKE_ENGINE_EXIT=3"}, 3, "fake-terraform args: fmt -check", ""},
	}
	for _, c := range cases {
		env := append(append([]string(nil), base...), c.env...)
		res := h.run(tf, c.args, env)
		ok := res.Err == nil && res.ExitCode == c.exit && trim(res.Stdout) == c.stdout
		if c.stderrRe != "" {
			ok = ok && regexp.MustCompile(c.stderrRe).Match(res.Stderr)
		}
		h.check(c.name, ok, "exit %d (want %d), stdout %q, stderr %q", res.ExitCode, c.exit, trim(res.Stdout), trim(res.Stderr))
	}
	return nil
}

func (h *rehearsal) uninstall() {
	res := h.brew("uninstall", "--formula", "--force", "tf")
	h.check("uninstall", res.OK(), "brew uninstall exit %d", res.ExitCode)
	list := h.brew("list", "--versions", "tf")
	h.check("not-installed", trim(list.Stdout) == "", "brew list --versions tf after uninstall: %q", trim(list.Stdout))
}

func (h *rehearsal) upgrade() error {
	h.uninstall()
	if err := h.useFormula("predecessor-rehearsal"); err != nil {
		return err
	}
	res := h.brew("install", "--formula", rehearsalTF)
	if !h.check("install-predecessor", res.OK(), "brew install synthetic predecessor %s exit %d", h.pred.Identity.Version, res.ExitCode) {
		return nil
	}
	h.verifyInstalled(h.pred)
	if err := h.useFormula("production-rehearsal"); err != nil {
		return err
	}
	res = h.brew("upgrade", "--formula", rehearsalTF)
	if !h.check("brew-upgrade", res.OK(), "brew upgrade %s -> %s exit %d", h.pred.Identity.Version, h.prod.Identity.Version, res.ExitCode) {
		return nil
	}
	h.verifyInstalled(h.prod)
	return nil
}

var checksumMismatch = regexp.MustCompile(`(?i)sha-?256 mismatch|checksum mismatch|different checksum`)

func (h *rehearsal) expectFailure(purpose string, pattern *regexp.Regexp) error {
	h.uninstall()
	if err := h.useFormula(purpose); err != nil {
		return err
	}
	res := h.brew("install", "--formula", rehearsalTF)
	out := append(append([]byte(nil), res.Stdout...), res.Stderr...)
	h.check("install-rejected", res.Err == nil && res.ExitCode != 0, "brew install exit %d", res.ExitCode)
	h.check("failure-reason", pattern.Match(out), "output matches %s", pattern)
	list := h.brew("list", "--versions", "tf")
	h.check("nothing-installed", trim(list.Stdout) == "", "brew list --versions tf: %q", trim(list.Stdout))
	return h.useFormula("production-rehearsal")
}

func (h *rehearsal) checksumFailure() error {
	return h.expectFailure("checksum-failure", checksumMismatch)
}

func (h *rehearsal) downloadFailure() error {
	return h.expectFailure("download-failure", regexp.MustCompile(`(?i)fail(ed)? to download|no such file|couldn't (open|read) file|download failed`))
}

func (h *rehearsal) writeSummary() error {
	b, err := json.MarshalIndent(h.summary, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(h.evidence, "summary.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(h.evidence, "summary.md"), []byte(RenderRehearsalSummary(h.summary)), 0o644)
}

// RenderRehearsalSummary renders the human-readable evidence index.
func RenderRehearsalSummary(s RehearsalSummary) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Homebrew rehearsal: %s\n\n%s\n\n", strings.ToUpper(s.Status), s.Label)
	if !s.Passed() {
		b.WriteString("**This run is not a successful proof.** Failed, refused or unexecuted checks keep the candidate incomplete.\n\n")
	}
	keys := func(m map[string]string) []string {
		var k []string
		for key := range m {
			k = append(k, key)
		}
		sort.Strings(k)
		return k
	}
	b.WriteString("## Environment\n\n")
	for _, k := range keys(s.Host) {
		fmt.Fprintf(&b, "- host %s: %s\n", k, s.Host[k])
	}
	for _, k := range keys(s.Homebrew) {
		fmt.Fprintf(&b, "- homebrew %s: %s\n", k, s.Homebrew[k])
	}
	fmt.Fprintf(&b, "- formula source revision: %s\n- installed executable: %s\n\n## Artifacts\n\n", s.FormulaSourceRev, s.InstalledExecutable)
	for _, a := range s.Artifacts {
		fmt.Fprintf(&b, "- %s %s: archive `%s`, binary `%s`, manifest `%s`, revision `%s`\n", a.Kind, a.Version, a.ArchiveSHA256, a.BinarySHA256, a.ManifestSHA256, a.Revision)
	}
	b.WriteString("\n## Formulas\n\n")
	for _, f := range s.Formulas {
		fmt.Fprintf(&b, "- %s (%s): `%s`\n", f.Purpose, f.Version, f.SHA256)
	}
	b.WriteString("\n## Scenarios\n\n| Scenario | Status | Check | Result | Detail |\n|---|---|---|---|---|\n")
	for _, sc := range s.Scenarios {
		for _, c := range sc.Checks {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", sc.Name, sc.Status, c.Name, c.Status, strings.ReplaceAll(c.Detail, "|", "\\|"))
		}
	}
	b.WriteString("\nEvery command, its exit code and output files are listed in `commands.jsonl`.\n")
	return b.String()
}
