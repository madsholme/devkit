# Devkit review fixes implementation plan — v1

> Implementation complete. See the [execution record](#execution-record) and
> [task file](2026-12-11-review-fixes-v1.md.tasks.json).

**Goal:** Resolve all ten review findings and restore the Git acceptance run without losing preview data or expanding control authority.

**Architecture:** Keep the existing Go CLI as the owner of mutations. Share fresh cleanup and target checks between callers. Bound and coalesce read-only work in the dashboard, with separate authenticated diagnostic handlers.

**Tech stack:** Go 1.27.1, standard library only, Vue 3, pnpm 10.33.0, Vitest, Playwright and Python 3.

**Spec:** [Review fixes design v1](2026-12-11-review-fixes-design-v1.md) and [ADR 21](../adr/0021-cleanup-ownership-and-dashboard-reads.md).

**Status:** Completed 2026-12-12. The review baseline was `e781656` and implementation started from the approved plan at `10a9c95`.

## Execution record

The user requested Superpowers and subagents for implementation. Independent
tasks ran concurrently in one dedicated worktree. The original task boundaries
and acceptance criteria below remain the checklist. The suggested commit
subjects were consolidated because the Go handlers, test seams and Vue clients
changed together. Actual implementation commits are listed here.

- `d292880` corrected the Git template contract. `e83623f` reduced Python
  startup costs in bootstrap test doubles after the host exceeded their
  ten-second deadline. The deadline and installer assertions stayed intact.
- `c95bf6f` implemented the Go changes and regression fixtures. `0415bfe`
  delivered the dashboard and generated assets together.
- `880d076` bounded project creation identity queries. `ce10545` resolved the
  remaining GC source conflict. The final review checked both corrections.

**Verified code revision** `ce10545`. Go 1.27.1 passed formatting, vet, the
race suite and a Linux ARM64 cross-build. The race run passed 424 top-level
tests. Four entries skipped direct invocation. The deadline helper ran as a
child process. The guided setup, vault terminal and OpenBao runtime fixtures
were outside this run. The six mock bootstrap tests, 42
Vitest tests, Vue type check, reproducible production build and 42 Playwright
tests passed. Git acceptance exercised real local remotes and the dashboard
CLI child. Isolated rootless Docker exercised live and review previews, Traefik
bridge routing, exec, GC, rebuild recovery and existing-container registration.
The rebuild fixture checks HTTP every 500 ms within its original four-second
budget so it gets multiple samples under load. All failure assertions remain.

**Inventory results** on the clean tracked fixture were 26 Git commands including
three status calls and two Docker scans before the change (1.203 s). After the
change, a single refresh used 11 Git commands including one status and one
Docker scan (0.476 s). Two simultaneous refreshes together used the same
11 / 1 / 1 (0.423 s). These are individual samples under variable host load.
The regression gate is on counts.

**Limits** Cloudflare tests used a fake API. Verification did not contact a
real Cloudflare account, change DNS, request ACME certificates, operate a live
VM or production vault, restart the deployed service or roll out the changes.
The Docker fixture used test TLS. Follow the [share upgrade order](../shares.md#upgrading-hosts-that-share-an-account)
before rolling out to hosts sharing an account.

## Global constraints

- Use a dedicated checkout, preserve the preview then media lock order and unfinished rebuild guards, retain devbox.json and DEVBOX compatibility and keep the Go standard library dependency boundary.
- Keep discovery read-only. Never use cached data to authorize a read of protected content or a mutation. Preserve full-ID, repository, session and registration checks. Preserve independent endpoint failures, CLI text/JSON semantics, safe history, secret isolation and partial outcomes.
- Use disposable home, config, state, repositories and local provider doubles. Never use a real Cloudflare account, production vault, managed VM or deployed dashboard for tests. Keep generated web/dist with source changes. No service restart or live rollout in this plan.
- Respect task dependencies and regression criteria. The named checks below describe the intended coverage. Some failures were demonstrated with separate smaller tests before consolidation. The complete suites cover the final integrated changes.
- Keep this version for progress updates. Archive and replace it on a material design change. Record what changed and why.

## Review focus

1. A checkout becomes inaccessible between selection and apply. It must survive without even an unshare attempt (T1).
2. A neighboring hostname, renamed machine, old connector or overlapping sweep must never transfer ownership (T2–3).
3. Old history, expired sessions and delayed responses must not disclose diagnostic content (T4, T9).
4. Build failure, normalized names and reversed Docker order must not silently change which code runs (T5–7).
5. A slow client, process failure or concurrent invalidation must neither strand work nor grant stale authority (T8–10).

## Sequence and file responsibilities

| Task | Review | Deliverable | Requires |
|---|---|---|---|
| 1 | #1 | Guard GC against uncertain worktree state | — |
| 2 | #2 | Bind shares to an exact installation | — |
| 3 | #10 | Report incomplete orphan cleanup | T2 |
| 4 | #3 | Require sign-in for diagnostics and limit history | — |
| 5 | #7 | Retry incomplete initial builds | — |
| 6 | #8 | Make rebuild image tags unique | — |
| 7 | #9 | Resolve exec against the exact live checkout | — |
| 8 | #5 | Bound dashboard jobs and output | T4 |
| 9 | #6 | Cancel dashboard probes and bound log reads | T4 |
| 10 | #4 | Share inventory work between dashboard readers | T9 |
| 11 | Git test | Repair the Git acceptance contract | — |
| 12 | All | Verify the complete repair series | T1, T2, T3, T4, T5, T6, T7, T8, T9, T10, T11 |

File groups in braces expand to individual paths. The task file lists the planned files in full. The execution record and commit diffs identify the delivered files.

### Task 1: Guard GC against uncertain worktree state

**Goal:** P0 · #1. Require confirmed absence before offering or applying GC.

**Files:**
- Update `cmd/devkit/{repo,operational_reports,overview,preview,devkit_test,operational_reports_test}.go`
- Update `docs/previews.md`
- Update `tests/runtime_acceptance.py`

**Acceptance Criteria:**
- [x] Unknown sources stay kept with a warning in text and JSON. No false orphan or live rebind. A previously planned target that changes fails before unshare and leaves later targets not_attempted.
- [x] Confirmed removed live and review fixtures remain collectible. Keep legacy deletion coverage, lock and recovery tests and the surviving preview's data.

**Evidence** Real Git fixtures cover locked, inaccessible, silently omitted and replaced paths. Conflicting saved services and retained Docker sources block GC. Both mutation boundaries and partial outcomes are tested. Docker confirmed survivor data retention.

**Verify:** `go test ./cmd/devkit -run 'GC|Worktree|Rebind' -count=1` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestGCSourceEvidence** — Use a real linked checkout and injected stat failures for root-safe CI. Cover permission loss, I/O failure, inaccessible ancestors, dangling links, locked/prunable rows, a present replacement directory, a truly removed checkout and legacy branch-only labels. Change access between plan and apply.

```go
if got.Outcome != "kept" || removed != 0 || unshared != 0 { t.Fatal(got) }
```

- [x] Run `go test ./cmd/devkit -run '^TestGCSourceEvidence$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Add `gcSourceState(labels map[string]string, inventory worktreeEvidence) (path, state string)` in gc_source.go. Define `worktreeEvidence` with complete-list status and per-path records. Retain raw Git registration, lock, prunable and probe errors separately from filtered worktrees. Parse NUL-delimited Git records for this decision. Check absolute paths with Lstat and accessible parent evidence. Preserve unknown evidence for legacy branches. Use the classifier in planGC, locked applyGC and overview. Guard the previous path before live rebind.
- [x] Run verification, inspect the diff and record evidence. Commit as `Require positive worktree removal evidence for GC`.

### Task 2: Bind shares to an exact installation

**Goal:** P0 · #2. Keep remote changes within the proven installation and preview.

**Files:**
- Update `cmd/devkit/{share,cloudflare,doctor,share_test,history_test}.go`
- Create `cmd/devkit/share_owner.go`
- Update `docs/shares.md`
- Update `docs/setup.md`
- Update `AGENTS.md`

**Acceptance Criteria:**
- [x] Foreign and ambiguous resources receive zero mutations. New owners survive restart and hostname changes. Doctor is read-only. Missing identity never grants rights to old resources.
- [x] Owned shares still create, extend and expire. Verify legacy expiry, blocked uncertain reuse, rollback of just-created IDs, ten-minute grace, busy locks and fresh connector protection. Document mixed-version upgrade and identity retention.

**Evidence** The fake Cloudflare API covers overlapping hosts, exact account, zone, connector and resource identity, missing owners, concurrent creation, rollback, extension and legacy expiry.

**Verify:** `go test -race ./cmd/devkit -run 'Share|Sweep|Expire|Expiry|Tunnel|Cloudflare' -count=1` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestShareOwnerIsolation** — Extend fakeCloudflare with exact record lookup. Model two installations with overlapping or identically shortened machine names, same preview, an old healthy foreign tunnel, changed DNS targets, local extension in flight and missing/corrupt identity. Include concurrent first use and an unchanged legacy connector.

```go
if cf.called("DELETE /accounts/acct/cfd_tunnel/foreign") != 0 { t.Fatal("foreign tunnel touched") }
```

- [x] Run `go test ./cmd/devkit -run '^TestShareOwnerIsolation$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Implement `loadShareOwner(create bool) (shareOwner, error)` in share_owner.go. Define `shareOwner` with installation ID, machine, account and zone. Persist original machine slug and 16 random bytes as 32 lowercase hex digits in owner-only `stateDir()/shares/owner.json` using private file helpers and serialized creation. Reject mismatched account or zone. Only explicit new sharing creates it. Use `devkit-<machine>-<id>-<preview>`, `devkit share <machine> <id>` and an owner label. Require exact parsed name and ID, account/zone binding, DNS type, comment, host and target where applicable. Use the design's stricter legacy rule. Apply checks to reuse, extension, expiry, unshare, rollback and sweep. Serialize sweep against changes with a nonblocking installation lock acquired after any preview lock. Sweep never takes a preview lock. Re-read local connectors and remote candidates before deletion. Keep exact local shutdown possible when remote checks fail.
- [x] Run verification, inspect the diff and record evidence. Commit as `Bind share cleanup to the owning installation`.

### Task 3: Report incomplete orphan cleanup

**Goal:** P0 · #10. Return partial results and actionable failures to CLI and scheduler.

**Files:**
- Update `cmd/devkit/{share,cloudflare,server,share_test,history_test}.go`
- Update `docs/shares.md`

**Acceptance Criteria:**
- [x] Partial success remains visible with a nonzero CLI result. Listing failure performs zero deletes. The scheduler reports errors and continues.
- [x] A second pass retries only proven remaining work. History has no duplicate successes, token or provider payload.

**Evidence** Incomplete inventories, denied DNS or tunnel deletion, connector races, later retries, scheduler continuation and busy lifecycle locks have regression tests.

**Verify:** `go test ./cmd/devkit -run 'Sweep|Share|Expired|History' -count=1` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestSweepPartialFailures** — Make the fake deny one DNS deletion and one tunnel removal alongside a success. Separately fail a listing and simulate a truncated list. Check the subsequent retry against fresh inventory.

```go
if err == nil || len(removed) != 1 { t.Fatal(removed, err) }
```

- [x] Run `go test ./cmd/devkit -run '^TestSweepPartialFailures$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Keep `sweepOrphans(cfg shareConfig, grace time.Duration) ([]string, error)`. Check both inventories before mutation. Follow pagination or explicitly reject incomplete results. Collect independent safe per-resource errors with `errors.Join`, associate dependent steps and retain successes. Propagate through cleanShares and reapLoop. Record each failed sweep once per reporting path without raw provider errors.
- [x] Run verification, inspect the diff and record evidence. Commit as `Surface partial share cleanup failures`.

### Task 4: Require sign-in for diagnostics and limit history

**Goal:** P1 · #3. Protect privileged reads and remove command text from shared metadata.

**Files:**
- Update `cmd/devkit/{server,resources,overview,history,run,operational_reports,web_test,history_test,container_projects_test,devkit_test}.go`
- Update `frontend/src/{dashboard.ts,types.ts,views/HistoryView.vue,views/PreviewsView.vue,components/ContainerControls.vue,components/DetailsPanel.vue,components/SystemPanel.vue}`
- Update `frontend/tests/{fixture-server.mjs,dashboard.spec.ts,projects.spec.ts,previews-desktop.spec.ts,previews-mobile.spec.ts}`
- Update `tests/existing_containers_acceptance.py`
- Update `web/dist/`
- Update `docs/dashboard.md`
- Update `docs/testing.md`
- Update `README.md`
- Update `AGENTS.md`

**Acceptance Criteria:**
- [x] Anonymous summaries, counts and documents work. Both detail/log selectors return 401 before lookup without a session. Signed-in authorized reads work and revoked or ambiguous ownership is refused.
- [x] No synthetic marker in persisted new failures, shared history, resource or detail responses. Existing raw log text is only available to authenticated viewers. Preserve useful safe error text and CLI history ordering.

**Evidence** Anonymous, expired and revoked diagnostic reads are denied. Go and browser fixtures cover sign-out, stale responses, argument omission, historical metadata and failure redaction. The existing-container runner checked a real registration and revocation.

**Verify:** `go test ./cmd/devkit -run 'Dashboard|Detail|Mask|History|Session|Log|Expiry' -count=1 && pnpm --dir frontend test && pnpm --dir frontend build && pnpm --dir frontend test:ui` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestDashboardDiagnosticAccess** — Check anonymous, missing-password, expired and signed-in requests for both selectors and follow. Plant synthetic markers in a failed hook, old rotated history, health output, arguments, labels and environment URLs. Exercise closing and signing out during a delayed response. Move authenticated assertions in the existing-stack runner after login, retaining anonymous denial and revoked-registration tests.

```go
if rec.Code != http.StatusUnauthorized || calls != 0 { t.Fatal(rec.Code, calls) }
```

- [x] Run `go test ./cmd/devkit -run '^TestDashboardDiagnosticAccess$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Check `signedIn` in server.go before resolving logs/details. Preserve fresh registeredContainer and preview ownership checks. Use `dashboardHistory(events []event) []historyEventView` with existing actor normalization and newest-first order. Remove raw argument collection in resources.go. In run.go and history.go project safe operation names, exit status and approved messages only, including wrapped errors. In containerDetailsView exclude arbitrary commands, labels and health text. Mask values by default, allow only explicitly safe names `MODE`, `TZ` and `DB_HOST` with simple non-URL values, retain existing secret masking. Update Vue types, filters, controls and session handling. For follow streams enforce per-minute session checks and a 15-minute limit, completed with T9. Clear in-flight reads and buffers on auth loss. Rebuild embedded assets.
- [x] Run verification, inspect the diff and record evidence. Commit as `Protect dashboard diagnostics and sanitize history`.

### Task 5: Retry incomplete initial builds

**Goal:** P1 · #7. Reserve normal resume for successful initial builds and compatible existing previews.

**Files:**
- Update `cmd/devkit/{preview,media,preview_lock,preview_rebuild,share,devkit_test,preview_rebuild_test}.go`
- Update `tests/runtime_acceptance.py`
- Update `docs/previews.md`

**Acceptance Criteria:**
- [x] Failed build cannot reach up via start or live until successful retry. Retry retains the allocated ports and data. A successful build followed by failed up resumes without rebuilding.
- [x] Preserve legacy resume, no-build startup, review pins and pending rebuild restrictions. Test cleanup of pending state and no extra leases.

**Evidence** Initial-build fixtures cover plain and media retries, unchanged identity, corrupt or missing evidence, code changes during build and legacy resume.

**Verify:** `go test ./cmd/devkit -run 'LiveBuild|Preview|Media|Rebuild|Share' -count=1` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestLiveBuildRetry** — Extend the new-preview fixture to fail the first build with a stale image available. Exercise start, live retry, crash at publication, failed up after successful build, media allocation, and an older unmarked saved preview.

```go
if strings.Join(calls, " ") != "build build up" { t.Fatal(calls) }
```

- [x] Run `go test ./cmd/devkit -run '^TestLiveBuildRetry$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Add a private `initial-build.pending` file alongside compose.json. Write atomically under lock before publishing a new build-bearing model. Bind it to common directory, preview, source identity and model digest. Coordinate both savePreviewCompose branches and leases. On exact live retry rebuild the saved model once per attempt, clear only after success, then run up. Reject changed or incomplete evidence with recovery instructions. Guard start, rebind, share and rebuild against pending state. Keep exact stop, unshare and confirmed destruction available. Clean only the matching marker on destroy. Handle an interrupted first save without mistaking partial state for success.
- [x] Run verification, inspect the diff and record evidence. Commit as `Track unfinished initial preview builds`.

### Task 6: Make rebuild image tags unique

**Goal:** P1 · #8. Preserve a distinct build reference for every service.

**Files:**
- Update `cmd/devkit/{preview_rebuild_apply,preview_rebuild_test}.go`
- Update `docs/previews.md`

**Acceptance Criteria:**
- [x] Distinct references fit tag length limits, pins follow the correct service and identical image contents remain valid.
- [x] Recovery reuses recorded pins without a build or new tags. Stopped previews remain stopped.

**Evidence** Tag tests cover normalized and shortened names, equal and differing image IDs and recovery. Docker verified healthy apply, failure, explicit recovery and stopped staging.

**Verify:** `go test ./cmd/devkit -run 'Rebuild' -count=1` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestRebuildServiceTags** — Capture staged tags before the mocked build. Include api-v2, api_v2, case variants and long equal prefixes. Return a different image ID per tag and also test equal content IDs.

```go
if tags["api-v2"] == tags["api_v2"] { t.Fatal(tags) }
```

- [x] Run `go test ./cmd/devkit -run '^TestRebuildServiceTags$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Add `rebuildTag(preview, nonce, service string) string` in preview_rebuild_apply.go. Keep the operation nonce and bounded slug. Append `digest(service)[:16]` over the original name and reject duplicate generated references before saving or building. Resolve each service's image independently.
- [x] Run verification, inspect the diff and record evidence. Commit as `Disambiguate staged image tags by service identity`.

### Task 7: Resolve exec against the exact live checkout

**Goal:** P1 · #9. Eliminate first-match container selection.

**Files:**
- Update `cmd/devkit/{preview,preview_observe,preview_observe_test,devkit_test}.go`
- Update `tests/runtime_acceptance.py`
- Update `docs/previews.md`
- Update `README.md`

**Acceptance Criteria:**
- [x] Order never changes the chosen current target. Any ambiguity or drift aborts before execution. Missing legacy evidence gives a clear diagnostic.
- [x] Keep CLI logs' stopped/review support unchanged. Preserve exec TTY, UID/GID, stdin and child exit code.

**Evidence** Selection tests cover ownership, service ambiguity, checkout drift and whitespace. Docker verified live versus review, stdin, UID/GID and exit code 23. Interactive TTY handling was inspected in code.

**Verify:** `go test ./cmd/devkit -run 'Exec|PreviewObserve|PreviewLogs' -count=1` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestExecExactLiveTarget** — Reverse Docker order for two branches using one checkout. Cover foreign clones, duplicate services, detached HEAD, stopped targets, absent identity, recreated full IDs and checkout changes between reads.

```go
if err == nil || execCalls != 0 { t.Fatal("ambiguous target executed") }
```

- [x] Run `go test ./cmd/devkit -run '^TestExecExactLiveTarget$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Replace the first-match path with `resolveExecTarget(ctx context.Context, root, common, service string) (string, error)`. Share pure matching with selectObservedService. Match managed live rows to canonical checkout, common directory, project and liveIdentity, excluding share connectors. Require one preview and one running full ID. Re-read repository identity and resolve again immediately before Docker exec. Bound lookup separately from the interactive command. Preserve explicit service names and current default web service.
- [x] Run verification, inspect the diff and record evidence. Commit as `Require an exact live service for exec`.

### Task 8: Bound dashboard jobs and output

**Goal:** P2 · #5. Limit per-job and aggregate memory and guarantee terminal status.

**Files:**
- Update `cmd/devkit/{actions,server,web_test}.go`
- Create `cmd/devkit/jobs_test.go`
- Update `frontend/src/{dashboard.ts,components/DashboardDialogs.vue}`
- Update `frontend/tests/{fixture-server.mjs,dashboard.spec.ts}`
- Update `web/dist/`
- Update `docs/dashboard.md`

**Acceptance Criteria:**
- [x] Memory stays bounded, old cursors signal truncation exactly when necessary and completion includes the final error. Closing a dialog detaches polling only.
- [x] Idle cleanup releases expired buffers. Active jobs retain target locks until reaped. Timeout reports possible partial work without force-stopping managed resources or replaying operations.

**Evidence** Race tests cover bounded UTF-8 output, gap cursors, expiry, saturated jobs, final errors, deadline and residual child cleanup. Browser tests cover gaps and sign-out.

**Verify:** `go test -race ./cmd/devkit -run 'Job|Actions|Shutdown' -count=1 && pnpm --dir frontend build && pnpm --dir frontend test:ui dashboard.spec.ts` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestJobBounds** — Write beyond the cap in one chunk and many chunks, split UTF-8 characters, poll from stale and current offsets, close the browser, finish with an error and advance a fake clock with no new jobs. Use a disposable child process for deadline tests.

```go
if len(retained) > 1<<20 || !gap || next != total { t.Fatal(len(retained), gap, next) }
```

- [x] Run `go test ./cmd/devkit -run '^TestJobBounds$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Give job.Write a 1 MiB rolling tail. Implement `since(offset int64) (output string, next int64, done, ok, truncated bool)` using absolute byte offsets, retaining partial UTF-8 until complete. Add truncated to /api/job. Bound client text to 1 MiB with a visible gap indicator. Publish failure text and done under one lock. Retain at most 32 finished jobs, expire after one hour with a minute ticker tied to service lifetime, and limit active jobs to eight without evicting running targets. Bound runAction with a 30-minute default and respect longer declared lifecycle budgets. Use process groups, graceful cancellation and bounded waits. Handle nested process groups explicitly and preserve graceful stop semantics.
- [x] Run verification, inspect the diff and record evidence. Commit as `Bound dashboard job output and lifetime`.

### Task 9: Cancel dashboard probes and bound log reads

**Goal:** P2 · #6. Bound backend work even when a provider stalls or a reader disconnects.

**Files:**
- Update `cmd/devkit/{server,overview,projects,resources,repo,docker,git_control,container_projects,container_inventory,preview_logs,preview_observe,actions,web_test}.go`
- Create `cmd/devkit/dashboard_reads.go`
- Create `cmd/devkit/dashboard_reads_test.go`
- Update `frontend/src/dashboard.ts`
- Update `frontend/tests/{fixture-server.mjs,dashboard.spec.ts}`
- Update `web/dist/`
- Update `docs/dashboard.md`

**Acceptance Criteria:**
- [x] Timeout, overflow and process failures do not produce successful partial JSON or a successful error log. Cancellation releases pipes, processes and waiters.
- [x] Keep Docker-independent projects, normal streaming, both selectors, signed-in ownership rechecks and existing CLI bounds. No new timeout on interactive exec.

**Evidence** Probe tests cover overflow, cancellation, nested registration, project creation, documents, host facts and log streams. Browser tests cover oversized unfinished lines and snapshot failures.

**Verify:** `go test -race ./cmd/devkit -run 'Dashboard|Container|Project|PreviewLog|Resource' -count=1 && pnpm --dir frontend build && pnpm --dir frontend test:ui dashboard.spec.ts` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestDashboardReadBudgets** — Simulate blocked Git/Docker commands, oversized output, failed Docker logs, a stream with no newline, client disconnect and session expiry. Check nested Git registration and independent project availability during Docker failure.

```go
if !errors.Is(ctx.Err(), context.Canceled) || runningChildren != 0 { t.Fatal(ctx.Err(), runningChildren) }
```

- [x] Run `go test ./cmd/devkit -run '^TestDashboardReadBudgets$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Add `dashboardCommand(ctx context.Context, maxBytes int, args ...string) (string, error)` using the observation buffer pattern with process cancellation and WaitDelay. Thread the request context through the dashboard read profile, worktrees, Git controls, Docker queries, host facts and registration. Keep background sampling under its own deadline. Use 15 s per inventory request, 5 s per provider command, existing tighter limits and 2 MiB per structured batch. Use separate snapshot and follow paths for both container selectors. Reuse previewLogWriter with 4 MiB and 8 s for snapshots. Return safe non-2xx errors before headers. For follow use request cancellation, bounded write deadlines, session rechecks at least every minute and a 15-minute stream limit. Limit browser lines plus unfinished text to 4 MiB and 5,000 lines. Show truncation or ended stream explicitly.
- [x] Run verification, inspect the diff and record evidence. Commit as `Propagate dashboard cancellation and bound log snapshots`.

### Task 10: Share inventory work between dashboard readers

**Goal:** P2 · #4. Reduce repeated Git and Docker reads without caching authority.

**Files:**
- Update `cmd/devkit/{server,git_control_test,dashboard_reads,dashboard_reads_test,projects,overview,git_control,container_inventory,container_projects}.go`
- Update `frontend/src/dashboard.ts`
- Update `frontend/tests/{dashboard.spec.ts,fixture-server.mjs}`
- Update `web/dist/`
- Update `docs/dashboard.md`
- Update `docs/testing.md`

**Acceptance Criteria:**
- [x] Meet the cold budget against the recorded 26/3/2 baseline. An overlapping second reader adds no duplicate probes for the same keys. Record both counts and time.
- [x] Errors are never cached as empty success. Authentication, registration, action planning, GC and lifecycle checks always fetch fresh evidence. Dashboard recovery and manual refresh still work.

**Evidence** TestDashboardInventoryCost, waiter and generation tests verify cold and overlapping budgets, cancellation, expiry, failed loads and invalidation. Browser tests verify refresh batching and unavailable status.

**Verify:** `go test -race ./cmd/devkit -run 'DashboardInventory|Project|Container|GitAction' -count=1 && pnpm --dir frontend test && pnpm --dir frontend build && pnpm --dir frontend test:ui` → exit 0, all selected checks pass.

**Steps:**

- [x] **TestDashboardInventoryCost** — Instrument the same clean, tracked repository via newGitRepo, projectHost, empty Docker rows and stubbed hostFactsFn. Count Git commands including gitControlCommand, status calls and hostContainers. Measure cold and concurrent requests, expiry, partial failures, invalidation while loading and one cancelled waiter.

```go
if gitCalls > 18 || statusCalls != 1 || hostScans != 1 { t.Fatal(gitCalls, statusCalls, hostScans) }
```

- [x] Run `go test ./cmd/devkit -run '^TestDashboardInventoryCost$' -count=1 -v` and confirm the reviewed failure before changing behavior.
- [x] Scope `newDashboardReads() *dashboardReads` to one handler. Share successful immutable Git membership, per-checkout status and Docker observations for two seconds. Coalesce in-flight requests with context-aware waiters, cancel when none remain, bound entries and discard obsolete generations. Share a porcelain v2 observation that preserves dirty, untracked and submodule semantics for display. Keep readGitSyncState fresh for mutations. Invalidate after every job, including failure, alongside VM invalidation. Bypass stale display data on manual refresh. Preserve independent API routes and counts. Keep raw Docker secrets out of retained snapshots.
- [x] Run verification, inspect the diff and record evidence. Commit as `Reuse bounded dashboard inventory observations`.

### Task 11: Repair the Git acceptance contract

**Goal:** P2 · Additional review failure. Match the shipped template and exercise the rest of the workflow.

**Files:**
- Update `tests/git_runtime_acceptance.py`

**Acceptance Criteria:**
- [x] Generated guidance matches the whole template, including the reference. The runner reaches its final PASS message with the remaining assertions intact.

**Evidence** The prior one-line assertion failed on the shipped template. Byte equality and a separate first-line check now pass through the final Git and document acceptance assertions.

**Verify:** `(set -e; d=$(mktemp -d); trap 'rm -rf -- "$d"' EXIT; go build -o "$d/devkit" ./cmd/devkit; HOME="$d" XDG_RUNTIME_DIR="$d" DEVKIT_GIT_BINARY="$d/devkit" python3 tests/git_runtime_acceptance.py)` → exit 0, final PASS line.

**Steps:**

- [x] **tests/git_runtime_acceptance.py** — Reproduce the existing one-line assertion failure with the unchanged runner and a temporary build. Locate the checked-in template relative to the script, independent of the working directory.

```python
assert (created/'CLAUDE.md').read_bytes() == (Path(__file__).resolve().parents[1]/'project-template'/'CLAUDE.md').read_bytes()
```

- [x] Run the verification command and confirm the reviewed failure before changing behavior.
- [x] Replace the obsolete equality assertion with the byte comparison above and a separate first-line check for `@AGENTS.md`. Keep managed guidance coverage in the existing Go catalog tests. Preserve note privacy, initial Git state, anonymous denial and document stale-write assertions.
- [x] Run verification, inspect the diff and record evidence. Commit as `Check generated Claude guidance against the template`.

### Task 12: Verify the complete repair series

**Goal:** Integrated verification. Reconcile delivered behavior, runtime evidence and upgrade guidance.

**Files:**
- Update `docs/testing.md`
- Update `docs/shares.md`
- Update `docs/dashboard.md`
- Update `docs/previews.md`
- Update `README.md`
- Update `AGENTS.md`
- Update `docs/adr/0021-cleanup-ownership-and-dashboard-reads.md`
- Update `docs/plans/2026-12-11-review-fixes-v1.md`
- Update `docs/plans/2026-12-11-review-fixes-v1.md.tasks.json`

**Acceptance Criteria:**
- [x] All ten findings have regression evidence, the checked-in Git runner passes, dashboard assets match sources and remaining environmental gaps are explicit.
- [x] Safety review confirms no new action authority, silent migration, stale approval or automatic replay. Record the verified revision and no unplanned host changes.

**Evidence** Integrated verification and the scoped safety re-review passed. See the execution record and the upgrade instructions in docs/shares.md.

**Verify:** `go vet ./... && go test -race -count=1 ./... && python3 tests/bootstrap_acceptance.py && pnpm --dir frontend test && pnpm --dir frontend build && git diff --exit-code -- web/dist && pnpm --dir frontend test:ui` → exit 0, all selected checks pass.

**Steps:**

- [x] **Integration checks** — Use the checks below against the combined revision. Start with failing or changed boundaries. Reuse earlier unchanged suite results with the revision recorded. Never exercise deletion against a real account.

```sh
test -z "$(gofmt -l cmd web project-template)" && git diff --check
```

- [x] Run the integration commands below. Reconcile docs, dry-run guidance, access changes, limits, mixed-version order, manual legacy reconciliation and test outcomes. Confirm the proposed ADR only for decisions actually delivered. Record remaining limitations and update both task records.
- [x] Run verification, inspect the diff and record evidence. Commit as `Record verification and upgrade guidance for review fixes`.

## Integration commands and rollout notes

For T12 use the full verification line above, the formatting check and T11's Git
runner against the final binary. Build the dashboard before running Playwright.
Run the following only on an isolated Docker test host in the implementation
worktree with an existing shell-capable test image selected. Use temporary
config and state as described in [testing](../testing.md). The preview runner
uses the worktree's bin/devkit. Do not overwrite the deployed binary.

```sh
go build -o bin/devkit ./cmd/devkit
DEVKIT_RUNTIME_TEST=1 DEVKIT_PROXY_PROBE=bridge python3 tests/runtime_acceptance.py
DEVKIT_EXISTING_RUNTIME_TEST=1 DEVKIT_TEST_IMAGE="${DEVKIT_TEST_IMAGE:?select a local fixture image}" python3 tests/existing_containers_acceptance.py
```

Expect exit zero, correct preview selection, retained data on surviving previews,
authenticated details/logs, revoked access denied and unchanged registered IDs and
volumes. If the host is unavailable, state which checks remain unverified. Never
substitute live user resources. Capture only safe summaries of results.

Before a future authorized rollout, inventory every sweeper sharing the account.
Coordinate upgrades so older sweepers cannot act on newer shares. Maintain expiry
coverage, preserve each installation's owner file and reconcile uncertain legacy
resources privately. Never roll back to prefix-only cleanup with new shares present.
Communicate the diagnostic login requirement and verify that summary readers still
work. No deployment, cleanup or credential changes are authorized by this document.
