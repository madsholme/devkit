# Project cleanup implementation plan v1

The [decision and boundaries](../adr/0023-coordinated-project-cleanup.md) apply
to the Go CLI, Vue dashboard and bundled agent instructions. The user chose
agent-managed worktrees outside projects_dir, preview stop by default and
deferred secret retirement while Git holds a branch.

1. Exercise a disposable Git repository, saved previews, Docker fixtures,
   registered VM recipes and the secret broker. Require isolation across
   branches, stale-plan rejection and visible partial failures.
2. Add dry-run and confirmed project cleanup using exact common directory,
   branch and recipe membership. Cover exited services, externally managed
   stacks, retained disks, incomplete discovery, and the post-Git secret retry.
3. Add a same-origin authenticated review and CLI job from project detail.
   Verify target and choice changes invalidate confirmation, anonymous users
   have no access, and mobile and desktop controls fit.
4. Update versioned skills and managed templates. Verify outside-root placement,
   release-before-retirement ordering, and preservation of local edits.
5. Run Go tests, vet, formatting, frontend tests, build, synthetic browser checks
   and disposable installer verification. Integrate and rebuild under the
   repository workflow. No live cleanup or remote service rollout.
