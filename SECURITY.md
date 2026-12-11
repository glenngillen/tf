# Security policy

## Reporting a vulnerability

Please report security problems privately through GitHub's
[private vulnerability reporting](https://github.com/glenngillen/tf/security/advisories/new)
(the **Security** tab, then **Report a vulnerability**). Don't open a public
issue for anything that could put users at risk.

Useful things to include:

- the `tf --tf-version` output, plus the engine and version (`terraform version`
  or `tofu version`)
- steps or a minimal configuration that reproduces it
- what you expected `tf` to do and what it did

This is a one-person project, so there's no formal SLA. Expect an
acknowledgement within a few days. Fixes ship as a new release on
[GitHub Releases](https://github.com/glenngillen/tf/releases) and in the
Homebrew tap, with a GitHub security advisory crediting you unless you'd
rather not be named.

## Supported versions

Only the latest release gets security fixes.

## Scope

Things that are in scope include `tf`:

- revealing a value the engine marked as sensitive in its own interface
- applying anything other than the exact plan you reviewed and approved
- running anything other than the selected engine, or changing the arguments
  or environment it passes through
- making network connections, or writing files beyond those listed in the
  [README](README.md#what-tf-runs-and-what-it-never-does)
- release artifacts that don't match the tagged source

Vulnerabilities in Terraform, OpenTofu or their providers should go to those
projects. `tf` only masks what the engine marks as sensitive, and plan and state
files hold values in plain text by design; neither is a `tf` vulnerability on
its own.
