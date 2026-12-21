---
name: devkit-previews
description: Use when developing, testing, reviewing, starting, stopping, rebuilding, sharing or cleaning up Devkit previews, branches or projects.
---

# Devkit previews

Operate on the intended checkout and preview. Preserve its data and report the
actual runtime, URL and commit that were verified.

For worktree placement and branch or project cleanup, use devkit-projects.
Keep new agent worktrees and archives outside `projects_dir`. Start with
`devkit project cleanup --branch NAME --json` or the explicit whole-project
`--all` scope. Stopping retains exited containers. Removal deletes data.
Preview GC alone cannot clean up registered guests or retire secrets.

## Establish the target

Read the project's AGENTS.md/CLAUDE.md and recipe (`devkit.json`, or legacy
`devbox.json`). Existing project-specific commands and user constraints still apply.
Before changing a runtime, check:

```sh
git rev-parse --show-toplevel
git status --short
devkit context --json
devkit ls --json
devkit history -n 10 --json
```

Match the checkout, preview identity and mode. Run lifecycle commands inside the
owning repository. When multiple previews match, select the explicit intended ID;
do not guess or operate on another worktree's environment. Git and the user's agent
tools own worktrees and commits; devkit does not create/delete worktrees or authorize
commits, merges or pushes in existing projects.

## Develop and verify

- Use `devkit live` to start/resume the current checkout's preview when development
  work authorizes it. Honor instructions to leave existing runtimes unchanged.
- Run project tests and tools through `devkit exec <command>`, or
  `devkit exec -s SERVICE <command>` for another service. Use the project's documented
  commands. Do not bypass devkit with host application processes or raw Compose.
- Read bounded output with `devkit logs --preview PREVIEW --tail 200 --since 10m`
  and optional `-s SERVICE`. Exact owned live/review IDs work with retained stopped
  containers too; removed logs cannot be recovered. Omit the selector only for the
  current live preview. Raw application logs can contain credentials; redact them.
  Do not leave `logs -f` running in a finite task. Use devkit-troubleshooting for failures.
- Use `devkit check PREVIEW --json` for bounded host-side primary-route evidence.
  It verifies configured private peers and TLS, never follows redirects, and sends
  no credentials. Redirects/auth challenges and absent health checks are warnings,
  not application proof. Inspect failed checks and completeness; verify application
  behavior and remote-client routes separately.
- A live preview mounts source, but reload behavior belongs to the application's
  development server. Resuming an existing preview does not rebuild images or reread
  its saved rendered Compose configuration. Dockerfile, dependency or recipe edits
  need `devkit rebuild PREVIEW --json` to inspect supported changes. Apply an authorized
  rebuild with `--yes`; it retains storage and the URL, while new app code can still
  migrate data. It runs Compose builds, not project hooks. A stopped preview stays
  stopped. Storage/topology/network changes and active shares block rebuilding;
  handle those as explicit migration work. Never destroy volumes to refresh code.
- If rebuild is interrupted or unhealthy, inspect `devkit rebuild PREVIEW --recover
  --json`. An authorized `--recover --yes` retries the same built candidate without
  rebuilding. Do not clear recovery records, rerun hooks, or guess a rollback.
  Exact graceful stop remains available; ordinary start/resume is blocked until
  recovery completes. Input drift requires manual compatibility review.

## Review, share and publish

For handoff, confirm the intended changes are committed under the user's Git
authorization, then use `devkit review HEAD` (or an explicit commit). Review builds
from that commit; uncommitted changes are not included. Repeating the same review
resumes its existing artifact. Verify health and relevant behavior, then report the
preview URL, full commit SHA, checks performed and any limitations.

Public sharing and team publishing need explicit authorization unless already
given. `devkit share PREVIEW --hours N` exposes that preview publicly; prefer a
review preview, choose an appropriate expiry, and report the public URL and expiry.
For a custom label, use `devkit share PREVIEW --host team-demo --hours N`.
Sharing, unsharing and expiry update the web service and services labeled
`devkit.share.public-url: "true"`. Expect recreation as their runtime environment
changes. Verify the reported share URL in a fresh browser and check a representative
API response, such as an unauthenticated session endpoint, for the expected status
and content type. When split DNS is in use, check the exact same-domain share
hostname through the LAN proxy and through public DNS if both paths matter. `devkit unshare PREVIEW` ends the share.

`devkit publish COMMIT` uses an existing reviewed image and the project's publish
hook. Verify the adapter exists and the destination is intended. Do not rebuild a
different image and call it the reviewed artifact, or claim success from a missing
adapter. Use devkit-secrets for credentials; never print secret values.

## Lifecycle and data

`stop`/`start` retain preview data. `destroy` deletes disposable named volumes;
`gc --yes` destroys orphaned previews; `prune --yes` affects host-wide build cache
and unused images. Use dry runs where available, identify exact targets/data, and
obtain destructive-action authorization when it is not already explicit. A failed
health check alone does not authorize cleanup, public exposure or host repair.
VM lifecycle work belongs to devkit-vms; do not restart VMs as preview maintenance.

Use `devkit shares --json` for local connector observations, not a Cloudflare audit.
Inspect `devkit gc --json` before an authorized `devkit gc --yes --json`. Apply reports
kept/destroyed/failed/not_attempted targets; retain exact partial results and resume
only unfinished work after inspecting failure. GC removes volumes of orphaned previews.
