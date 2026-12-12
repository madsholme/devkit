# Live preview rebuild storage implementation plan v1

> Use Superpowers `executing-plans` as a single agent. All three tasks are complete.

**Goal** — An unchanged live preview yields a dry-run plan immediately after creation. Actual storage drift blocks it with a redacted explanation.

**Architecture** — Keep the saved-to-rendered compatibility check in `supportedRebuild`. In `validateRebuildRuntime`, compare each owned service's saved storage with Docker's effective mounts by container destination. Reuse this check during planning, revalidation and recovery.

**Tech stack** — Go standard library, Docker Engine and Compose, Python 3 and jq.

**Spec** — The December 12 bug handoff, [rebuild contract](../previews.md#inspect-and-rebuild-a-live-preview), [agent operations v1](2026-11-16-agent-operations-v1.md#data-preserving-live-preview-rebuild) and [ADR 18](../adr/0018-agent-operation-reports.md).

**Status** — Tasks 1 and 2 shipped together in `fb8d141302b0149f87623ad10061b351da00c47a` on `fork/main`. Task 3 passed on the affected host with the separate candidate built from `6d67bad`. [Task record](2026-12-12-rebuild-storage-v1.md.tasks.json).

## Global constraints

- Keep the affected preview online. Use disposable fixtures for mutations. No apply, recovery, recreation, metadata edits, service restart or database export on the affected host.
- Preserve exact checkout and service ownership, topology, volume ownership, share checks, locks, recovery barriers and schema version 1. Incomplete evidence must block a plan.
- Report only the service, container destination and differing field names. Keep host paths, raw models, environment values, secret contents and option values private.
- The separate `rebuild.model` report is outside this fix. Do not relax rendering to get past it.

## Review focus

1. Docker adds read-only file binds outside Compose `volumes`. Match their exact sources and default, relative or absolute targets (Task 1).
2. Docker separates service tmpfs settings from `Mounts`. Check destinations and options independently (Task 1).
3. Reordered nested binds and a shared volume with different access at each target must pass. A changed access flag must fail (Task 1).
4. Equal mount counts can hide a moved or duplicated target. Check destination sets before attributes (Task 1).
5. A healthy service can still be replaced. Compare IDs, start times and storage across the dry run (Tasks 2 and 3).

### Task 1 — Correct the runtime comparison

**Goal:** Accept equivalent storage and identify real mismatches without disclosing source values.

**Files:** `cmd/devkit/docker.go`, `cmd/devkit/preview_rebuild.go`, `cmd/devkit/preview_rebuild_mounts.go`, `cmd/devkit/preview_rebuild_mounts_test.go`, `cmd/devkit/preview_rebuild_test.go`, `docs/previews.md`.

**Acceptance Criteria:**
- [x] Reproduce the original `rebuild.runtime` failure on `d163dee` with a single file secret. Two declared volumes became three Docker mounts.
- [x] Pin equivalent and divergent inspect data independently in `TestRebuildMountsByDestination`. Reject missing, extra and duplicate targets, type, source, volume name, access, propagation, SELinux, tmpfs, subpath and copy-option drift.
- [x] Implement `validateRebuildMounts(model map[string]any, service string, c container) error`. Resolve logical volume keys through the saved top-level volume names. Require read-only binds for file secrets and configs. Compare service tmpfs with `HostConfig.Tmpfs` and volume options with `HostConfig.Mounts`.
- [x] Keep the guard after ownership verification. Report the first mismatching destination and differing attributes. Reject unverifiable file sources.

**Verify:** `go test ./cmd/devkit -run 'Test(RebuildMountsByDestination|PreviewRebuild)'` passed, including ownership and partial recovery tests.

### Task 2 — Prove both dry-run outcomes on disposable Docker

**Goal:** Show that a freshly created preview plans successfully and a changed file source fails without changing runtime or data.

**Files:** `tests/runtime_acceptance.py` (`rebuild_checks` and `check_initial_storage`) and `docs/testing.md`.

**Acceptance Criteria:**
- [x] Create the disposable live app with a named volume, nested read-only binds, `:ro,z`, a file bind, a synthetic secret and tmpfs. Assert complete, running and `apply=false` before editing the app.
- [x] Change only the expected secret source in both disposable inputs so compatibility passes. Require exit 1 and `rebuild.runtime` naming `web`, `/run/secrets/fixture` and the source field. Reject leaks of the fixture root, alternate filename and sentinel key. Restore the fixture inputs.
- [x] Compare container ID, start time, running state, sorted mounts and tmpfs across both commands. Confirm saved configuration survives the successful plan, no operation is created and the SQLite counter stays at 1.

**Verify:** The following passed in the isolated test environment. The Docker preflight failed on the original binary and passed after the fix. Repeat only if relevant inputs change, using a disposable checkout and daemon.

```sh
go test ./...
go vet ./...
gofmt -l .
go build -o bin/devkit ./cmd/devkit
DEVKIT_RUNTIME_TEST=1 DEVKIT_REBUILD_PREFLIGHT=1 python3 tests/runtime_acceptance.py
```

### Task 3 — Verify the affected preview read-only

**Result** — The installed `d163dee` reproduced the original `rebuild.runtime` refusal on December 12. The same checkout, local recipe and saved commit matched the handoff. The `6d67bad` candidate returned exit 0, `complete=true`, `rebuild.plan=ok`, `phase=planned`, `runtime=running` and both apply and recovery false. All nine services stayed healthy. Container IDs, start times, mounts, tmpfs, volume options, saved configuration and recovery state matched before and after. The existing registered-stack and missing-review warnings were unchanged. No preview rebuild, recovery or recreation ran.

**Goal:** Determine whether the original nine-service preview can plan with the corrected CLI and remains unchanged.

**Files:** Read the owning checkout's ignored recipe and saved Compose metadata in place. Record only the outcome, revision and redacted differences in this plan and its task record.

**Acceptance Criteria:**
- [x] Use a separate verified Linux binary built from `fb8d141` or a verified descendant. Set `CLI` to its absolute path and `PREVIEW` to the exact ID from the handoff. Keep the existing installation and host state directories. Run from the owning checkout on the affected host. A fresh clone lacks the local recipe.
- [x] Check the versions, branch, saved commit, source HEAD, recipe selection and nine healthy services against the handoff. If they differ, record the changed baseline before interpreting results.
- [x] Before and after the dry run, compare the selected service IDs and health. Privately compare Docker start times, mounts sorted by destination, volume options and tmpfs for those IDs, plus the saved Compose file digest and operation record presence and digest. Compare locally and retain only equality results. Never print raw inspection data.
- [x] Require exit 0, `complete=true`, `rebuild.plan=ok`, `phase=planned`, `runtime=running`, `apply=false`, `recover=false` and unchanged evidence. Repeat the health and context checks even on failure.

**Verify:** Run these commands in Bash with pipeline status checking. Require complete evidence for the selected preview. Capture the private before snapshot after the service check and the after snapshot immediately after the dry run.

```sh
set -o pipefail
devkit version
"$CLI" version
git branch --show-current
"$CLI" context --json | jq --arg id "$PREVIEW" '.complete, (.data.previews[] | select(.id == $id) | {id,mode,saved,saved_commit,source_head})'
"$CLI" project validate --json | jq '.complete, (.checks[] | {code,status})'
"$CLI" check "$PREVIEW" --json | jq '.complete, (.data.services[] | {id,service,state})'
result=0
"$CLI" rebuild "$PREVIEW" --json || result=$?
printf 'Dry-run exit %s\n' "$result"
```

**If blocked** — Keep the preview running. For `rebuild.runtime`, compare the reported target privately across saved, freshly rendered and observed storage. If identity or options genuinely differ, retain the refusal and report the migration need. If the representations are equivalent, reproduce that one difference in Task 1 before changing the comparison, then repeat Tasks 2 and 3. For an unrelated blocker or unavailable evidence, record its code and leave host verification open. A passing plan ends this work. Deployment and rebuild application require separate authorization.
