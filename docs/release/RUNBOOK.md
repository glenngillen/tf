# tf 0.1.0 release runbook (owned Homebrew tap)

This runbook gives the exact commands for preparing, rehearsing, publishing and
verifying `tf` 0.1.0. The tools here never upload, tag, push, change repository
visibility or contact an infrastructure provider. Publication is a separate,
explicit owner action ([section 8](#8-owner-publication-unexecuted)).

The status of every check, with evidence locations, is in
[readiness-0.1.0.md](readiness-0.1.0.md). Preparing a candidate does not
certify a release.

## 1. Approved target and policy

| Item | Value |
|---|---|
| Version / tag | `0.1.0` / `v0.1.0` |
| Platform | macOS 27.0 or later, Apple Silicon (arm64) only |
| Excluded | Intel Macs, Linux, Windows, Homebrew core (separate follow-up tf-24d-012) |
| Artifact | `tf_0.1.0_darwin_arm64.tar.gz`, a GitHub Release asset on `glenngillen/tf` at `v0.1.0` |
| Asset URL | `https://github.com/glenngillen/tf/releases/download/v0.1.0/tf_0.1.0_darwin_arm64.tar.gz` |
| Tap / formula | `glenngillen/homebrew-tap`, `Formula/tf.rb`; install with `brew install glenngillen/tap/tf` |
| Signing | Ad-hoc only (Go linker signature). No Developer ID signing, no notarization |
| License | GPL-3.0-only; third-party texts under `third_party/` |

The archive contains one top-level directory, `tf_0.1.0_darwin_arm64/`, with:
`tf` (mode 0755), `LICENSE`, `SOURCE.md` (corresponding-source and build-input
record), and `third_party/` (`NOTICES.md`, `inventory.json` and each component's
license and notice texts). Terraform and OpenTofu are never included.

### Identity fields

A candidate is identified by these fields, all recorded in its `manifest.json`
and reconciled in the readiness record:

- source repository and full commit hash (`source.revision`): the commit the
  binary was built from;
- Go toolchain (`toolchain.go_version`) and build command/environment;
- binary SHA-256, size, Mach-O CPU and declared minimum macOS;
- archive name, SHA-256, size and every entry's digest and mode;
- `codesign -dv` output (must be `Signature=adhoc`, no authority, no team);
- formula file SHA-256 and the tap commit that holds it (after publication).

`tf version` is passed through to the selected engine and reports the
*engine's* version. It cannot identify the tf artifact; use the digests above.
The wrapper-version interface `tf --tf-version` is deferred (tf-24d-898).

## 2. Engine prerequisites

`tf` runs a separately installed Terraform or OpenTofu executable:

```sh
brew install opentofu            # or install Terraform from HashiCorp
tf --engine=tofu version         # leading option
TF_ENGINE=tofu tf version        # environment variable
tf version                       # default engine: terraform
```

If the selected engine is not on `PATH`, `tf` exits with status 1 and
`tf: find engine "<name>": ... executable file not found in $PATH`. It never
downloads an engine. The formula does not depend on, bundle or select an engine.

## 3. Source installation (available now)

```sh
go build -o ./dist/tf ./cmd/tf
go install ./cmd/tf
```

## 4. Toolchain

Release builds use the official Go toolchain recorded in
`third_party/inventory.json` (currently `go1.25.13`), because the binary links
the Go runtime and its `LICENSE`/`PATENTS` texts ship in the archive. A
toolchain without those files (for example a distribution repackage) is refused.

```sh
GOTOOLCHAIN=go1.25.13 go version      # fetches the official toolchain into the module cache if absent
export RELEASE_GO="$(go env GOMODCACHE)/golang.org/toolchain@v0.0.1-go1.25.13.darwin-arm64/bin/go"
"$RELEASE_GO" version                 # go version go1.25.13 darwin/arm64
```

The packager also checks that the toolchain satisfies `go.mod` (`go 1.25.0`
and any `toolchain` directive); prerelease toolchains are refused.

## 5. Licensing material

```sh
go run ./cmd/tf-release licenses verify --go "$RELEASE_GO"   # or: make release-licenses-verify
```

`verify` lists the packages linked into `./cmd/tf` for darwin/arm64, collects
every top-level `LICENSE*`, `COPYING*`, `NOTICE*` and `PATENTS*` file from each
linked module and the toolchain, and fails if `third_party/` is missing a file,
has a different digest, or has a stale `NOTICES.md`. After a dependency or
toolchain change, regenerate and review:

```sh
go run ./cmd/tf-release licenses sync --go "$RELEASE_GO"
git diff -- third_party/
```

The packager repeats the coverage check against the module list embedded in
the built binary, so an unlisted linked module fails packaging.

## 6. Build the candidate (nonpublishing)

Commit all source changes first. The packager exports the commit with
`git archive`, refuses a dirty tracked tree, an abbreviated revision, or an
output/work directory that is outside the repository or not empty.

```sh
REV="$(git rev-parse HEAD)"
go run ./cmd/tf-release package --kind production --revision "$REV" --go "$RELEASE_GO" \
  --out "$PWD/dist/release/$REV/production" --work "$PWD/.tmp/release/$REV/production"
go run ./cmd/tf-release package --kind synthetic-predecessor --revision "$REV" --go "$RELEASE_GO" \
  --out "$PWD/dist/release/$REV/predecessor" --work "$PWD/.tmp/release/$REV/predecessor"
```

(`make release-package` and `make release-predecessor` run the same commands
for `HEAD`.) Build settings: `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0
GOTOOLCHAIN=local GOFLAGS=-mod=readonly`, `go build -trimpath -buildvcs=false
-ldflags='-s -w -buildid='`, with a worktree-local `GOCACHE`/`GOMODCACHE` fed
from the host module download cache (`GOPROXY=file://...`), so modules are
verified against `go.sum` and no network is used.

Each run writes `<archive>`, `manifest.json` and `SHA256SUMS`, and fails unless:
the binary is a thin arm64 macOS executable whose Mach-O minimum is not above
27.0; `codesign --verify --strict` passes and `codesign -dv` shows an ad-hoc
signature with no authority; the complete GPL-3.0 `LICENSE` and all inventory
files are present; the archive extracts with matching digests and modes; and
the extracted binary's signature still verifies. The Mach-O minimum is read
from the binary (`LC_BUILD_VERSION`), not inferred from an environment
variable. A minimum below 27.0 (Go's internal linker writes 12.0) is recorded
and does not widen the supported range; the formula enforces 27.0.

Independent inspection of the produced archive:

```sh
cd "dist/release/$REV/production"
shasum -a 256 -c SHA256SUMS
tar -tvzf tf_0.1.0_darwin_arm64.tar.gz
mkdir -p "$OLDPWD/.tmp/inspect" && tar -xzf tf_0.1.0_darwin_arm64.tar.gz -C "$OLDPWD/.tmp/inspect"
file "$OLDPWD/.tmp/inspect/tf_0.1.0_darwin_arm64/tf"
vtool -show-build "$OLDPWD/.tmp/inspect/tf_0.1.0_darwin_arm64/tf"
codesign --verify --strict --verbose=2 "$OLDPWD/.tmp/inspect/tf_0.1.0_darwin_arm64/tf"
codesign -dv --verbose=4 "$OLDPWD/.tmp/inspect/tf_0.1.0_darwin_arm64/tf"
```

The synthetic predecessor (`0.0.0-rehearsal`) is built from the same revision,
has no tag or release URL, and contains `REHEARSAL-PREDECESSOR.txt`. It exists
only to rehearse an upgrade and must never be published.

## 7. Formulas and local rehearsal

### Generate and verify the production formula

```sh
M="dist/release/$REV/production/manifest.json"
go run ./cmd/tf-release formula --manifest "$M" --variant production --out Formula-tf.rb
go run ./cmd/tf-release verify-formula --manifest "$M" --variant production --formula Formula-tf.rb
ruby -c Formula-tf.rb
```

The template is [packaging/homebrew/tf.rb.tmpl](../../packaging/homebrew/tf.rb.tmpl).
The formula uses `depends_on arch: :arm64` and `depends_on macos: :golden_gate`
(Homebrew's symbol for macOS 27). Homebrew refuses installation on Intel, on
macOS below 27 and on Linux. The formula installs `tf`, `LICENSE`, `SOURCE.md`
and `third_party/`. Its `test do` block uses an isolated fake engine to check
delegation, `TF_ENGINE` and the missing-engine error. A rehearsal variant
(`--variant rehearsal --url file:///abs/path/tf_0.1.0_darwin_arm64.tar.gz`) is
labelled `LOCAL REHEARSAL` and fails production verification.

### Isolated install/upgrade rehearsal (macOS 27+ Apple Silicon host only)

The rehearsal uses a separate Homebrew checkout inside the worktree. It never
uses or modifies `/opt/homebrew` or `/usr/local`. Install the Xcode Command
Line Tools first; Homebrew expects them for formulae without bottles, and this
formula has none.

```sh
git clone --depth 1 https://github.com/Homebrew/brew .tmp/rehearsal-homebrew
go run ./cmd/tf-release rehearse \
  --brew "$PWD/.tmp/rehearsal-homebrew/bin/brew" \
  --stage "$PWD/.tmp/rehearsal-$(date +%Y%m%d%H%M%S)" \
  --production-manifest "dist/release/$REV/production/manifest.json" \
  --production-archive "dist/release/$REV/production/tf_0.1.0_darwin_arm64.tar.gz" \
  --predecessor-manifest "dist/release/$REV/predecessor/manifest.json" \
  --predecessor-archive "dist/release/$REV/predecessor/tf_0.0.0-rehearsal_darwin_arm64.tar.gz"
```

The rehearsal refuses hosts below macOS 27.0 or not arm64, standard Homebrew
installations, Homebrew paths outside the repository, and a non-empty staging
directory. Containment is checked on resolved paths: a staging directory,
Homebrew prefix, repository, actual Cellar (`brew --cellar`), tap or prefix link
directory (`bin`, `opt`, ...) that is or sits below a symlink resolving outside
the repository is refused before anything is written. The packager applies the
same resolved check to `--out` and its work directory. It runs these scenarios in order:

1. `preflight`: host and Homebrew identification and isolation.
2. `artifacts`: manifest validation and digests, plus generation of the formulas.
3. `tap-setup`: creates the local `tfrehearsal/local` tap.
4. `platform-guards`: `brew info --json=v2` must show the arm64 and macOS ≥ 27 requirements.
5. `clean-install`: first requires that no `tf` is installed in the isolated
   prefix; if one is found the scenario fails and every later scenario is left
   unexecuted, so the existing installation is never uninstalled or replaced.
   Otherwise install, then check the installed version, the
   `bin/tf → Cellar/tf/0.1.0` resolution, the binary/license/notice digests
   against the manifest, the installed signature and `brew test`. A failed
   `artifacts` or `tap-setup` step also leaves later scenarios unexecuted.
6. `engine-delegation`: fake engines check default `terraform`, `TF_ENGINE`,
   `--engine=`, native version pass-through, the missing-engine error and the
   pass-through of an ordinary exit code.
7. `upgrade`: install the synthetic predecessor, then upgrade to 0.1.0 and
   check the replacement and the selected executable.
8. `checksum-failure`: a wrong `sha256` must be rejected and leave nothing installed.
9. `download-failure`: a missing archive must be rejected and leave nothing installed.

Evidence goes to `<stage>/evidence/`: `commands.jsonl` (argv, environment
overlay, exit code and timestamps for every command), per-command
`.stdout`/`.stderr`, `summary.json` and `summary.md`. The command exits 0
only when every scenario passes. A failed, refused or unexecuted scenario
reports `incomplete` or `refused`, never success. A worktree-local prefix is a
**local rehearsal**, not proof of the standard `/opt/homebrew` route or the
published tap.

### Real-engine checks (human; infrastructure tooling)

These run engine `init`/`plan`/`apply` and are never run by automation. On
the target host, with the installed candidate, for each engine baseline you
claim: `tf --engine=<engine> version`, then the raw saved-plan fixture
(`scripts/compatibility.sh <engine>` using a locally fixture-built binary, or
the equivalent steps with the installed `tf`). Record macOS, engine versions,
commands and results in the readiness record.

## 8. Owner publication (unexecuted)

**None of these commands has been run.** They require owner decisions about
release timing and visibility. `REV` must be the build-source revision recorded
in `manifest.json` (`source.revision`), not a later documentation commit.

```sh
REV=<source.revision from manifest.json>
DIR=dist/release/$REV/production

# 1. Corresponding source must be public for anonymous Homebrew downloads and GPL source availability.
gh repo edit glenngillen/tf --visibility public --accept-visibility-change-consequences

# 2. Tag the exact build source and publish the assets.
git tag -a v0.1.0 "$REV" -m "tf 0.1.0"
git push origin v0.1.0
gh release create v0.1.0 --repo glenngillen/tf --verify-tag --title "tf 0.1.0" \
  --notes-file docs/release/readiness-0.1.0.md \
  "$DIR/tf_0.1.0_darwin_arm64.tar.gz" "$DIR/SHA256SUMS" "$DIR/manifest.json"

# 3. Create the tap and publish the reviewed formula.
gh repo create glenngillen/homebrew-tap --public --description "Homebrew tap for tf"
git clone https://github.com/glenngillen/homebrew-tap.git .tmp/homebrew-tap
mkdir -p .tmp/homebrew-tap/Formula
go run ./cmd/tf-release formula --manifest "$DIR/manifest.json" --variant production \
  --out .tmp/homebrew-tap/Formula/tf.rb
git -C .tmp/homebrew-tap add Formula/tf.rb
git -C .tmp/homebrew-tap commit -s -m "tf 0.1.0"
git -C .tmp/homebrew-tap push origin HEAD
```

Replace `--notes-file` with release notes you choose. Release notes must
repeat the known limitations below.

## 9. Published-route verification (after publication)

Run on a supported Mac (macOS 27+, Apple Silicon) with the standard
`/opt/homebrew` installation, from a shell that has no GitHub credentials:

```sh
URL=https://github.com/glenngillen/tf/releases/download/v0.1.0/tf_0.1.0_darwin_arm64.tar.gz
env -u GITHUB_TOKEN -u HOMEBREW_GITHUB_API_TOKEN curl -fsSLO "$URL"     # anonymous download
shasum -a 256 tf_0.1.0_darwin_arm64.tar.gz                              # must equal manifest archive.sha256
brew install glenngillen/tap/tf
brew info glenngillen/tap/tf
brew test glenngillen/tap/tf
readlink -f "$(brew --prefix)/bin/tf"                                   # .../Cellar/tf/0.1.0/bin/tf
shasum -a 256 "$(brew --prefix tf)/bin/tf" "$(brew --prefix tf)/LICENSE" # binary.sha256 and LICENSE digest
codesign --verify --strict --verbose=2 "$(brew --prefix tf)/bin/tf"
tf --engine=tofu version                                                # engine pass-through (engine installed separately)
```

0.1.0 has no prior official version, so `brew upgrade` between published
versions cannot be checked until a later release exists. Keep the rehearsal
evidence from section 7 as the upgrade evidence for 0.1.0. Record results in
the readiness record. A failed or unexecuted required check leaves the
published route incomplete.

## 10. Recovery

- **Install or test fails before publication:** fix the source, commit, and
  rebuild with a new `REV`. Discard the old candidate; do not edit artifacts.
- **Formula-only defect after publication** (artifact correct): fix
  `Formula/tf.rb` in the tap and add `revision 1`. Do not change `url` or
  `sha256`.
- **Artifact defect after publication:** never replace an asset under the same
  version (do not use `gh release upload --clobber` and do not delete and
  recreate `v0.1.0`). Users and caches have the original digest. Publish a fixed
  `0.1.1` (new tag, artifact, manifest and formula) and record the defect in the
  0.1.0 release notes.
- **Failed upgrade on a user machine:** `brew uninstall --force tf && brew
  install glenngillen/tap/tf`; preserve logs from `brew gist-logs tf`.

## 11. Known limitations (0.1.0)

- Not notarized and not Developer ID signed. Homebrew is the intended installation route; supported-host installation
  remains unverified (see the readiness record). If
  the archive is downloaded directly in a browser, Gatekeeper may block `tf`
  (quarantine). Use Homebrew, or remove the quarantine attribute yourself after
  verifying the digest.
- Apple Silicon and macOS 27.0+ only. The binary's own Mach-O minimum is lower,
  but older macOS versions are unsupported and the formula refuses them.
- No Intel, Linux or Windows packages, and not in Homebrew core.
- Engine compatibility evidence is limited to configured raw-mode Linux
  workflow baselines unless actual macOS results are recorded. The enhanced
  plan/apply interface is not certified.
- `tf version` reports the engine's version. `tf --tf-version` is deferred
  (tf-24d-898).
- Ctrl+C during enhanced apply is not yet forwarded to the engine as approved
  (deferred). Interrupt behavior is the current implementation's.
