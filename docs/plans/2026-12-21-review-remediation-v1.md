# December review remediation v1

The two reviews cover Devkit through a71bce5 and the PlayWarden validation runner
at 13f964292. Keep the existing authority boundaries in [ADR 21](../adr/0021-cleanup-ownership-and-dashboard-reads.md)
and [ADR 23](../adr/0023-coordinated-project-cleanup.md). Preserve explicit
registrations, edited assets, incomplete operations and operator recovery paths.

## Implementation and acceptance criteria

1. Capture recoverable default settings, refuse pending operations and missing
   installation identity, and verify required components before pruning. Exercise
   restore planning, registry loss, scheduler backoff, retention warnings and
   the shortest consistent proxy pause using isolated fixtures.
2. Select the exact primary share port, preserve recorded stop intent through
   rebuild recovery and reject referenced host files in review previews. Test
   multi-port routing, failed startup, explicit stops and unused declarations.
3. Recheck Git identity for linked checkouts and gate document creation and saves
   on current project membership. Reject stale registrations and preserve drafts.
   Bound Git operations for linked document reads and history work for recent
   events. Preserve ordering, filters, rotation and malformed-line handling.
4. Serialize capacity reservation. Verify exact template contents and publish
   only the initial commit even with ignored files, concurrent additions or tip drift.
5. Pin browser secret actions to displayed owners and effective sources and
   preserve login mappings. Test same-version branch switches and inheritance.
6. Match the entire retained group and final container fingerprint before cleanup.
   Cancel child processes on dashboard expiry and preserve partial outcomes.
7. Keep VM name resolution local even for empty recipes, report unsafe listeners
   without emitting public endpoints and require restart capability at execution.
8. Pin DNS delivery to the unsealed endpoint. Stage multi-file writes, preserve
   competing files and record partial results. Document credential reload limits.
9. Preserve customized guest units and ambiguous guests, inspect separate mounts,
   and recover interrupted managed helper installation. Require an intact compatible
   helper and a fresh qcow2 backed by the requested image before PlayWarden grants
   ownership. Run isolated baseline, failure and actual helper integration checks.
10. Run Go tests, race checks, vet, formatting, browser and frontend checks,
    regenerated assets and relevant isolated acceptance suites. Rebuild Devkit
    and check the dashboard service. Leave PlayWarden in its dedicated worktree
    pending integration. Do not exercise live DNS, deployed vault recovery or
    existing guest lifecycle operations.

## Verification record

The Go 1.27.1 suite, race detector, vet, formatting, frontend build, 53 frontend
tests, 60 browser tests, 10 bootstrap checks, 9 overlay tests and 22 PlayWarden
runner tests passed. The runner exercised a freshly installed version 5 helper
with a disposable disk through create, checkpoint, restore and removal. The
base checksum was unchanged.

Disposable Git, Docker preview, registered-container, QEMU, terminal and agent
asset checks passed. Guided setup passed including interrupted initialization
and multi-share unseal. Two earlier attempts observed an unrelated Docker
container restarting during the host-wide baseline comparison. The unchanged
check passed between restarts. An encrypted OpenBao upgrade and restore
recovered the registry, data and original test certificate in isolated storage.

Four linked document reads across ten repositories took 16 Git commands and
zero Docker scans. The overlapping inventory test retained 11 Git commands
and one Docker scan. The 12,122-event benchmark read the most recent 300
events in about 0.49 ms with 231 KB allocated per operation on this host.

No dashboard unit was installed here. A temporary loopback process served the
built assets. Public Cloudflare renewal, real AMD guest filesystems and fresh
agent-session discovery remain outside the exercised environments.
