# 22. Resolve relative QMP endpoints for verified shutdown

Accepted 2026-12-12. Extends the absolute-path rule in [ADR 7](0007-native-resource-shutdown.md) for native stop only. [ADR 6](0006-explicit-qemu-cleanup.md) continues to govern configured cleanup.

## Context

Some launchers pass a relative Unix server socket to QEMU. Devkit cannot trust the dashboard's working directory, assume the launch directory survived daemonization or infer a socket from project names.

## Decision

Resolve one unambiguous relative Unix server socket beneath the observed guest process's current working directory. Reject missing or deleted directories, traversal, symlinks, non-sockets and ambiguous endpoints. Require a same-user socket and stable process and socket identity. Fail closed if those facts cannot be verified. Discovery stays passive.

For relative sockets, walk each component with Linux no-follow descriptors. Bind the opaque action ID to the guest PID and start time, resolved path, device and inode. Reopen and verify the socket before connecting through its pinned descriptor. Check peer PID and UID before sending any QMP bytes, then revalidate the running guest and socket after negotiation before requesting powerdown.

Retain the existing absolute Unix path and libvirt identity checks. Track QEMU exit by PID and start time because the socket can disappear before the guest exits. Never disclose host socket paths in public inventory.

## Alternatives and consequences

Continuing absolute-only support would require launcher changes even where the socket is verifiable. Searching the filesystem or guessing an old working directory risks choosing another guest. Relative endpoints that cannot be resolved safely stay unavailable with an actionable diagnostic. An operator can configure an absolute socket on a future authorized launch. This decision adds no TCP support, guest signals, lifecycle adapters or purge permissions.
