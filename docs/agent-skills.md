# Bundled agent skills

Devkit installs versioned guidance for Codex, Claude Code and Google Antigravity. Skills teach agents
how to use the existing commands; they do not grant new permissions or automatically
change previews, VMs, credentials, routing or host services.

| Skill | Use it for |
|---|---|
| `devkit-projects` | New-project creation, existing-app onboarding, live/review recipes and existing Compose registration without recreation. |
| `devkit-previews` | Checkout/preview ownership, development and tests, live versus review, rebuild decisions, data retention, sharing and publishing. |
| `devkit-troubleshooting` | Bounded diagnostics and distinguishing application/container failures from DNS, TLS, proxy and client LAN/VPN failures. |
| `devkit-vms` | QEMU/libvirt connection and lifecycle work, SPICE defaults, direct LAN/Tailscale access and optional tunnels. New SPICE launchers default to no display password unless requested; existing passwords are preserved. |
| `devkit-secrets` | Context-bound credentials, login entries, safe generation/injection, explicit cleanup, external API tokens and app-owned native OpenBao storage. |
| `devkit-host` | Operator provisioning/upgrades, private proxy maintenance, encrypted backups, restore rehearsal, cutover and recovery. |

`devkit setup` installs all six, including on hosts without a configured vault.
The dashboard's agent install/repair actions use the same catalog. Install them on
each machine where the agents run; installing on a remote devkit host does not
update the agent client's local skill directory.

```sh
devkit agents skills install
devkit agents skills install --project /absolute/path/to/checkout
devkit agents skills status --json
devkit agents skills repair
devkit doctor --agents
```

| Client | Selector | Global skill directory |
|---|---|---|
| Codex | `--agent codex` | `~/.agents/skills/` |
| Claude Code | `--agent claude` | `~/.claude/skills/` |
| Google Antigravity | `--agent antigravity` | `~/.gemini/config/skills/` |

The default and `--agent all` cover all three clients. For compatibility,
`--agent both` still selects Codex and Claude Code only. The JSON status map
includes one key per selected client. A value of `current` means every
bundled skill is current. `doctor --agents` reports each asset separately and checks
project guidance/context. Missing credential registration is distinct from skill
installation; installing instructions does not enroll a project in the vault.

`--project` installs a separately managed block for each skill in the verified
checkout's AGENTS.md and CLAUDE.md. New project templates include identical blocks.
With `--agent antigravity --project PATH`, only AGENTS.md is updated.
The local Antigravity app, CLI and IDE share the [Google skill directory](https://antigravity.google/docs/skills/)
and read [AGENTS.md rules](https://antigravity.google/docs/rules/). The app and CLI
prefer this directory over the shared Codex location. Local installation does
not distribute skills to remote agents.

For existing projects, run installation explicitly for each intended checkout;
ordinary discovery does not edit repositories. Repeat installation after an upgrade
to refresh unedited blocks. Unrelated project instructions and permissions remain
intact, and the exact `CLAUDE.md -> AGENTS.md` sibling alias is preserved.

Edited/unmanaged skill files, edited managed blocks and unsafe aliases are not
overwritten. Inspect and reconcile custom guidance deliberately; repair is not a
force-overwrite operation. Keep project-specific preview commands and data-retention
requirements rather than replacing them with generic defaults.

The VM skill also installs [a qcow2 overlay creator](projects.md#new-fedora-overlays-on-amd)
beside `SKILL.md` for each client. It handles Fedora's incompatible mcelog
service on AMD hosts. Version 5 pairs `create-overlay.py` with a private
`.devkit-overlay.json` containing the version and SHA-256 digest. Installation
checks both files and both manifests before changing the VM skill.

After an interrupted installation, run `devkit agents skills repair` and
check `devkit agents skills status --json` before using the helper. Repair can
finish a missing manifest for an exact copy of the bundled helper or the
original version 4 helper. It preserves unknown scripts and local edits.
If a directory or symlink blocks the manifest path, inspect and resolve that
conflict before retrying.

Start new agent sessions after installation to refresh discovery. Installed-file
checks prove distribution, not that an already-running session has loaded new skills.
The managed project blocks direct relevant tasks to the corresponding skill.

Project onboarding covers both isolated previews and registering an existing stack;
these have different lifecycle/data permissions. External-secret guidance covers
Devkit tokens and native OpenBao without giving applications host administration.
See [practical scenario checks](agent-scenarios.md) for repeatable requests,
acceptance criteria and the distinction between distribution and live agent checks.

See [Previews](previews.md), [Project recipes](projects.md), [Host setup](setup.md),
and [Development secrets](secrets.md) for the command and configuration contracts.

## Worktree placement and cleanup

The projects skill directs agents to keep new worktrees and archives outside
`projects_dir` and to [review cleanup](projects.md#clean-up-a-branch-or-project)
before Git releases a checkout. Agents ask which VMs to save, verify all selected
containers and finish pending secret retirement after Git releases the branch.
Refresh managed skills on each client and project blocks in existing checkouts
using the installation commands above. Existing paths and harness settings stay
unchanged.

## Structured operations for all clients

The project, preview, VM and troubleshooting skills now prefer `project validate`,
`context`, `ls --json`, `doctor [--agents] --json`, rebuild plans/recovery and VM
restart dry runs. The same versioned catalog and managed project blocks serve all three
clients; installation/repair still preserves edited assets and blocks.

New report modes return one JSON object with `schema_version: 1`, `command`,
`complete`, `data` and sorted `checks`. Each check has stable `code`, `status`,
`target`, `message` and optional remediation. Status is `ok`, `warn`, `fail` or
`skip`. Exit 0 means a complete result without failed checks; 1 means failure or
required unavailable evidence; 2 means invalid invocation. Host doctor preserves
warning success, while agent doctor retains its failure on non-current guidance.
Doctor messages are safe projections; raw detail/source strings are not serialized.
Existing `vms --json`, secret and skill-status formats are unchanged.

Inspect completeness and failed checks before using the data. A report never
provides durable mutation authority. Use exact IDs and revalidate at execution.
Rebuild's data-retention boundary and private recovery process are described in
[previews](previews.md#inspect-and-rebuild-a-live-preview); VM unknowns are described
in [projects](projects.md#read-only-project-validation-and-context).

The sixth skill routes operator tasks separately from project credentials. Exact
preview logs, check, projects/containers/resources and history/shares/GC reports are
covered by the updated workflow skills. Raw logs are not sanitized metadata; `check`
is host-only primary-route evidence and never proves an authenticated user session.
