# 22. Resolve relative QMP endpoints for verified shutdown

Proposed 2026-12-12. Extends the absolute-path rule in [ADR 7](0007-native-resource-shutdown.md) for native stop only. [ADR 6](0006-explicit-qemu-cleanup.md) continues to govern configured cleanup.

## Context

Some launchers pass a relative Unix server socket to QEMU. Devkit cannot trust the dashboard's working directory, assume the launch directory survived daemonization or infer a socket from project names.

## Proposed decision

Resolve one unambiguous relative Unix server socket beneath the observed guest process's current working directory. Reject missing or deleted directories, traversal, symlinks, non-sockets and ambiguous endpoints. Require a same-user socket and stable process and socket identity. Fail closed if those facts cannot be verified. Discovery stays passive.

Bind the opaque action ID to the resolved identity, resolve again before connecting, verify peer PID and UID before sending any QMP bytes, and revalidate after negotiation before powerdown. Retain the existing absolute Unix path and libvirt behavior and their identity checks. Recheck actual guest exit separately from socket disappearance. Never disclose host socket paths in public inventory.

## Alternatives and consequences

Continuing absolute-only support would require launcher changes even where the socket is verifiable. Searching the filesystem or guessing an old working directory risks choosing another guest. Relative endpoints that cannot be resolved safely stay unavailable with an actionable diagnostic. An operator can configure an absolute socket on a future authorized launch. This decision adds no TCP support, guest signals, lifecycle adapters or purge permissions.
