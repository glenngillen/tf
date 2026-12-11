# tf 0.1.0 readiness record

**Status: published 2026-12-11.** Every required check below passed except the
real `brew install` from the published tap on a user's Mac, which is listed as
pending.

| Track | Status | Evidence |
|---|---|---|
| Artifact build, inspection and reproducibility | Passed | [Artifact checks](#artifact-checks) |
| Engine compatibility (CI, Linux + macOS Apple Silicon) | Passed | [Engine compatibility](#engine-compatibility) |
| Publication (public source, tag, release, tap, website) | Done | [Publication](#publication) |
| Anonymous download and digest check | Passed | [Publication](#publication) |
| `brew install glenngillen/tap/tf` on a supported Mac | **Pending** | Needs a user with write access to `/opt/homebrew`; the release host's agent account has none. Commands are in [RUNBOOK.md section 9](RUNBOOK.md#9-published-route-verification-after-publication). |

## Decisions (owner, 2026-12-11)

These replace the earlier, unreleased macOS 27 candidate.

- Version `0.1.0`; macOS 14 (Sonoma) or later on Apple Silicon only.
- Owned tap `glenngillen/homebrew-tap`, formula `tf`, installing a prebuilt
  binary. No mandatory engine dependency.
- Publication approved: public source repository, `v0.1.0` tag and release,
  public tap.

## Candidate identity

| Field | Value |
|---|---|
| Source / tag | `glenngillen/tf` `v0.1.0` → `9f0e8a514bb8a6b3d7660da9d32b3775a8542f43` |
| Toolchain | Official `go1.25.13` darwin/arm64 (`go.mod`: `go 1.25.0`) |
| Build | `go build -trimpath -buildvcs=false -ldflags='-s -w -buildid= -X tf/internal/cli.version=0.1.0 -X tf/internal/cli.commit=<rev>'`, `CGO_ENABLED=0`, from a `git archive` export |
| Archive | `tf_0.1.0_darwin_arm64.tar.gz`, SHA-256 `31809dc54ca5f3b71f8454e3170aabe533b864eb93c83db8b7d8e6816061509c` |
| Binary | SHA-256 `03faccd1ffe45c3cc054deba687eb2c0dea6376d9cc5947e0f8cd798a66feb95`, 3,833,954 bytes, thin arm64, Mach-O minimum 12.0 (support floor 14.0 is enforced by the formula) |
| Signature | Go linker ad-hoc; `codesign --verify --strict` passes; not notarized |
| `tf --tf-version` | `tf 0.1.0 (9f0e8a514bb8) darwin/arm64` |
| Formula | `Formula/tf.rb` in `glenngillen/homebrew-tap` (commit `81aaf88`), `depends_on arch: :arm64`, `depends_on macos: :sonoma`; `tf-release verify-formula` matches the manifest |
| Licensing | Complete GPL-3.0 `LICENSE` (674 lines); `third_party/` notices for 22 linked modules plus the Go toolchain; `SOURCE.md` names the corresponding source |

## Artifact checks

Run 2026-12-11 on macOS 26.6.2 arm64.

| Check | Result |
|---|---|
| `go test -count=1 ./...`, `go vet ./...` | Passed |
| Packager checks (licensing, build, Mach-O, build info, signature, archive) | Passed |
| Second independent build, `cmp` of archives | Identical |
| `shasum -a 256 -c SHA256SUMS` | OK |
| Extracted binary runs; `--tf-version` with no engine installed | `tf 0.1.0 (9f0e8a514bb8) darwin/arm64` |
| Engine pass-through (`tf version`, `tf --engine=tofu version`) | Terraform v1.17.2 / OpenTofu v1.13.2 |
| Linked packages | No `net` package, so tf makes no network calls of its own |
| Host paths in shipped files | None (binary is built with `-trimpath`; `SOURCE.md` redacts the module cache) |

## Engine compatibility

GitHub Actions run `48712548435` on `9f0e8a5`, all jobs green:

| Engine | Linux (`ubuntu-latest`) | macOS Apple Silicon (`macos-latest`) |
|---|---|---|
| Terraform 1.5.7 | Passed | n/a |
| Terraform 1.15.8 | Passed | Passed |
| OpenTofu 1.6.3 | Passed | n/a |
| OpenTofu 1.12.5 | Passed | Passed |

Each job ran raw pass-through plus non-interactive enhanced plan/apply (see
`scripts/compatibility.sh`). Interactive keyboard review is covered by unit
tests only.

## Publication

| Step | Result |
|---|---|
| `glenngillen/tf` visibility | Public |
| Tag `v0.1.0` | Points to `9f0e8a5` |
| Release | https://github.com/glenngillen/tf/releases/tag/v0.1.0 (archive and `SHA256SUMS`) |
| Anonymous download (no GitHub credentials) and `shasum -c` | OK |
| Tap | https://github.com/glenngillen/homebrew-tap |
| Website | https://glenngillen.github.io/tf/ deployed with the Homebrew install command |

## Known limitations

See [RUNBOOK.md section 11](RUNBOOK.md#11-known-limitations-010) and the
release notes.
