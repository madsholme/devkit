# Devkit cleanup and client repairs — implementation plan v1

> For agentic workers, use Superpowers executing-plans, or subagent-driven-development when explicitly requested. Track the steps below and update the native task list during implementation.

**Goal:** Resolve all ten findings while protecting recoverable data and accurately reporting what remains running.

**Architecture:** Keep mutations in the Go CLI and shared secret operations. Revalidate exact ownership under existing locks and verify runtime results before releasing registrations or saved state. Keep display reports separate from action authority.

**Tech stack:** Go 1.27.1, standard library only, Vue 3, Node 22.12+, pnpm 10.33.0, Vitest, Playwright and Python 3.

**Spec:** [Design v1 and finding IDs](2026-12-12-cleanup-and-client-design-v1.md) and [ADR 22](../adr/0022-relative-qmp-shutdown.md).

**Status:** Implemented and verified 2026-12-12 against review baseline `6ec3a76`. Server rollout remains separate. [Task record](2026-12-12-cleanup-and-client-v1.md.tasks.json).

## Execution record

The user authorized implementation with Superpowers and subagents. Independent
changes ran in a dedicated checkout. The dashboard changes in `c4b3d93` were
merged before rebuilding the embedded client. The numbered tasks below retain
their original acceptance criteria. These are the delivered commits and results.

1. `4ec2d00`, `7b0a26d` and `83566d7`. Secret and restore tests covered independent deadlines, complete Git membership, legacy backups, journal recovery and owner-only restore. Real OpenBao retained the protected worktree key under the one-hour project policy.
2. `6376949`, `823ca44` and `5159d9a`. VM tests covered incomplete providers, unreadable working directories and replacement processes. Real QEMU lifecycle acceptance retained the registration on delayed replacement, preserved disk hashes and honored explicit purge.
3. `7e6534e`. Preview cleanup and GC regressions covered residual containers, identity conflicts and partial progress. Disposable Docker verified exact stop, restart, destroy, GC and retained data.
4. `f850708`, `b490c3b` and `3abe4bc`. QMP and live VM tests checked identity, refusal, control limits and socket loss. Both relative and absolute QMP paths passed real guest ACPI shutdown.
5. `c6fedff` and `3abe4bc`. CLI argument, listing and context tests passed. Real Docker verified saved evidence and isolation across preview identities.
6. `9f0c844`, `2ffe161` and `83566d7`. Imported `c4b3d93` in `269f595` and regenerated the embedded UI. Stale confirmations, changed contexts and owner-only recovery passed browser tests.
7. `8f22d9c`. The local HTTP fixture measured 30 accepted connections before pooling and one after for 30 serial requests. Race tests checked authentication isolation, request limits and idle expiry.

Review also caught an unreadable guest working directory that could conceal a
competing registration and a child restore that could report success without
recovering any keys. Both failed in regression tests before the fixes. A
missing or deleted working directory now leaves the guest visible without
control. A child retired by its project directs the operator to that project.
The server refuses a child-only restore without broadening the request.

**Verified code revision** `83566d7`. Go 1.27.1 passed formatting, vet, 466
top-level tests under the race detector and Linux amd64 and arm64 builds.
Four tests skipped direct invocation. The deadline helper ran in its parent
test. Separate guided setup, terminal and OpenBao runners exercised the other
three. Node 22.23.4 and pnpm 10.33.0 passed 48 Vitest and 51 Playwright
tests, Vue type checking and two identical production builds. Vite still
warns about chunks over 500 kB. Playwright used an available loopback port.

The [runtime checks](../testing.md#cleanup-and-client-acceptance) used a
private rootless Docker daemon, synthetic credentials and temporary guests.
Preview and rebuild acceptance passed on `7b0a26d`. The two subsequent
changes affected guest discovery and secret restore. Their respective
runners passed again on the final code. No rollout or live cleanup was run.

## Future rollout checklist

1. Compare `command -v devkit`, `devkit version`, the checkout binary, the
   dashboard PID and its executable and served revision. Confirm the embedded
   UI matches. On the build workstation there was no CLI on PATH or installed
   user unit. The original checkout binary reported `c4b3d93`.
2. Keep a rollback copy of the binary. Record the current automation setting,
   inspect `devkit secrets cleanup status --json` for holds and pending work,
   and preserve the matching vault and registry. Do not downgrade to older
   cleanup behavior while operations are pending.
3. After separate authorization, update the CLI and dashboard together.
   Refresh existing browser sessions. Older clients can misreport saved
   previews or show success when a new confirmation is required.
4. Verify the served and installed revisions, read-only inventories and vault
   status. Keep automation unchanged. Leave unidentified guests and containers
   alone. Stop adapters must quiesce supervisors beyond the observation window.
   Inspect partial Docker failures before retrying. Volumes removed by Compose
   cannot be recovered from preview metadata.

## Global constraints

- Use an isolated implementation checkout. Preserve user edits, legacy devbox names, current CLI exit codes for supported commands and schema version 1 for additive report changes.
- Use disposable state, config, homes and runtimes. Never target a real vault, guest, project, public share or production Docker daemon in tests.
- Keep the secret-state, VM lifecycle and preview locks. Acquire preview before media locks. Never use cached dashboard reads as authority.
- Preserve exact IDs, source checks, session and token permissions, confirmation, cancellation, bounded output and metadata-only history. Never expose a credential, raw runtime model, environment or socket path in a diagnostic.
- No forced VM shutdown, broader Docker deletion, automatic secret-policy changes, or bypass of pending recovery. All cleanup actions stay independently scoped.
- Each task below owns its listed files and tests. Go paths are relative to `cmd/devkit/`. Other paths are repository-relative. Run commands from the repository root. Start with the named regression, confirm the expected failure, then run the same command after the fix. Each proposed commit includes tests and relevant documentation.

## Review focus

1. An interrupted purge resumes after a policy or Git membership change. Recheck all remaining effects before touching OpenBao (T1).
2. A supervisor replaces the same VM between discovery and unregister. Preserve the registration and leave the replacement alone (T2).
3. Compose exits zero but a sidecar remains or Docker inspection times out. Preserve the recovery path (T3).
4. A relative socket is replaced or disappears while the original guest lives. Never send powerdown to an unverified peer or report a false exit (T4).
5. Another client changes the registry during confirmation. Show the revised impact and require another decision (T6).

## Order and scope

Deliver T1–T3 first. T4 builds on T2, T5 on T2–T3 and T6 on T1. T7 is independent. Run T8 after all seven. Keep each change separately testable. The prior review's isolated probes were temporary, so turn the cases below into permanent tests.

### Task 1 — Protect cascading secret cleanup (P0, F1 and F6)

**Files** — `secret_cleanup.go`, `secret_lifecycle.go`, `secrets_maintenance.go`, `secrets.go`, `secret_registry.go`, `secret_cleanup_test.go`, `secret_api_test.go`, `vault_runtime_test.go`, `docs/secrets.md`, `docs/secrets-api.md`.

**Interfaces** — Use `affectedSecretResources`, `cleanupDue`, `checkActiveBranchReferences` and the existing registry lock. Add `retirementPlan(r *secretRegistry, id string, cfg cleanupConfig, now time.Time) ([]secretResource, error)` for preview and apply, and `validatePurge(r *secretRegistry, id string, cfg cleanupConfig, now time.Time, automatic bool) error` for direct, scheduled and resumed purge.

- [x] Add `TestSecretCleanupCascadeRetention` using `secretFixture`, real disposable Git and a controlled clock. Set project to 1h and worktree to never, detach HEAD, retire the project and run maintenance at +2h. Assert the worktree and its KV versions survive. Repeat with a 90d child, an already retired child and an independently deleted key with a longer or nil deadline. Verify restore preserves independent deletions.
- [x] Add `TestSecretCleanupCascadeActiveBranch` for a checked-out descendant in a second worktree, missing Git evidence and checkout after preview. Assert zero registry or KV changes on refusal. Exercise CLI, broker and scoped API. Add `TestSecretCleanupPendingPolicyChange` for interrupted purges, automatic off, overdue resume, a new never rule, a newly active branch and ambiguous legacy retention.
- [x] Run `go test ./cmd/devkit -run 'Secret(Cleanup|API|Scope)' -count=1`. Observe the lost protection and missed branch check.
- [x] Calculate each child's deadline from its own policy, parent deadline and prior protection. Indefinite wins, otherwise use the latest. Preserve original retirement owner, kind and date for independently retired descendants. Keep child scope and parent policy checks distinct using the existing kind and retirement-owner fields. Recompute deadlines at confirmation. Verify branch membership for every affected branch using complete Git evidence before any write.
- [x] Apply the same branch and retention checks when automatic maintenance selects a parent or child and before resuming pending deletion. Include independently deleted keys. Skip blocked automatic targets with a safe reason and continue unrelated work when no pending operation exists. Preserve the single pending operation on interruption. Explicit reconciliation must not convert a held automatic purge into an unguarded manual one. Persist the origin of new pending purges in an optional registry field and treat missing origin as unknown. For ambiguous legacy cascades, hold automatic deletion and expose the reason in cleanup status. Test schema 1 and 2 round trips and restore from older backups. Require a fresh explicit decision before irreversible work.
- [x] Re-run the focused tests plus `go test ./cmd/devkit -run 'Secret|VaultRestore' -count=1`. Expect passing tests, unchanged token scope, checked-out branches protected and no hidden re-enable. Extend the disposable OpenBao runtime test with the 1h/never case and verify the protected key remains recoverable through the normal restore operation. Document legacy holds and recovery. Commit as `Protect descendant retention and active branches during cleanup`.

### Task 2 — Require complete discovery and stable VM exit (P0/P1, F2 and F4)

**Files** — `vm_cleanup.go`, `vm_control.go`, `vm_projects.go`, `vms.go`, `vm_cleanup_test.go`, `vm_control_test.go`, `tests/vm_lifecycle_acceptance.py`, `docs/projects.md`.

**Interfaces** — Keep `vmCleanupCatalog(ctx)` and `freshCleanupTarget(t, purge)`. Add `waitCleanupAbsent(ctx context.Context, t vmCleanupTarget, purge bool) error` under the existing host lock. Use injectable time and inventory for deterministic tests.

- [x] Add `TestVMCleanupIncompleteDiscovery` with failing Docker and libvirt probes, unreadable configured roots, malformed harness glob, conflicting registrations and inventory truncation. Test a host without optional tools separately. Assert dry run and apply identify the missing evidence, invoke zero adapters and preserve recipe bytes.
- [x] Add `TestVMCleanupDelayedReplacement` with two empty scans followed by a new PID/start time. Include stopped plain mappings, a respawn during purge, a changed second target and a timeout. Assert no second stop, no premature purge and exact partial progress.
- [x] Run `go test ./cmd/devkit -run 'VMCleanup|VMControl|IncompleteProjectDiscovery' -count=1`. Confirm that dropped warnings and the two-scan gap reproduce.
- [x] Propagate failed or incomplete probes for enabled discovery sources into mutation preflight and each revalidation. Distinguish an optional integration absent on a standalone host from a configured or observed source that cannot be read. Keep read-only inventory useful with warnings. Never infer standalone ownership from failed libvirt inspection.
- [x] After a stop, require fresh process observations spanning at least two seconds at 250 ms intervals, bounded by five seconds of verification. Fail immediately on a replacement, conflicting claim or missing evidence. Use full catalog checks at the boundaries rather than launching Docker and virsh every tick. Recheck before purge and just before atomic removal, including after purge. Preserve failed and unattempted registrations. Document that a supervisor can relaunch later and must be quiesced by its own adapter.
- [x] Repeat focused tests and extend disposable lifecycle acceptance to observe the retained recipe after delayed restart. Verify normal stop, existing disk retention and explicit purge. Commit as `Block VM cleanup on incomplete evidence or replacement guests`.

### Task 3 — Verify preview shutdown and removal (P0, F3)

**Files** — `preview.go`, new `preview_cleanup.go` and `preview_cleanup_test.go`, `operational_reports.go`, `devkit_test.go`, `operational_reports_test.go`, `preview_initial_build_test.go`, `tests/runtime_acceptance.py`, `docs/previews.md`.

**Interfaces** — Add `verifyPreviewCleanup(ctx context.Context, path, action string, before []container) error`. Use a fresh bounded `hostContainers(ctx)` inventory and exact saved repository, preview, Compose project and container identities. Call from `lifecycle` and shared `destroyPreviewWith` for CLI, dashboard and both GC modes.

- [x] Add `TestPreviewCleanupRemainingContainers` with a successful Compose stub and a running sidecar, restarting or paused container, new replacement ID, stopped leftover on destroy, foreign Compose project collision, and partial or timed-out inspection. Verify failures retain compose.json, pending marker and media lease, and record no success. Confirm stopped containers are allowed for stop and complete absence succeeds for destroy.
- [x] Add `TestOperationalReportsGCRemainingContainers` with a successful first target, failed second and untouched third. Check text and JSON outcomes, warnings, history and no replay. Update existing success fixtures to model actual disappearance.
- [x] Run `go test ./cmd/devkit -run 'PreviewCleanup|StopPreserves|OperationalReportsGC|LiveBuildPending|Rebuild' -count=1`. Observe false success before the fix.
- [x] Under the preview lock, capture the exact member IDs and check for conflicting Compose membership before invoking stop/down. Compare both the original IDs and fresh project membership so a relabelled container cannot disappear from the check. Recheck after the command and before any local removal or success event. Require no active or transitional members for stop and no remaining members for destroy. Use a five-second verification budget. Never remove an unexpected container by ID. Report partial effects on timeout or uncertainty, retain recovery metadata and preserve existing rebuild-stop verification.
- [x] Repeat the tests. In Docker acceptance verify real IDs after stop, preserved data on restart and absence after destroy/GC. Document inspection after partial failure, including potential volume loss if down already ran. Commit as `Verify Docker cleanup before releasing preview state`.

### Task 4 — Support verifiable relative QMP sockets (P1, F5)

**Files** — `vms.go`, `vm_shutdown.go`, `vms_test.go`, `vm_shutdown_test.go`, `tests/resource_shutdown_acceptance.py`, `docs/projects.md`, `docs/adr/0022-relative-qmp-shutdown.md`.

**Interfaces** — Add `resolveRelativeQMP(cwd, address string) (string, error)` for a single parsed relative Unix server address. Use private fields on `virtualMachine` for socket identity. Preserve `liveVMControlID`, `resolveLiveVM` and `qmpPowerdown` entry points. Follow [ADR 22](../adr/0022-relative-qmp-shutdown.md).

- [x] Add `TestQMPRelativeSocket` with a disposable same-user Unix listener beneath a synthetic guest cwd. Assert passive discovery, safe resolution and no public socket path. Test missing/deleted cwd, path escape, symlinks, absent socket, ordinary file, multiple candidates, changed inode and a peer with a different PID. Assert zero powerdown requests on rejection. Add `TestLiveVMStopSocketDisappearsBeforeExit`.
- [x] Run `go test ./cmd/devkit -run 'QMP|LiveVM|VMCleanup' -count=1`. Verify the valid relative endpoint is initially missed.
- [x] Resolve only against observed process cwd, validate components without following links and bind the opaque ID to process start, PID, path and socket identity. Recheck before dialing, retain peer credential and QMP state checks, then revalidate before powerdown. Track exit by the original process identity even if its socket disappears. An unresolved path gets an actionable note without fallback scanning. Preserve stop-only authority, recipe precedence and existing absolute and libvirt behavior.
- [x] Re-run the tests and exercise the relative path in the disposable shutdown runner. Document the absolute-path fallback for future launches. Update ADR status with the implemented behavior. Commit as `Verify relative QMP endpoints for native shutdown`.

### Task 5 — Correct lifecycle parsing and saved-state reports (P1, F9 and F10)

**Files** — `main.go`, `preview.go`, `context.go`, `repo.go`, `devkit_test.go`, `context_test.go`, `tests/runtime_acceptance.py`, `README.md`, `docs/previews.md`, `docs/projects.md`.

**Interfaces** — Add `previewLifecycleArg(command string, args []string) (string, error)` after existing VM/container dispatch. Add `SavedKnown bool` with JSON key `saved_known` to `previewView`. Share per-repository saved evidence between `listingJSON` and `contextCLI`. Preserve the existing `saved` boolean.

- [x] Add `TestPreviewLifecycleFlags` for `destroy --yes`, `stop --bogus`, extra arguments, help, a valid ID and default current selection. Require usage exit 2 with no discovery or mutation for unsupported flags. Preserve `stop --vm`, `stop --container`, `cleanup --yes` with a selector and `gc --yes`.
- [x] Add `TestListingJSONSavedEvidence` for saved, missing, unreadable, mismatched labels, duplicate IDs across repositories, a symlink outside the runs directory and partial Docker evidence. Assert one saved scan per common directory, no raw paths in errors and unchanged full commit IDs. Keep legacy rows lacking association metadata visible with an unknown marker and warning.
- [x] Run `go test ./cmd/devkit -run 'PreviewLifecycle|ListingJSON|ContextFull|VMCLI|ContainerStop|OperationalReportsGC' -count=1`. Confirm the literal flag and false saved value.
- [x] Reject leading dashes in preview positional IDs while keeping help and valid explicit selectors. Give the exact usage `devkit destroy [preview]`. Never reinterpret an invalid flag as permission to destroy the current preview.
- [x] Use validated Git common directories and bounded, no-follow saved reads. Avoid relying on glob results alone for confirmed absence. Join by repository, preview ID and consistent source labels. Verified presence yields true/true for saved/known, verified absence false/true and uncertainty false/false. Mark failed reads and conflicting identities incomplete. Use the existing report checks for remediation. Avoid any new authority from these fields.
- [x] Re-run the focused tests and assert saved state in real Docker acceptance. Document a single read-only inspection workflow using `context --json`, `ls --json`, `containers --json`, `vms --json` and the separate GC and QEMU dry runs. Explain unfinished rebuild recovery and individual stop timeouts. Commit as `Reject invalid lifecycle flags and report verified saved previews`.

### Task 6 — Reopen stale secret confirmations (P1, F8)

**Files** — `frontend/src/secrets.ts`, `frontend/src/components/ProjectSecrets.vue`, `frontend/src/views/SecretsSettingsView.vue`, `frontend/tests/secrets.test.ts`, `frontend/tests/secrets.spec.ts`, `frontend/tests/fixture-server.mjs`, `secret_cleanup_test.go`, `secret_api_test.go`, `docs/dashboard.md`, `docs/secrets-api.md`, `web/dist/`.

**Interfaces** — Add shared `needsConfirmation(request: SecretRequest, reply: SecretReply): boolean`. A nonempty reply token different from the submitted token requires review. Existing successful handlers may echo the submitted token or clear it. Keep the two-step wire format.

- [x] Add `TestSecretCleanupStaleConfirmation` with a registry mutation between preview and submit. Assert a revised token, unchanged target and updated impact. In Vitest cover first preview, changed token, exact echo and cleared token. In Playwright change the fixture generation during project retirement and policy confirmation. Assert no completion message, no automatic retry and an updated dialog requiring a second explicit click.
- [x] Run `pnpm --dir frontend test` and `pnpm --dir frontend test:ui -- secrets.spec.ts`. Observe the stale dialog closing or failing to refresh before implementation.
- [x] Use the shared predicate in both views. Replace the stale preview and submitted token, retain only the necessary request fields, clear prior success messages and display updated affected scopes and deadlines. Reset on sign-out, context change or dismissal. Never resubmit automatically. Preserve transient reveal clearing and existing generation checks.
- [x] Repeat the tests and `go test ./cmd/devkit -run 'SecretCleanup|SecretAPI' -count=1`. Run `pnpm --dir frontend build` and include generated assets. Document client handling of renewed confirmation. Commit as `Require fresh review when secret confirmations change`.

### Task 7 — Bound OpenBao connection reuse (P2, F7)

**Files** — `vault_client.go`, `vault_client_test.go`, `docs/testing.md`.

**Interfaces** — Keep `newVaultClient(address, token string) (*vaultClient, error)`. Add a package-private `newVaultTransport() *http.Transport` and share one transport across managed clients. Keep tokens on individual requests.

- [x] Add `TestVaultClientConnectionReuse` with a local HTTP server counting accepted and idle connections. Create 30 clients sequentially against one address, alternate two fixture tokens and anonymous requests, and verify exact request authentication. Include concurrent requests, different ports, redirect refusal, ignored proxy environment and idle eviction using a short test timeout.
- [x] Run `go test -race ./cmd/devkit -run 'VaultClient|VaultTransport' -count=1`. Reproduce the 30 connections before pooling.
- [x] Use a 30-second idle timeout, 16 total idle connections, four idle per host and eight concurrent connections per host. Retain the 15-second request timeout, cancellation, bounded reads, no redirects and loopback-only addressing. Close test transports on completion. Never cache tokens in transport state.
- [x] Repeat the race test. Require one accepted connection on the serial keep-alive fixture, zero idle connections after test expiry and no token crossover. Record the measurement method. Commit as `Reuse bounded OpenBao HTTP connections`.

### Task 8 — Verify the integrated repair and prepare handoff

**Files** — `docs/testing.md`, this plan and its task record. Use the existing acceptance runners below. No deployment is part of this task.

- [x] Verify the baseline with `git status --short --branch`, `go version`, `node --version` and `pnpm --version`. Confirm the isolated checkout's binary is independent of the installed service. Run `pnpm --dir frontend install --frozen-lockfile` for frontend dependencies. Record unavailable prerequisites and affected checks explicitly.
- [x] Run the following in the isolated checkout. Expect no formatting output, successful exits, a clean reproducible asset diff and a binary built from the intended source revision. Inspect skipped tests separately.

```sh
gofmt -l .
go vet ./...
go test -race -count=1 ./...
pnpm --dir frontend test
pnpm --dir frontend test:ui
pnpm --dir frontend build
git diff --exit-code -- web/dist
go build -o bin/devkit ./cmd/devkit
bin/devkit version
```

- [x] Follow [testing prerequisites](../testing.md) using an isolated Docker daemon, disposable home/config/state and temporary guests. Set `DEVKIT_TEST_IMAGE` to a locally available disposable image containing /bin/sh for the shutdown and registration checks. Run each independently and record results.

```sh
DEVKIT_RUNTIME_TEST=1 python3 tests/runtime_acceptance.py
DEVKIT_EXISTING_RUNTIME_TEST=1 python3 tests/existing_containers_acceptance.py
DEVKIT_VM_RUNTIME_TEST=1 python3 tests/vm_runtime_acceptance.py
DEVKIT_VM_RUNTIME_TEST=1 python3 tests/vm_lifecycle_acceptance.py
DEVKIT_SHUTDOWN_RUNTIME_TEST=1 python3 tests/resource_shutdown_acceptance.py
DEVKIT_OPENBAO_RUNTIME_TEST=1 python3 tests/openbao_runtime_acceptance.py
```

- [x] Compare pre/post fixture identities. Confirm no surviving fixture processes, containers or networks, no changes to unrelated controls and retained disks or volumes where required. Check rollback and interruption paths using the fault-injection tests. Do not retry destructive steps to repair test records.
- [x] Review the final diff against F1–F10 and record the commit, versions, pass/fail/skip evidence and unresolved limitations. Update `docs/testing.md` and the plan record. Commit as `Record cleanup and client repair verification`.
- [x] Include a separate future rollout checklist in the handoff. Compare the PATH-resolved CLI, checkout binary and dashboard revision, and identify any stale local client before replacing binaries. Check the installed CLI path, server PID, binary revision and embedded UI. Keep rollback copies, preserve the current automation setting, review pending operations and legacy holds, then validate read-only inventories and vault status after an authorized deployment. Avoid rolling back to unsafe cleanup code with pending operations. Leave unidentified guests and containers untouched.
