# Devkit review fixes — design v1

Proposed 2026-12-11 against local main at `e781656`. [Implementation plan](2026-12-11-review-fixes-v1.md) · [Proposed ADR 21](../adr/0021-cleanup-ownership-and-dashboard-reads.md)

## Purpose and scope

Protect retained preview data and other hosts' shares, limit sensitive diagnostic
output, make preview selection deterministic and bound the work of an active
dashboard. This is a new repair effort. The completed agent operations and CLI
expansion plans remain historical records. The review numbers below refer to the
ten findings from 11 December. The stale Git test is tracked separately.

The review used disposable Git repositories, a mock Cloudflare service and Go test
seams. It demonstrated erroneous selections and command sequences. No actual
customer volume loss, remote deletion or credential exposure was observed.
Performance evidence counts subprocesses, not production latency.

## Approaches

A narrow patch to each caller would leave inconsistent ownership checks between
dry run, dashboard and apply. A single background inventory for every command
would make decisions depend on stale state and a running server. Use shared,
tested decision functions for destructive paths and a separate, short-lived
cache for dashboard reads. Keep direct fresh checks for every privileged action.
Deliver each change with its own regression test so the cleanup fixes can ship
before the performance work.

## Cleanup guarantees

- **#1 — GC.** Distinguish present, confirmed removed and unknown. Git's prunable
  marker alone is insufficient. A locked checkout, an existing path, an inaccessible
  parent, an unexpected filesystem error or contradictory evidence never authorizes
  removal. For an exact recorded path require a complete Git inventory, no live
  membership and confirmed absence from an accessible parent. Preserve the legacy
  branch fallback only with complete evidence and no matching branch. Keep
  unidentifiable reviews. Repeat the decision after acquiring the preview lock and
  before unshare or destroy. A changed target stops the batch with partial outcomes.
  Use the same evidence for the dashboard's orphan count and live rebind decisions.
- **#2 — Share ownership.** Keep the machine naming convention and add an immutable
  per-installation identifier to newly created tunnel names, DNS comments and
  connector labels. Compare complete identity and resource bindings. Ordinary
  inventory, doctor and dry runs must not create an identity. A copied state
  directory is not a way to provision a second host. Preserve identity on same-host
  upgrades. If ownership cannot be proven, skip remote mutation and report why.
- An existing legacy connector may end on schedule. Remove its exact local
  connector and public URL as today. For remote cleanup require matching local
  IDs plus the exact legacy tunnel name, hostname, CNAME target and machine comment.
  Do not auto-adopt or sweep uncorroborated legacy resources. Report them for
  operator reconciliation. Block ambiguous extension or DNS reuse. Do not silently
  extend exposure while upgrading. Retain the ten-minute orphan grace period.
  Older sweepers sharing an account must be upgraded or quiesced first because
  they still apply prefix matching.
- **#10 — Cleanup outcomes.** Listing failure cannot authorize deletion. Preserve
  successful removals, surface every failed deletion with safe context and return
  failure for incomplete sweeps. Retry from fresh facts. Never replay a completed
  removal to repair reporting. Continue the scheduler after errors.

## Dashboard boundary

- **#3 — Diagnostics.** Keep anonymous inventories, Markdown reads, summary metrics
  and metadata-only history. Require the existing dashboard session for preview and
  registered-container details and logs, including follow. A host without a web
  password offers inventory only for these views. Check before discovery and keep
  ownership checks after login. Limit follow sessions, close on expiry, and clear
  cached diagnostic content on sign-out or session failure. The UI must explain
  why a read is unavailable without replaying it automatically.
- Stop collecting host process arguments. Retain process name and resource
  counters. Omit raw container command, entrypoint, arbitrary labels, health
  command/output and unapproved environment values even when authenticated.
  Keep safe identity, status, routes and selected diagnostic fields. Raw application
  logs remain sensitive by design. Do not store them in events or jobs.
- Persist safe failure summaries. Dashboard history must safely project both old
  and new records, including rotated history. Preserve newest-first ordering,
  filters and outcomes. Keep existing human CLI history locally readable and
  structured CLI history metadata-only. No automatic rewriting of historical files.
- **#5 — Jobs.** Bound retained output in both processes, preserve absolute byte
  offsets and signal gaps. Publish final errors before completion. Enforce an
  execution deadline independent of the requesting browser, clean up finished
  jobs while idle and keep target exclusion until children exit. Never retry
  mutations automatically after timeout. A timed-out operation may be partial.
- **#6 — Probes.** Carry request cancellation through nested Git/Docker reads,
  including registration and discovery. Keep short provider budgets within the
  browser deadline. Reject incomplete structured output. Bound log snapshots by
  bytes and time, surface Docker errors and cancel follow on disconnect. Keep
  intentionally streaming CLI and interactive execution semantics.
- **#4 — Polling.** Share successful immutable read results inside one server.
  Preserve independent endpoint failure states, global counts and manual refresh.
  The reference fixture is a single clean repository with tracked origin, no
  containers and stub host facts. Overview, projects and containers together
  previously issued 26 Git commands, including three status calls, and two host
  inventories. Target at most 18 Git calls, one status and one host inventory on
  a cold refresh. Concurrent equivalent readers must share the work. Compare
  counts under identical conditions and record elapsed time separately.

## Preview identity and build guarantees

- **#7 — Creation.** A new preview with build services cannot be considered
  resumable until the explicit build succeeds. Preserve failed attempts for safe
  retry with the same preview identity and media allocations. An interrupted or
  failed build blocks ordinary start. A retry of live must build before up. A
  successful build followed by failed startup may resume. Preserve old saved
  previews, review image pins and existing rebuild recovery rules.
- **#8 — Rebuild.** Every build service receives a distinct temporary tag within
  its operation, including names with the same normalized or shortened spelling.
  Pin independently resolved image IDs. Equal image contents remain legal.
  Recovery consumes the recorded candidate without regenerating tags.
- **#9 — Exec.** Resolve one current live preview for the exact Git common
  directory, checkout, project and branch or detached identity. Require a unique
  running service and recheck its full ID immediately before execution. Stop on
  conflict, ambiguity or missing proof. Never switch containers implicitly.
  Keep service selection, interactive terminal, host UID/GID and exit status.

## Delivery and limits

The Git acceptance test must compare generated Claude guidance with the current
embedded template, retaining the AGENTS reference, managed blocks, notes and
subsequent document tests. Retain Go standard library only, Vue and the committed
embedded dashboard. No new privileges, automatic cleanup migrations, general job
framework, change to secrets API clients, live rollout or destructive host tests.
Numerical limits and the diagnostic access change are proposed implementation
defaults. Record materially changed requirements as a new version.
