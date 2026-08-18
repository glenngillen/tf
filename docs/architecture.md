# Architecture

`tf` is a separate process that delegates infrastructure operations to a user
selected Terraform-compatible engine. It does not embed Terraform or OpenTofu.

## Compatibility boundary

Commands are transparent by default. Enhanced handlers may intercept a command
only when they can preserve its arguments and safety semantics. Unknown
commands, flags, event types, and event fields must remain forward compatible.

Terraform and OpenTofu JSON messages are decoded into engine-neutral events.
The raw message is retained so unfamiliar events can always degrade to their
human-readable `@message` rather than disappearing.

## Plan presentation

Interactive plans use the engine's JSON event stream. Refresh and data-source
events are transient state: only active operations taking long enough to be
perceptible are rendered, while successful completions collapse into counters.
Planned changes are retained and sorted by operational risk (replace, destroy,
update, create). Diagnostics are grouped by severity, summary, and detail.
Drift is decoded from the saved plan separately from intended changes. Plan
metadata also preserves moves, imports, forget operations, output changes,
replacement paths, and completeness/deferred-work signals rather than reducing
all operations to CRUD.
Action invocations are treated as applyable plan operations but their provider
configuration is not rendered. Check results use only the experimental
contract's stable display fields and prefer instance-level statuses and problem
messages, following Terraform's own guidance.

Explicit `--ui=raw`, `--ui=plain`, an existing engine `-json` flag, and
non-interactive output bypass the enhanced renderer. This ensures automation
and unsupported workflows retain native engine semantics.

## Interactive apply

The intended safe workflow is:

1. Create a saved plan with machine-readable progress enabled.
2. Inspect the saved plan using `show -json`.
3. Present a compact resource list and expandable redacted diffs.
4. Collect approval in `tf`.
5. Apply the exact saved plan with machine-readable progress enabled.

Managed plan files live in a private temporary directory and are removed after
the review/apply lifecycle. User-provided `-out` files are never removed. A
saved plan passed directly to `tf apply` is inspected before execution.

Apply flags are classified by phase. Planning inputs such as variables and
targets are used only to create the artifact; execution controls such as
locking and parallelism are forwarded to saved-plan apply. An unknown apply
flag causes a transparent fallback to the native UI so a future Terraform or
OpenTofu release cannot silently change infrastructure under guessed
semantics.

The review renderer derives attribute changes from `show -json`. Sensitive
masks are applied before formatting, unknown values receive an explicit marker,
and replacements remain a distinct action. Apply rendering consumes
resource-addressed lifecycle events and maintains positionally stable pending,
running, failed, and complete rows with persistent total timings, without emitting heartbeat lines into permanent
scrollback. The phase transition clears the interactive plan review before
apply begins. A failed interactive apply remains open for resource selection
and full diagnostic inspection before returning the engine's exit status.

## Presentation

Presentation uses semantic design tokens and icon names. Icon themes provide
Nerd Font, Unicode, and ASCII mappings without changing application state.
Color is supplementary; every state also has a textual or symbolic indicator.

Font availability cannot be inferred from terminal color or cursor-position
capabilities: a missing-glyph box usually occupies the same cells as the
private-use glyph. `tf icons` therefore performs user-assisted visual
verification and stores the result in the platform user configuration
directory. The file is written atomically with user-only permissions. Explicit
CLI and environment selections take precedence over saved preferences.
