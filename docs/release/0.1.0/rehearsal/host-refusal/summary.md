# Homebrew rehearsal: REFUSED

LOCAL REHEARSAL: isolated worktree-local Homebrew prefix with file:// artifacts. This is not the published `brew install glenngillen/tap/tf` route, and the upgrade predecessor is synthetic, not an earlier official release.

**This run is not a successful proof.** Failed, refused or unexecuted checks keep the candidate incomplete.

## Environment

- host arch: arm64
- host macos_build: 25G83
- host macos_version: 26.6.2
- formula source revision: 
- installed executable: 

## Artifacts


## Formulas


## Scenarios

| Scenario | Status | Check | Result | Detail |
|---|---|---|---|---|
| preflight | refused | host | refused | host macOS 26.6.2 on arm64 is outside the supported target (macOS 27.0+ arm64); the production guard is not relaxed |
| artifacts | unexecuted | not run | unexecuted | blocked by preflight |
| tap-setup | unexecuted | not run | unexecuted | blocked by preflight |
| platform-guards | unexecuted | not run | unexecuted | blocked by preflight |
| clean-install | unexecuted | not run | unexecuted | blocked by preflight |
| engine-delegation | unexecuted | not run | unexecuted | blocked by preflight |
| upgrade | unexecuted | not run | unexecuted | blocked by preflight |
| checksum-failure | unexecuted | not run | unexecuted | blocked by preflight |
| download-failure | unexecuted | not run | unexecuted | blocked by preflight |

Every command, its exit code and output files are listed in `commands.jsonl`.
