# 21. Separate authoritative cleanup checks from dashboard reads

Status: proposed, 2026-12-11. Extends ADRs 4, 5, 8, 18 and 20.
See the [review design](../plans/2026-12-11-review-fixes-design-v1.md)
and [implementation plan](../plans/2026-12-11-review-fixes-v1.md).

## Context

A missing inventory row does not establish that a worktree was removed.
Machine names can overlap across installations. Dashboard readers benefit from
shared observations, while both cleanup and privileged reads require current
ownership evidence. Raw diagnostics may contain application data.

## Proposed decision

Use explicit unknown states and lock-time revalidation for GC. Add a stable
random installation identity alongside existing machine labels for shares.
Require exact resource associations for remote changes. Preserve unproven
legacy leftovers and make partial cleanup visible.

Share observations only for short-lived dashboard inventory. Keep action
validation, registered-container ownership and lifecycle decisions independent
of cached values. Continue exposing safe summaries without login. Require
existing dashboard authentication for detailed container inspection and logs.
Project process and event data into safe fields before returning them.

## Alternatives and consequences

Longer hostname prefixes still overlap. A daemon-wide authoritative cache
introduces stale ownership and a dependency for CLI use. Requiring login for all
reads removes the existing anonymous overview. The proposed split adds a small
piece of durable host state and requires coordinated upgrades for installations
sharing a Cloudflare account. Older unproven leftovers need manual review.
Clients using detailed reads must sign in. No change to secret-token authority.
