# tf

> **tf — your favourite IaC system, simplified.**

[![tf reviewing a four-resource Terraform plan: one line per resource, replacements and destroys first, then expanding a resource and filtering by action](docs/media/plan-review.gif)](https://glenngillen.com/thoughts/terraform-wrapper-tf/)

**Install:** `brew install glenngillen/tap/tf` on Apple Silicon Macs (macOS 14+).
That's the only prebuilt binary for now. On Intel Macs, Linux or Windows,
[build from source](#build-from-source) with Go 1.25+.

Visit the project website at [glenngillen.github.io/tf](https://glenngillen.github.io/tf/),
or read [the walkthrough](https://glenngillen.com/thoughts/terraform-wrapper-tf/)
with seven recordings of real runs.

`tf` is an independent, open-source interface for Terraform and OpenTofu. It
keeps the CLI you already use and adds compact plan reviews, expandable
sensitivity-aware diffs, a confirmation step for destructive changes, and
inline resource-level apply progress.

It runs entirely on your machine against the engine you already have
installed. There is no account, no service, and nothing to sign up for. It
doesn't depend on HCP Terraform, and works identically with OpenTofu.
(Configurations that use a `cloud` block or a `remote` backend still need that
service, because the engine connects to it, not `tf`.)

## What `tf` runs, and what it never does

`tf` handles your infrastructure credentials indirectly, so here is exactly
what it touches.

**It runs:** only the engine executable you select (`terraform` by default,
or `TF_ENGINE` / `--engine=`), found on your `PATH`, with your arguments and
your environment passed through unchanged. Every command `tf` does not
enhance (`init`, `state`, `import`, `version`, ...) is handed to the engine
byte-for-byte. For `plan` and `apply` it adds the engine's own `-json` and
`-out` flags and reads the engine's machine-readable output. The engine still
does all the work.

**It never:**

- makes network connections of its own. Go's `net` package is not linked into
  the binary at all (see [Verify the build](#verify-the-build)). Any network
  access is the engine's, exactly as if you ran it directly.
- collects telemetry, analytics or crash reports.
- reads, stores or transmits your cloud credentials, state, or variables.
  They go from your environment to the engine; `tf` doesn't inspect them.
- calls HCP Terraform, Terraform Enterprise, or any other API.
- downloads or installs an engine. A missing engine is reported as an error.
- applies anything you didn't approve. `tf apply` applies the exact saved
  plan it showed you, only after `Ctrl+A`, and destructive plans need a
  second `Ctrl+A`.

**It writes:** a small preferences file (icon choice) at
`~/Library/Application Support/tf/config.json`, or the path in
`TF_CONFIG_FILE`. During `plan`/`apply` it also writes a temporary saved-plan
file in `$TMPDIR`, removed afterwards. Plans you name with `-out` are kept.
Nothing else. (When you paste into the plan filter box, the terminal UI
library reads the clipboard with `pbpaste`.)

**On Ctrl+C:** during an apply, every Ctrl+C is forwarded to the engine. The
engine decides how to stop (Terraform and OpenTofu finish in-flight
operations and release the state lock). `tf` waits for it, then returns the
engine's result. `tf` never kills the engine.

## Install

macOS on Apple Silicon, macOS 14 (Sonoma) or later:

```sh
brew install glenngillen/tap/tf
```

Install Terraform or OpenTofu separately; `tf` doesn't bundle either. Then use
`tf` wherever you'd use `terraform` or `tofu`:

```sh
tf plan
tf apply
tf --engine=tofu plan        # or: export TF_ENGINE=tofu
```

Other platforms: build from source (below). Intel Macs, Linux and Windows
aren't packaged yet.

`tf version` still runs the engine's own `version` command. `tf --tf-version`
reports `tf`'s own version and the source commit it was built from.

## Verify the build

Each release on [GitHub Releases](https://github.com/glenngillen/tf/releases)
contains `tf_<version>_darwin_arm64.tar.gz` and a `SHA256SUMS` file, and the
Homebrew formula pins the same SHA-256.

```sh
shasum -a 256 -c SHA256SUMS           # archive matches the published digest
tf --tf-version                        # e.g. tf 0.1.0 (<commit>) darwin/arm64
git -C /path/to/tf rev-parse v0.1.0    # that commit is the tagged source
```

Release builds are reproducible from the tagged source with the Go toolchain
recorded in [third_party/inventory.json](third_party/inventory.json). See
[docs/release/RUNBOOK.md](docs/release/RUNBOOK.md) for the exact commands; a
rebuild produces a byte-identical archive. To confirm `tf` cannot open network
connections, check that `net` is absent from its dependency graph:

```sh
go list -deps ./cmd/tf | grep -x net   # prints nothing
```

The binary is ad-hoc signed and not notarized. Homebrew installs it without
Gatekeeper prompts; a tarball downloaded in a browser may need
`xattr -d com.apple.quarantine tf`.

## Design principles

- Unknown commands and arguments remain usable through transparent proxying.
- Destructive and replacement operations receive the strongest visual weight.
- State icons fall back from Nerd Font to Unicode to ASCII, and `--ui=plain`
  or `--ui=raw` gives plain line-oriented engine output. In ASCII icon mode the
  layout still uses a few Unicode characters (arrows, ellipses, the spinner).
- State is never communicated through color or iconography alone.
- `tf` applies the exact saved plan that it presented for approval.

## Build from source

Build or install the binary before using it from another IaC project. `go run`
is only suitable while the current directory is this repository.

```sh
go build -o ./dist/tf ./cmd/tf
./dist/tf --tf-version
go test ./...
```

To make `tf` available from every working directory:

```sh
go install ./cmd/tf
tf --tf-version
```

Ensure `$(go env GOPATH)/bin` is in `PATH`. Alternatively, invoke the built
binary by absolute path from the Terraform/OpenTofu configuration directory:

```sh
cd /path/to/infrastructure
/path/to/tf/dist/tf plan
```

Select an execution engine with a leading `tf` option or environment variable:

```sh
tf --engine=tofu plan
TF_ENGINE=tofu tf plan
TF_ICONS=nerd tf plan
tf --ui=raw plan
```

### Icons and terminal capabilities

Terminals do not expose whether their active font contains private-use Nerd
Font glyphs. `tf` therefore uses a visual confirmation instead of unreliable
font guessing:

```sh
tf icons
tf doctor
```

`tf icons` displays Nerd Font, Unicode, and ASCII palettes. In an interactive
terminal it can save either confirmed Nerd Font support or the Unicode
fallback. `tf doctor` reports the requested mode, its source, the resolved
mode, verification status, engine path, and terminal capabilities.

Icon precedence is:

1. Leading `--icons=nerd|unicode|ascii|auto`
2. `TF_ICONS`
3. Saved visual confirmation
4. Unicode as the safe `auto` default

An explicit, unverified Nerd Font selection is honored, with a final hint to
run `tf icons`. If `TF_ICONS` remains set, it intentionally overrides a saved
fallback.

### Plan review

Interactive plans create a managed saved-plan artifact, stream refresh work in
place, then inspect the artifact with `show -json`:

```sh
tf plan
tf plan -out=release.tfplan
```

Review controls:

```text
↑/↓ or j/k   navigate resources or scroll an expanded diff
enter        expand or collapse the selected resource
/            filter by address, resource type, or action/status
w            show grouped warnings
l            show the raw Terraform event log
q            close the review
```

Filters accept plain terms such as `lambda replace` and explicit action terms
such as `status:destroy` or `action:update`. Multiple terms are combined, so
`status:update lambda` shows only updated Lambda resources.

For a keyboard-driven picker, press `/`, then `Tab` to focus the status
checkboxes. Use `←/→` to choose an action and `Space` to toggle it; multiple
actions can be selected. Press `Shift+Tab` to return to the name search and
`Enter` to close the picker with the filter active.

Attribute diffs recursively handle nested collections, sensitive masks, and
values that remain unknown until apply. Automatically managed plan files are
removed after review; an explicit `-out` file is retained.

The review separates observed infrastructure drift from intended configuration
changes. Moves, imports, state-forget operations, output-only changes, and the
attributes forcing replacement receive distinct labels. Incomplete plans are
called out explicitly with their deferred work so a partial plan cannot look
like convergence. Modern action invocations are listed without exposing their
configuration values, while failed, errored, and unknown checks show their
instance addresses and problem messages.

### Apply

`tf apply` plans first, presents the exact artifact for review, and applies
that same file only after `Ctrl+A` is pressed. If the plan replaces or destroys
anything, `tf` shows how many resources will be replaced and destroyed, and
asks for `Ctrl+A` a second time (`Esc` returns to the review):

```sh
tf apply
tf apply release.tfplan
```

Apply begins on a clean screen so plan-review controls cannot be mistaken for
apply controls. Every resource keeps a stable row: pending work is muted,
active work has a spinner and elapsed time, successful work receives a check,
and failures receive a cross. Resource rows never move after first appearing,
and completed or failed rows retain their total elapsed time. After a failed apply, use
`↑/↓` to select failed resources, `Enter` to inspect full diagnostics, `Esc` to
return, and `q` to close. `-auto-approve` preserves automation semantics by
continuing after the plan is ready without waiting for review. Press `Ctrl+C`
during an apply to forward an interrupt to the engine; see
[What `tf` runs](#what-tf-runs-and-what-it-never-does).

If a newly introduced apply flag has not yet been classified as planning-only
or apply-time, `tf` prints a notice and safely falls back to the native engine
UI rather than guessing or dropping it.

## Engine compatibility

`tf` does not include Terraform or OpenTofu. Install an engine separately; `tf`
runs `terraform` by default, or the engine selected with `TF_ENGINE` or a
leading `--engine=...` option. A missing engine is reported as an error, never
downloaded automatically.

The compatibility workflow runs a saved-plan fixture against Terraform 1.5.7
and 1.15.8 and OpenTofu 1.6.3 and 1.12.5 on Linux, and the newest two on
macOS Apple Silicon. It covers raw pass-through and non-interactive enhanced
plan/apply: detailed exit codes, approval, saved-plan handling, argument
preservation, managed-file cleanup, sensitive-value redaction, failure
diagnostics, and fallback for unrecognised flags.

- Releases between and after those versions aren't tested individually.
  Unknown commands, flags and JSON fields pass through unclassified, which is
  why other releases are expected to work.
- Interactive keyboard review in a real terminal is covered by unit tests, not
  by this fixture.

Run the same fixture locally against both engines (this invokes the engines'
`init`, `plan` and `apply` against a local fixture):

```sh
make compatibility
```

## Known limitations

- Packaged for Apple Silicon Macs (macOS 14+) only.
- Not notarized (see [Verify the build](#verify-the-build)).
- Non-interactive enhanced mode (`--ui=enhanced` without a terminal) never
  applies without `-auto-approve`, and never applies a supplied saved plan.
  Use the default mode in CI; it passes straight through to the engine.

Release records are in [docs/release/](docs/release/).

Terraform is a trademark of HashiCorp, Inc. and/or IBM, and OpenTofu is a
trademark of The Linux Foundation. `tf` is an independent project, not
affiliated with or endorsed by either; the names are used only to say which
engines it works with.

## License

GPL-3.0-only. See [LICENSE](LICENSE). Licenses for the third-party code linked
into the `tf` binary are in [third_party/](third_party/NOTICES.md).
