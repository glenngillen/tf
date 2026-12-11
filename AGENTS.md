# Agent notes

- Release tooling lives in `cmd/tf-release` and `internal/release`; the formula
  template is `packaging/homebrew/tf.rb.tmpl`. Commands and policy are in
  `docs/release/RUNBOOK.md`; check status is in `docs/release/readiness-0.1.0.md`.
- Release builds and `licenses sync|verify` need the official Go toolchain named
  in `third_party/inventory.json` (currently go1.25.13, from
  `$(go env GOMODCACHE)/golang.org/toolchain@v0.0.1-go1.25.13.darwin-arm64/bin/go`).
  The default `go` on this machine is a nix build without `LICENSE`/`PATENTS`
  and is refused on purpose.
- After any dependency or toolchain change, run `licenses sync` and commit
  `third_party/`; `TestCommittedThirdPartyIsConsistent` and the packager fail
  otherwise.
- The packager builds only committed revisions (via `git archive`) into fresh
  directories; build a candidate after committing source, then commit evidence
  separately. Its worktree-local module cache under `.tmp/release/` is
  read-only (Go module cache permissions); `chmod -R u+w` before removing it.
- `scripts/compatibility.sh` / `make compatibility` run engine init/plan/apply:
  never run them autonomously; CI runs them on every push. Do not run the candidate binary on hosts below
  macOS 14 as target evidence; `tf-release rehearse` refuses such hosts.
