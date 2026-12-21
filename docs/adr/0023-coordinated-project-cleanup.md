# 23. Review project cleanup against a fresh inventory

Accepted 2026-12-21. Extends ADRs 6, 13 and 21 and revises the separate-command
limit in the December 12 cleanup design. Keep the existing VM-only cleanup and
orphan GC contracts for scripts. A new, explicit operation coordinates existing
authorities for one Git repository or one exact branch. A shared review is safer
than asking clients to infer ownership from dashboard rows or run host-wide sweeps.

The signed-in dashboard requests a fresh review and starts the CLI as a job.
Bind confirmation to the checkout, choices and observed targets. Recheck under
the relevant locks. Never accept arbitrary resource IDs from the page. Stop
previews by default, allow explicit volume deletion, and offer to keep VMs or
stop and unregister them while retaining disks. Disk purge remains separate.
Secret retirement uses the private broker with its own confirmation, Git guards
and retention. A blocked scope stays pending while independent work proceeds.
Report partial results and require a new review to retry. No background retries,
Git mutation, prefix matching or deletion of externally managed stacks.
