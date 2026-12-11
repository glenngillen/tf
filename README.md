# tf

> **tf — your favourite IaC system, simplified.**

Visit the project website at [glenngillen.github.io/tf](https://glenngillen.github.io/tf/).

`tf` is an independent, open-source interface for Terraform and OpenTofu. It
preserves the underlying CLI while adding compact plan reviews, expandable
sensitivity-aware diffs, and inline resource-level apply progress.

Enhanced planning is available now. In an interactive terminal, `tf plan`
consumes the engine's machine-readable event stream and renders refresh work
in place. Successful refresh lines collapse into a summary; changes,
diagnostics, and failures remain in the final output. Non-interactive output
and `--ui=raw` preserve the underlying CLI behavior.

## Design principles

- Unknown commands and arguments remain usable through transparent proxying.
- Destructive and replacement operations receive the strongest visual weight.
- Enhanced output progressively falls back from Nerd Font and truecolor themes
  to Unicode, ASCII, and plain line-oriented output.
- State is never communicated through color or iconography alone.
- `tf` applies the exact saved plan that it presented for approval.

## Development

Build or install the binary before using it from another IaC project. `go run`
is only suitable while the current directory is this repository.

```sh
go build -o ./dist/tf ./cmd/tf
./dist/tf version
go test ./...
```

To make `tf` available from every working directory:

```sh
go install ./cmd/tf
tf version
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
that same file only after `Ctrl+A` is pressed:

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
continuing after the plan is ready without waiting for review.

If a newly introduced apply flag has not yet been classified as planning-only
or apply-time, `tf` prints a notice and safely falls back to the native engine
UI rather than guessing or dropping it.

## Engine compatibility

`tf` does not include Terraform or OpenTofu. Install an engine separately; `tf`
runs `terraform` by default, or the engine selected with `TF_ENGINE` or a
leading `--engine=...` option. A missing engine is reported as an error, never
downloaded automatically.

The repository's compatibility workflow is configured to run a raw-mode
(`--ui=raw`) saved-plan fixture on Linux (`ubuntu-latest`) against four
baselines: Terraform 1.5.7 and 1.15.8, plus OpenTofu 1.6.3 and 1.12.5. These
are coverage inputs, not certification:

- Only those four endpoints are configured; releases between and after them are
  not individually tested. Unknown commands, flags and JSON fields pass through
  without classification, which is why other releases are expected to work.
- Linux workflow results do not establish macOS or Apple Silicon behavior.
- The fixture exercises raw mode; enhanced plan review and apply are not covered.
- Results count only when a run is actually executed and recorded. The 0.1.0
  release record in [docs/release/](docs/release/) lists which checks have run.

Run the same fixture locally against both engines (this invokes the engines'
`init`, `plan` and `apply` against a local fixture):

```sh
make compatibility
```

## Releases

The first release, `0.1.0`, is being prepared for Apple Silicon Macs running
macOS 27.0 or later through the project's own Homebrew tap. It is **not yet
published**; until it is, install from source as described above. The intended
command, once published, is:

```sh
brew install glenngillen/tap/tf
```

Release preparation, verification status and known limitations are recorded in
[docs/release/RUNBOOK.md](docs/release/RUNBOOK.md) and
[docs/release/readiness-0.1.0.md](docs/release/readiness-0.1.0.md).

Terraform is a trademark of HashiCorp, Inc. and/or IBM. This project is
independent and is not affiliated with or endorsed by HashiCorp or IBM.

## License

GPL-3.0-only. See [LICENSE](LICENSE). Licenses for the third-party code linked
into the `tf` binary are in [third_party/](third_party/NOTICES.md).
