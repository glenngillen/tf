// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BuildFlags returns the fixed release build flags. The version and source
// revision are stamped into the binary so `tf --tf-version` reports the same
// identity as the release artifact.
func BuildFlags(version, revision string) []string {
	return []string{"-trimpath", "-buildvcs=false", fmt.Sprintf("-ldflags=-s -w -buildid= -X tf/internal/cli.version=%s -X tf/internal/cli.commit=%s", version, revision)}
}

// PackageOptions configures one nonpublishing package run.
type PackageOptions struct {
	Kind        Kind
	Revision    string
	Repo        string // repository root (absolute)
	GoBin       string
	OutDir      string // must be inside Repo and absent or empty
	WorkDir     string // must be inside Repo and absent or empty
	ModuleProxy string // GOPROXY for the worktree-local module cache
	BaseEnv     []string
	Now         func() time.Time
	// ReadBuildInfo reads embedded module information; tests stub it.
	ReadBuildInfo func(path string) (*debug.BuildInfo, error)
}

// PackageResult is the outcome of a successful run.
type PackageResult struct {
	Manifest     Manifest
	ArchivePath  string
	ManifestPath string
}

// InsideDir reports whether path is dir or below it after cleaning.
func InsideDir(dir, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ResolvePath resolves symlinks in the longest existing prefix of path and
// appends the remaining, not yet existing, components. The result is where a
// write to path would actually land.
func ResolvePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("path %q is not absolute", path)
	}
	existing, tail := filepath.Clean(path), ""
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		tail = filepath.Join(filepath.Base(existing), tail)
		existing = parent
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, tail), nil
}

// ResolvedInside reports whether path, after resolving symlinks in it and its
// existing ancestors, lies inside root's resolved location. It also returns
// the resolved path.
func ResolvedInside(root, path string) (bool, string) {
	r, err := ResolvePath(root)
	if err != nil {
		return false, ""
	}
	p, err := ResolvePath(path)
	if err != nil {
		return false, ""
	}
	return InsideDir(r, p), p
}

func requireFreshDir(repo, dir, what string) error {
	if !filepath.IsAbs(dir) || !InsideDir(repo, dir) || filepath.Clean(dir) == filepath.Clean(repo) {
		return fmt.Errorf("%s %q must be an absolute path inside the repository %s", what, dir, repo)
	}
	check := func() error {
		realRepo, err := ResolvePath(repo)
		if err != nil {
			return fmt.Errorf("resolve repository %s: %w", repo, err)
		}
		inside, resolved := ResolvedInside(repo, dir)
		if !inside || resolved == realRepo {
			return fmt.Errorf("%s %s resolves outside the repository %s (to %q); refusing symlink escape", what, dir, realRepo, resolved)
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s %s is a symlink; it resolves outside the repository or hides the real destination", what, dir)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s %s is not empty; refusing to overwrite existing artifacts", what, dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Re-validate after creation in case an ancestor changed meanwhile.
	return check()
}

// ParseGoMod extracts the go and toolchain directives.
func ParseGoMod(b []byte) (goDirective, toolchain string) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && f[0] == "go" {
			goDirective = f[1]
		}
		if len(f) == 2 && f[0] == "toolchain" {
			toolchain = f[1]
		}
	}
	return goDirective, toolchain
}

// CheckToolchain verifies the actual toolchain satisfies go.mod.
func CheckToolchain(actual, goDirective, toolchain string) error {
	have, err := ParseGoVersion(actual)
	if err != nil {
		return err
	}
	if goDirective == "" {
		return errors.New("go.mod has no go directive")
	}
	need, err := ParseGoVersion(goDirective)
	if err != nil {
		return err
	}
	if have.Compare(need) < 0 {
		return fmt.Errorf("toolchain %s does not satisfy go.mod go %s", actual, goDirective)
	}
	if toolchain != "" {
		min, err := ParseGoVersion(toolchain)
		if err != nil {
			return err
		}
		if have.Compare(min) < 0 {
			return fmt.Errorf("toolchain %s is older than go.mod toolchain %s", actual, toolchain)
		}
	}
	return nil
}

// Package builds, signs-checks, archives and verifies one artifact. It never
// uploads, tags, pushes or contacts a provider.
func Package(ctx context.Context, r Runner, o PackageOptions) (PackageResult, error) {
	id, err := IdentityFor(o.Kind)
	if err != nil {
		return PackageResult{}, err
	}
	if !hexCommit.MatchString(o.Revision) {
		return PackageResult{}, fmt.Errorf("revision %q must be a full 40-character commit hash", o.Revision)
	}
	if o.ReadBuildInfo == nil {
		o.ReadBuildInfo = buildinfo.ReadFile
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	for _, d := range []struct{ dir, what string }{{o.OutDir, "output directory"}, {o.WorkDir, "work directory"}} {
		if err := requireFreshDir(o.Repo, d.dir, d.what); err != nil {
			return PackageResult{}, err
		}
	}
	var checks []Check
	pass := func(name, detail string) {
		checks = append(checks, Check{Name: name, Status: "passed", Detail: detail})
	}
	git := func(args ...string) Result {
		return r.Run(ctx, Command{Name: "git", Args: append([]string{"-C", o.Repo}, args...), Env: o.BaseEnv})
	}

	// Source identity.
	res := git("rev-parse", "--verify", o.Revision+"^{commit}")
	if !res.OK() || strings.TrimSpace(string(res.Stdout)) != o.Revision {
		return PackageResult{}, fmt.Errorf("revision %s is not a commit in this repository: %s", o.Revision, res.Stderr)
	}
	res = git("status", "--porcelain", "--untracked-files=no")
	if !res.OK() {
		return PackageResult{}, fmt.Errorf("git status failed: %s", res.Stderr)
	}
	if s := strings.TrimSpace(string(res.Stdout)); s != "" {
		return PackageResult{}, fmt.Errorf("refusing dirty source inputs; tracked changes:\n%s", s)
	}
	res = git("show", "-s", "--format=%ct", o.Revision)
	secs, err := strconv.ParseInt(strings.TrimSpace(string(res.Stdout)), 10, 64)
	if !res.OK() || err != nil {
		return PackageResult{}, fmt.Errorf("read commit time: %s %v", res.Stderr, err)
	}
	commitTime := time.Unix(secs, 0).UTC()
	res = git("archive", "--format=tar", o.Revision)
	if !res.OK() {
		return PackageResult{}, fmt.Errorf("git archive failed: %s", res.Stderr)
	}
	src := filepath.Join(o.WorkDir, "src")
	if err := extractGitArchive(res.Stdout, src); err != nil {
		return PackageResult{}, err
	}
	pass("source-export", "git archive of "+o.Revision+"; tracked tree clean")

	// Toolchain.
	goMod, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		return PackageResult{}, fmt.Errorf("source has no go.mod: %w", err)
	}
	goDirective, toolchainDirective := ParseGoMod(goMod)
	env := MergeEnv(o.BaseEnv, append(BuildEnv(),
		"GOCACHE="+filepath.Join(o.WorkDir, "gocache"),
		"GOMODCACHE="+filepath.Join(o.WorkDir, "gomodcache"),
		"GOPROXY="+o.ModuleProxy, "GOSUMDB=off", "GOENV=off")...)
	res = r.Run(ctx, Command{Name: o.GoBin, Args: []string{"env", "GOVERSION", "GOROOT"}, Dir: src, Env: env})
	lines := strings.Split(strings.TrimSpace(string(res.Stdout)), "\n")
	if !res.OK() || len(lines) != 2 {
		return PackageResult{}, fmt.Errorf("go env failed: %s %v", res.Stderr, res.Err)
	}
	goVersion, goroot := strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1])
	if err := CheckToolchain(goVersion, goDirective, toolchainDirective); err != nil {
		return PackageResult{}, err
	}
	pass("toolchain", fmt.Sprintf("%s satisfies go.mod go %s", goVersion, goDirective))

	// Licensing material at the pinned revision.
	license, err := os.ReadFile(filepath.Join(src, "LICENSE"))
	if err != nil || SHA256Hex(license) != ProjectLicenseSHA256 {
		return PackageResult{}, fmt.Errorf("source LICENSE is missing or is not the complete GPL-3.0 text (want sha256 %s)", ProjectLicenseSHA256)
	}
	invBytes, err := os.ReadFile(filepath.Join(src, "third_party", "inventory.json"))
	if err != nil {
		return PackageResult{}, fmt.Errorf("missing notices: third_party/inventory.json: %w", err)
	}
	inv, err := ParseInventory(invBytes)
	if err != nil {
		return PackageResult{}, err
	}
	if p := FileProblems(os.DirFS(filepath.Join(src, "third_party")), inv); len(p) > 0 {
		return PackageResult{}, fmt.Errorf("missing or inconsistent notices:\n%s", strings.Join(p, "\n"))
	}
	if tc, _ := inv.Toolchain(); tc.Version != goVersion {
		return PackageResult{}, fmt.Errorf("inventory records toolchain %s but the build would use %s; licensing material must match the toolchain", tc.Version, goVersion)
	}
	pass("licensing-source", fmt.Sprintf("LICENSE sha256 %s; %d inventory components verified", ProjectLicenseSHA256, len(inv.Components)))

	// Build.
	binPath := filepath.Join(o.WorkDir, "build", "tf")
	buildArgs := append(append([]string{"build"}, BuildFlags(id.Version, o.Revision)...), "-o", binPath, "./cmd/tf")
	res = r.Run(ctx, Command{Name: o.GoBin, Args: buildArgs, Dir: src, Env: env})
	_ = os.WriteFile(filepath.Join(o.WorkDir, "build-output.txt"), append(res.Stdout, res.Stderr...), 0o644)
	if !res.OK() {
		return PackageResult{}, fmt.Errorf("build failed (exit %d): %s %v", res.ExitCode, res.Stderr, res.Err)
	}
	bin, err := os.ReadFile(binPath)
	if err != nil {
		return PackageResult{}, fmt.Errorf("build produced no binary: %w", err)
	}
	pass("build", strings.Join(append([]string{o.GoBin}, buildArgs...), " "))

	machoInfo, err := InspectMachOBytes(bin)
	if err != nil {
		return PackageResult{}, err
	}
	if err := CheckMachO(machoInfo, id.MinMacOS); err != nil {
		return PackageResult{}, err
	}
	pass("macho", fmt.Sprintf("thin %s %s; binary minimum macOS %s (%s); supported floor %s enforced by formula", machoInfo.CPU, machoInfo.FileType, machoInfo.MinOS, machoInfo.LoadCmd, id.MinMacOS))

	bi, err := o.ReadBuildInfo(binPath)
	if err != nil {
		return PackageResult{}, fmt.Errorf("read build info: %w", err)
	}
	if bi.GoVersion != goVersion {
		return PackageResult{}, fmt.Errorf("binary reports %s, expected %s", bi.GoVersion, goVersion)
	}
	if p := CoverageProblems(bi, inv); len(p) > 0 {
		return PackageResult{}, fmt.Errorf("licensing material does not cover the linked code:\n%s", strings.Join(p, "\n"))
	}
	pass("licensing-coverage", fmt.Sprintf("%d linked modules plus toolchain %s match the inventory", len(bi.Deps), bi.GoVersion))

	// Signature.
	verifyArgs := []string{"--verify", "--strict", "--verbose=2", binPath}
	vres := r.Run(ctx, Command{Name: "codesign", Args: verifyArgs, Env: o.BaseEnv})
	if !vres.OK() {
		return PackageResult{}, fmt.Errorf("invalid signature (exit %d): %s %v", vres.ExitCode, vres.Stderr, vres.Err)
	}
	dres := r.Run(ctx, Command{Name: "codesign", Args: []string{"-dv", "--verbose=4", binPath}, Env: o.BaseEnv})
	sig := ParseCodesignDisplay(string(dres.Stderr) + string(dres.Stdout))
	if !dres.OK() {
		return PackageResult{}, fmt.Errorf("codesign -dv failed (exit %d): %s", dres.ExitCode, dres.Stderr)
	}
	if err := CheckAdhoc(sig); err != nil {
		return PackageResult{}, err
	}
	pass("signature", fmt.Sprintf("codesign --verify passed; Signature=%s; linker-signed=%t; not notarized", sig.Signature, sig.LinkerSigned))

	// Assemble.
	top := id.TopLevelDir
	files := []FileEntry{
		{Path: top + "/tf", Mode: 0o755, Data: bin},
		{Path: top + "/LICENSE", Mode: 0o644, Data: license},
	}
	tpFiles := []string{"inventory.json", "NOTICES.md"}
	for _, c := range inv.Components {
		for _, f := range c.Files {
			tpFiles = append(tpFiles, f.Path)
		}
	}
	for _, p := range tpFiles {
		b, err := os.ReadFile(filepath.Join(src, "third_party", filepath.FromSlash(p)))
		if err != nil {
			return PackageResult{}, fmt.Errorf("missing notices: %w", err)
		}
		files = append(files, FileEntry{Path: top + "/third_party/" + p, Mode: 0o644, Data: b})
	}
	m := Manifest{
		Schema: ManifestSchema, Identity: id,
		Source:    SourceInfo{Repository: SourceRepository, Revision: o.Revision, CommitTime: commitTime.Format(time.RFC3339), TrackedTreeClean: true, Export: "git archive --format=tar " + o.Revision},
		Toolchain: ToolchainInfo{GoBinary: o.GoBin, GoVersion: goVersion, GoRoot: goroot, GoModGo: goDirective, GoModToolchain: toolchainDirective},
		Build: BuildRecord{
			Command:          append([]string{"go"}, buildArgs[:len(buildArgs)-3]...),
			EnvOverlay:       append(BuildEnv(), "GOCACHE=<work>/gocache", "GOMODCACHE=<work>/gomodcache", "GOPROXY="+publicModuleProxy(o.ModuleProxy), "GOSUMDB=off", "GOENV=off"),
			DeploymentTarget: "MACOSX_DEPLOYMENT_TARGET not used: CGO_ENABLED=0 internal linking; the binary's own Mach-O minimum is recorded under binary.macho.min_os",
		},
		Binary:    BinaryInfo{Path: top + "/tf", SHA256: SHA256Hex(bin), Size: int64(len(bin)), Mode: "0755", MachO: machoInfo, MinOSBelowFloor: machoInfo.MinOSBelowFloor(id.MinMacOS)},
		Signing:   SigningInfo{Policy: SigningPolicy, VerifyCommand: "codesign " + strings.Join(verifyArgs[:3], " ") + " tf", VerifyOutput: strings.TrimSpace(strings.ReplaceAll(string(vres.Stderr), binPath, "tf")), Display: sig, DisplayRaw: strings.ReplaceAll(string(dres.Stderr), binPath, "tf")},
		Licensing: LicensingInfo{ProjectLicense: ProjectLicenseSPDX, ProjectLicenseSHA256: ProjectLicenseSHA256, InventorySHA256: SHA256Hex(invBytes), Components: len(inv.Components)},
		Notes: []string{
			"Nonpublishing local package run: no upload, tag, push or provider operation was performed.",
			"Terraform and OpenTofu are not included; tf delegates to a separately installed engine.",
			"tf version is selected-engine pass-through and cannot identify this artifact; use these digests.",
		},
	}
	if m.Binary.MinOSBelowFloor {
		m.Notes = append(m.Notes, fmt.Sprintf("The binary declares macOS %s as its minimum; support remains macOS %s or later on Apple Silicon, enforced by the formula.", machoInfo.MinOS, id.MinMacOS))
	}
	files = append(files, FileEntry{Path: top + "/SOURCE.md", Mode: 0o644, Data: []byte(RenderSourceOffer(m))})
	if o.Kind == KindPredecessor {
		files = append(files, FileEntry{Path: top + "/" + PredecessorMarker, Mode: 0o644, Data: []byte(predecessorText)})
	}
	var archive bytes.Buffer
	if err := WriteTarGz(&archive, files, commitTime); err != nil {
		return PackageResult{}, err
	}
	archivePath := filepath.Join(o.OutDir, id.Archive)
	if err := os.WriteFile(archivePath, archive.Bytes(), 0o644); err != nil {
		return PackageResult{}, err
	}

	// Verify the archive as a consumer would.
	verifyDir := filepath.Join(o.WorkDir, "verify")
	f, err := os.Open(archivePath)
	if err != nil {
		return PackageResult{}, err
	}
	entries, err := ExtractTarGz(f, verifyDir)
	f.Close()
	if err != nil {
		return PackageResult{}, fmt.Errorf("archive extraction failed: %w", err)
	}
	if err := compareEntries(files, entries); err != nil {
		return PackageResult{}, err
	}
	extracted := filepath.Join(verifyDir, top, "tf")
	if st, err := os.Stat(extracted); err != nil || st.Mode().Perm() != 0o755 {
		return PackageResult{}, fmt.Errorf("extracted binary is missing or not mode 0755")
	}
	if xres := r.Run(ctx, Command{Name: "codesign", Args: []string{"--verify", "--strict", extracted}, Env: o.BaseEnv}); !xres.OK() {
		return PackageResult{}, fmt.Errorf("extracted binary signature invalid: %s", xres.Stderr)
	}
	pass("archive", fmt.Sprintf("extracted %d entries; digests and modes match; extracted binary signature verifies", len(entries)))

	m.Archive = ArchiveInfo{Name: id.Archive, SHA256: SHA256Hex(archive.Bytes()), Size: int64(archive.Len()), Entries: entries}
	m.Checks = checks
	m.CreatedAt = o.Now().UTC().Format(time.RFC3339)
	if err := m.Validate(); err != nil {
		return PackageResult{}, fmt.Errorf("manifest validation failed: %w", err)
	}
	mb, err := MarshalManifest(m)
	if err != nil {
		return PackageResult{}, err
	}
	manifestPath := filepath.Join(o.OutDir, "manifest.json")
	if err := os.WriteFile(manifestPath, mb, 0o644); err != nil {
		return PackageResult{}, err
	}
	sums := fmt.Sprintf("%s  %s\n", m.Archive.SHA256, id.Archive)
	if err := os.WriteFile(filepath.Join(o.OutDir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
		return PackageResult{}, err
	}
	return PackageResult{Manifest: m, ArchivePath: archivePath, ManifestPath: manifestPath}, nil
}

const predecessorText = `SYNTHETIC UPGRADE-REHEARSAL PREDECESSOR

This archive exists only to rehearse a Homebrew upgrade to tf 0.1.0. It is not,
and must never be published as, an official tf release. 0.1.0 is the first
official release; there is no earlier official version.
`

func compareEntries(files []FileEntry, entries []ArchiveEntry) error {
	got := map[string]ArchiveEntry{}
	for _, e := range entries {
		if !e.Dir {
			got[e.Path] = e
		}
	}
	if len(got) != len(files) {
		return fmt.Errorf("archive has %d files, expected %d", len(got), len(files))
	}
	for _, f := range files {
		e, ok := got[f.Path]
		if !ok || e.SHA256 != SHA256Hex(f.Data) || e.Mode != fmt.Sprintf("%04o", f.Mode.Perm()) {
			return fmt.Errorf("archive entry %s does not match staged content", f.Path)
		}
	}
	return nil
}

func extractGitArchive(b []byte, dest string) error {
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read git archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimSuffix(hdr.Name, "/")
		if err := SafeArchivePath(name); err != nil {
			return err
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, data, fs.FileMode(hdr.Mode)&0o755|0o644); err != nil {
				return err
			}
		default:
			return fmt.Errorf("source entry %s has unsupported type %q", name, hdr.Typeflag)
		}
	}
}

// RenderSourceOffer documents the corresponding source and build inputs that
// accompany the binary (GPL-3.0 section 6).
func RenderSourceOffer(m Manifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Corresponding source for tf %s (%s/%s)\n\n", m.Identity.Version, TargetGOOS, TargetGOARCH)
	b.WriteString("tf is free software licensed under GPL-3.0-only (see `LICENSE`). This file\n")
	b.WriteString("identifies the complete corresponding source and the build inputs used for\n")
	b.WriteString("the accompanying `tf` executable.\n\n")
	fmt.Fprintf(&b, "- Source repository: https://github.com/%s\n", m.Source.Repository)
	fmt.Fprintf(&b, "- Source revision: `%s`\n", m.Source.Revision)
	if m.Identity.Tag != "" {
		fmt.Fprintf(&b, "- Release tag: `%s` (source archive: https://github.com/%s/archive/refs/tags/%s.tar.gz)\n", m.Identity.Tag, m.Source.Repository, m.Identity.Tag)
	} else {
		b.WriteString("- Release tag: none (synthetic upgrade-rehearsal predecessor; not an official release)\n")
	}
	fmt.Fprintf(&b, "- Source export: `%s`\n", m.Source.Export)
	fmt.Fprintf(&b, "- Go toolchain: %s (official golang.org/toolchain %s-%s distribution)\n", m.Toolchain.GoVersion, TargetGOOS, TargetGOARCH)
	fmt.Fprintf(&b, "- go.mod `go` directive: %s\n", m.Toolchain.GoModGo)
	fmt.Fprintf(&b, "- Build command (from the source root): `%s -o tf ./cmd/tf`\n", strings.Join(m.Build.Command, " "))
	envs := append([]string(nil), m.Build.EnvOverlay...)
	sort.Strings(envs)
	fmt.Fprintf(&b, "- Build environment: `%s`\n", strings.Join(envs, " "))
	b.WriteString("- Dependencies: the exact module versions and go.sum hashes are listed in\n  `third_party/inventory.json`; their license texts are under `third_party/`.\n")
	b.WriteString("- Not included: Terraform and OpenTofu are separately installed programs that\n  tf runs as subprocesses; they are not part of this distribution.\n")
	return b.String()
}

// publicModuleProxy keeps host-specific cache paths out of published release
// metadata; the module versions and hashes in go.sum are what matter.
func publicModuleProxy(proxy string) string {
	if strings.HasPrefix(proxy, "file://") {
		return "file://<local module cache>"
	}
	return proxy
}
