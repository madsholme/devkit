# Devkit cleanup and client repairs — design v1

Implemented 2026-12-12. Review baseline `6ec3a76`. [Implementation plan](2026-12-12-cleanup-and-client-v1.md).
The [previous repairs](2026-12-11-review-fixes-v1.md) remain completed. This effort covers the subsequent QEMU, OpenBao, Docker and client review.

## Evidence and limits

Of 13 failed destroys in the sampled history, 11 targeted the literal string `--yes` and two were blocked by an unfinished rebuild. One individual Docker stop timed out. Eight visible previews had saved configurations despite `ls --json` reporting false. Two running QEMU guests lacked assigned projects and usable stop controls. Both supplied relative QMP names, with no socket found relative to their current working directories. This evidence does not establish abandonment or permission to stop anything.

Separate disposable probes showed that a project cascade could retire a checked-out branch and purge a worktree key under `never`, failed discovery could still unregister a VM, a replacement guest could appear after two empty scans, and simulated Compose success could lose the saved model while a container remained running. A stale confirmation returned another preview. Thirty short-lived OpenBao clients left 30 idle connections on a local test server. No production loss was established. Automatic secret cleanup was off on the reviewed server.

## Required behavior

These numbers follow the finding table in the review. The [secret policy](../secrets.md), [token contract](../secrets-api.md), [QEMU cleanup](../adr/0006-explicit-qemu-cleanup.md), [native shutdown](../adr/0007-native-resource-shutdown.md), [CLI reports](../adr/0020-agent-cli-observability.md) and [ownership rules](../adr/0021-cleanup-ownership-and-dashboard-reads.md) remain in force subject to the [verified relative QMP extension](../adr/0022-relative-qmp-shutdown.md).

| ID | Priority | Observable outcome |
| --- | --- | --- |
| F1 | P0 | A parent cannot shorten a child's or independently deleted key's protection. Automatic expiry respects every applicable `never`, existing deadline, pause and overdue-resume barrier. |
| F2 | P0 | Incomplete discovery of relevant VM claims or libvirt ownership blocks the whole cleanup batch before changes. A later failure retains that target and all remaining registrations. |
| F3 | P0 | Stop verifies no active preview containers. Destroy and GC verify removal before dropping recovery metadata. Uncertain results are visible failures. |
| F4 | P1 | A transient gap followed by a matching process during verification blocks unregister and purge. No replacement guest is signalled. |
| F5 | P1 | Only a verified local QMP peer can receive a graceful powerdown. An unresolved relative path supplies an explanation and no usable capability. |
| F6 | P0 | Check every descendant branch against complete, current Git membership before retirement or purge, including automatic and resumed work. |
| F7 | P2 | Sequential OpenBao operations reuse a bounded pool. Authentication stays request-specific, with the current timeout, body limit, loopback, redirect and proxy restrictions. |
| F8 | P1 | A stale confirmation leaves data unchanged and returns the user to review. Only an applied result can show completion. |
| F9 | P1 | Reject unsupported lifecycle flags before discovery. Explain which commands require confirmation and what they affect. |
| F10 | P1 | Report verified saved state, confirmed absence and unknown evidence distinctly, with no new mutation authority. |

## Decisions and failure boundaries

- **Secret lifecycle.** Compute the most protective applicable deadline for each resource when retirement is confirmed. Indefinite retention wins. A future increase applies to new retirements. A current `never` vetoes automatic purge even for an older finite deadline. Preserve independent retirement and deletion ownership through restore. Hold ambiguous legacy cascades for review. Explicit, freshly confirmed manual purge remains possible subject to ownership, branch and vault checks. Never reconstruct lost values or silently change host policy. Preserve the [restore contract](../adr/0019-tested-vault-restore.md).
- **VM lifecycle.** Require repeated fresh absence under the host lock and recheck just before irreversible operations. A bounded check cannot prevent a later external relaunch. The stop adapter must disable any supervisor that would relaunch its guest. Detect and report conflicting evidence without automatically managing supervisors or rewriting launchers.
- **Docker lifecycle.** Retain the saved model, pending build marker and media lease while a result is uncertain. A failed verification after Compose down cannot restore removed volumes. Report possible partial effects and require a fresh inspection before retry. No automatic retries of destructive operations.
- **Client scope.** Use the existing CLI context and inventory reports together for read-only inspection. Keep `cleanup --project` specific to registered standalone QEMU, `gc` specific to proven orphan previews, and secret retirement separate. No combined destructive command, background sweeper or new control over unrelated containers.

## Delivery boundary

Use disposable credentials, repositories, VM processes and Docker resources for testing. The implementation request covered code and isolated verification. A server rollout, live guest shutdown, cleanup of existing resources, changes to automation and recovery of live backups require separate authorization. Verify the actual CLI path and revision during any later installation. Publish release notes about mixed client versions, pending cleanup and the limits of recovery.
