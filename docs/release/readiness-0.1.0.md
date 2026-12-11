# tf 0.1.0 readiness record

**Status: candidate prepared; release proof INCOMPLETE.**

| Track | Status | Why |
|---|---|---|
| Artifact preparation (this host) | Passed | Built, inspected and reproduced from the pinned revision; see [Artifact checks](#artifact-checks). |
| Local Homebrew proof (isolated rehearsal) | **Incomplete: unexecuted** | Needs a macOS 27+ Apple Silicon host. This host is macOS 26.6.2, and the runner refused it as designed. |
| Real-engine compatibility on macOS | **Incomplete: unexecuted** | Runs engine infrastructure tooling; human-only. |
| Published route (`brew install glenngillen/tap/tf`) | **Incomplete: unexecuted** | Not published. `glenngillen/tf` is private and `glenngillen/homebrew-tap` does not exist (2026-11-23). |

No release date or broader readiness policy has been approved. Nothing has
been uploaded, tagged, pushed or made public. Commands are in
[RUNBOOK.md](RUNBOOK.md).

## Candidate identity

| Field | Value |
|---|---|
| Source repository / revision | `glenngillen/tf` @ `e721c85bfba9f8f6419239d7fd5f991df88f409f` (commit time 2026-11-23T03:49:09Z) |
| Relationship to baseline | Descends from inspected baseline `64453f67d7fa5f3ff2814c403854cf506f9bc34d`; adds the licensing bundle, release tooling and docs. Product code under `cmd/tf` and `internal/{cli,ui,config,terraformjson}` is unchanged. |
| Toolchain | Official `go1.25.13` darwin/arm64 (`golang.org/toolchain v0.0.1-go1.25.13.darwin-arm64`); `go.mod` declares `go 1.25.0` |
| Build | `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly go build -trimpath -buildvcs=false -ldflags='-s -w -buildid='` from a `git archive` export; worktree-local `GOCACHE`/`GOMODCACHE`, `GOPROXY=file://<host module cache>`, `GOSUMDB=off` (go.sum enforced) |
| Archive | `tf_0.1.0_darwin_arm64.tar.gz`, SHA-256 `5308b4fe31aad3dec28655e7c5dccbda6d78db52b8e4cb97717cac98242c8de8`, 1,473,737 bytes, 71 entries |
| Binary | `tf_0.1.0_darwin_arm64/tf`, SHA-256 `4be0314452ef726348da39457239de13878c03311b3a96e8a451f0e4bc4a5745`, 3,816,674 bytes, mode 0755 |
| Mach-O | Thin arm64 `MH_EXECUTE`; `LC_BUILD_VERSION` platform macOS, **minos 12.0**, sdk 12.0 |
| Supported floor | macOS 27.0 (approved), enforced by the formula. The binary's lower minimum (Go's internal-linker default) is recorded and does **not** widen support. |
| Signature | Go-linker ad-hoc: `Signature=adhoc`, `flags=0x20002(adhoc,linker-signed)`, `TeamIdentifier=not set`, no authority, `Identifier=a.out`; `codesign --verify --strict` valid. Not notarized. |
| Licensing | `LICENSE` SHA-256 `3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986` (674 lines, 35,149 bytes, complete GPL-3.0). `third_party/inventory.json` SHA-256 `ec4b7c124af9e9d1b0824dda92dec27014f4dd241f596492cb8fa682d18aad23`: 23 components (Go toolchain plus 22 linked modules; MIT and BSD-3-Clause; 28 texts including Go `PATENTS`) |
| Manifest | [0.1.0/manifest-production.json](0.1.0/manifest-production.json), SHA-256 `f5810dcb15976bc312c94568ffc429a04c48544129e71155db55a6b37c5fb133` |
| Production formula | [0.1.0/Formula/tf.rb](0.1.0/Formula/tf.rb), SHA-256 `c46e1201c7d06c3da04430461a52b3fb97c1ab2c2a5e2a9e841cbf3fde97443f`; URL `https://github.com/glenngillen/tf/releases/download/v0.1.0/tf_0.1.0_darwin_arm64.tar.gz`. Generated after the build. It is committed in the evidence commit that follows `e721c85`, which is **not** the binary's build source. Its tap commit does not exist yet. |
| Upgrade predecessor (synthetic) | `tf_0.0.0-rehearsal_darwin_arm64.tar.gz`, SHA-256 `a566a58e58aa7cea449726d875e72b1788e14b63fb99222a798349b7e292b94d`, 1,473,860 bytes. Same revision and binary digest as 0.1.0, plus `REHEARSAL-PREDECESSOR.txt`. It has no tag and no URL and is **not an earlier official release**. Manifest: [0.1.0/manifest-synthetic-predecessor.json](0.1.0/manifest-synthetic-predecessor.json) (`df93e373fb4a1f4093049743df13eb6765d4fc2f217a60f5ed6535ec8d393ebe`). |
| Rehearsal formulas (host-specific samples) | [tf-0.1.0-rehearsal.rb](0.1.0/rehearsal/tf-0.1.0-rehearsal.rb) `9dfa6f6f50d5d3deb386838a9b02956c427237e54715ffe08485eeff659d9788`, [tf-0.0.0-rehearsal-predecessor.rb](0.1.0/rehearsal/tf-0.0.0-rehearsal-predecessor.rb) `d3867e9a3659d0f9c29bd179aebaad5f66cda3893cf2bda2632a0724887e2949`. Both use `file://` paths on this host. `tf-release rehearse` regenerates them for its own staging directory. |
| `tf version` | Engine pass-through, so it cannot show the artifact's identity. Use the digests above. `tf --tf-version` is deferred (tf-24d-898). |

The artifacts are in the worktree's gitignored `dist/release/e721c85bfba9f8f6419239d7fd5f991df88f409f/`
(`production/`, `predecessor/`). They are not committed. The build is
byte-for-byte reproducible from the revision (see below), so the committed
manifests and digests identify them.

## Artifact checks

Run on 2026-11-23 on macOS 26.6.2 (25G83) arm64. Commands and outputs are in
[0.1.0/checks/](0.1.0/checks/).

| Check | Status | Evidence |
|---|---|---|
| Unit tests (`go test -count=1 ./...`) and `go vet ./...` at `e721c85` | Passed | [unit-static.txt](0.1.0/checks/unit-static.txt) |
| Licensing coverage (`tf-release licenses verify`, go1.25.13): 28 files, 23 components | Passed | [unit-static.txt](0.1.0/checks/unit-static.txt) |
| Distribution-toolchain refusal (`--go go` = nix go1.25.5 without `LICENSE`) | Passed (refused) | [refusals.txt](0.1.0/checks/refusals.txt) |
| Package production from the pinned commit (all eight packager checks) | Passed | [package-production.txt](0.1.0/checks/package-production.txt), manifest `checks` |
| Package synthetic predecessor | Passed | [package-predecessor.txt](0.1.0/checks/package-predecessor.txt) |
| Reproducibility: second independent build, `cmp` of the archives | Passed (identical) | [package-production-repro.txt](0.1.0/checks/package-production-repro.txt) |
| Refusals: overwrite existing output, abbreviated revision, mismatched toolchain, output outside the repository, unknown kind | Passed (all refused, exit 1) | [refusals.txt](0.1.0/checks/refusals.txt). Fixture coverage (dirty tree, failed build, Intel slice, minimum above 27.0, missing notice, invalid or Developer ID signature) in `internal/release/packager_test.go` |
| `shasum -c SHA256SUMS`, `tar -tvzf`, extracted mode 0755 | Passed | [archive-inspection.txt](0.1.0/checks/archive-inspection.txt) |
| `file`, `lipo -archs`, `vtool -show-build` (arm64; minos 12.0) | Passed | [archive-inspection.txt](0.1.0/checks/archive-inspection.txt) |
| `codesign --verify --strict` and `codesign -dv` (ad-hoc, no team or authority) | Passed | [archive-inspection.txt](0.1.0/checks/archive-inspection.txt) |
| Shipped licensing: `LICENSE` digest and size; each third-party text matches the inventory | Passed | [archive-inspection.txt](0.1.0/checks/archive-inspection.txt), packager `licensing-*` and `archive` checks |
| Embedded module list (`go version -m`) matches the inventory | Passed | [archive-inspection.txt](0.1.0/checks/archive-inspection.txt) |
| Formula generation and `verify-formula`. A rehearsal formula checked as production fails, and a production formula for the predecessor is refused | Passed | [formulas.txt](0.1.0/checks/formulas.txt) |
| `ruby -c` on all three formulas | Passed | [formulas.txt](0.1.0/checks/formulas.txt) |
| Homebrew load of the formula (`brew info`) | **Unexecuted** | Homebrew rejects formulas that are not in a tap ([brew-info.txt](0.1.0/checks/brew-info.txt)). Creating a tap would modify this host's Homebrew, so this is deferred to the rehearsal `platform-guards` scenario. |
| Rehearsal runner on an unsupported host | Passed (refused; all scenarios unexecuted; exit 1; no Homebrew command issued) | [rehearsal-host-refusal.txt](0.1.0/checks/rehearsal-host-refusal.txt), [host-refusal/](0.1.0/rehearsal/host-refusal/) |
| Native execution of the candidate binary | **Unexecuted** | Not run on this macOS 26 host, by design. Requires the target host. |

## Homebrew proof checks (target host)

Each row is a required scenario of `tf-release rehearse`. None has run on a
supported host.

| Scenario | Local rehearsal | Published route |
|---|---|---|
| preflight (macOS 27+ arm64, isolated Homebrew) | Unexecuted | Unexecuted |
| artifacts (manifest/digest reconciliation) | Unexecuted | Unexecuted (anonymous download plus `shasum`) |
| platform-guards (`arch: arm64`, `macos >= 27`) | Unexecuted | Unexecuted |
| clean-install (version, selected executable, binary/license/notice digests, signature, `brew test`) | Unexecuted | Unexecuted |
| engine-delegation (default, `TF_ENGINE`, `--engine=`, version pass-through, missing engine, exit code) | Unexecuted | Unexecuted |
| upgrade (synthetic `0.0.0-rehearsal` → `0.1.0`) | Unexecuted | Not applicable for 0.1.0 (no prior official release) |
| checksum-failure | Unexecuted | n/a |
| download-failure | Unexecuted | n/a |
| Real-engine raw saved-plan fixture per claimed baseline (human; infrastructure tooling) | Unexecuted | Unexecuted |

When run, record the stage directory, `summary.json` digest and status here.
A run that is not `passed` keeps the proof incomplete. Because the predecessor
has the same binary digest, the upgrade's replacement is shown by the keg
version, the `opt`/`bin` link targets and the absence of the predecessor marker,
not by a binary digest change.

## Engine compatibility evidence

None recorded for this candidate. The four workflow baselines (Terraform 1.5.7
and 1.15.8, OpenTofu 1.6.3 and 1.12.5) are configured raw-mode Linux coverage
inputs. No run result was inspected or executed for this record. The enhanced
interface is not certified.

## Known limitations

See [RUNBOOK.md section 11](RUNBOOK.md#11-known-limitations-010): not notarized,
and Gatekeeper may block direct downloads; Apple Silicon and macOS 27+ only;
enhanced interface not certified; `tf --tf-version` and Ctrl+C forwarding are
deferred.

## Open questions

- Is making `glenngillen/tf` public, and with it the `v0.1.0` source archive, the chosen way to meet GPL-3.0 corresponding-source availability for the binary?
  - evidence: `SOURCE.md` in the archive points to `https://github.com/glenngillen/tf` at `v0.1.0`. On 2026-11-23 the repository was private (`gh repo view`, recorded in specs/requirements-handoff.md). Homebrew's anonymous download also needs public assets.
  - options: Make the repository public before publishing; or attach a complete source archive to the release and amend `SOURCE.md` in a new candidate.
  - location: docs/release/RUNBOOK.md / 8. Owner publication
- Is the Go-linker default code-signing identifier `a.out` acceptable for 0.1.0?
  - evidence: `codesign -dv` shows `Identifier=a.out`. The ad-hoc signature is valid, and the approved policy only requires ad-hoc signing.
  - options: Accept for 0.1.0; or re-sign ad hoc with `codesign -s - -i <identifier>` in the packager (a new candidate and a new digest).
  - location: readiness-0.1.0.md / Candidate identity
- Is requiring a Homebrew version that knows `:golden_gate` (macOS 27) acceptable?
  - evidence: `depends_on macos: :golden_gate` relies on Homebrew's `MacOSVersion::RELEASES` mapping (`golden_gate: "27"`, observed in the local Homebrew source). An older Homebrew fails to load the formula, which fails closed.
  - options: Accept, and tell users to run `brew update`; or document a minimum Homebrew version in the release notes.
  - location: packaging/homebrew/tf.rb.tmpl
