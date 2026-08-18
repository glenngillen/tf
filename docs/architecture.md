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
