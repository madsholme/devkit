# Acceptance check

1. Run `devkit project create sample` in an isolated configured projects_dir; verify its initial commit.
2. Create worktrees for branches `try/a` and `try-a` (e.g. `git worktree add -b try/a ../try-a`);
   verify distinct names/URLs.
3. Start both live previews. Change each `message.txt`; verify different responses.
4. Increment one preview's counter; the other must stay unchanged.
5. Commit one task; run `devkit review HEAD`. Change its live message again; the
   review must keep the committed message.
6. Increment the review counter, stop/start it, and verify the count persists.
7. Open the same URLs from another computer on the tailnet. Disconnect the first client; agents and
   previews should continue on the Linux host.
8. Configure the publishing adapter and complete one team review on your destination.

Local validation commands: `go test ./...` and `bin/devkit --help`. Full runtime acceptance requires a Docker daemon,
the Linux host, real domain/DNS settings and a configured publishing destination.

The Docker-only check can run with `DEVKIT_RUNTIME_TEST=1 python3 tests/runtime_acceptance.py`.
It uses temporary repositories and containers with loopback-only test HTTPS,
does not issue certificates or alter DNS, and removes its test containers/volumes.
The media check is `DEVKIT_RUNTIME_TEST=1 python3 tests/media_acceptance.py`; it
requires local Tailscale, creates temporary UDP/TCP echo previews, checks distinct
ports and restart persistence through the tailnet IP, and cleans them up.


Project discovery and QEMU regression tests run with `go test ./...`. They cover
shallow directory discovery, external linked worktrees, recipe validation, Docker
failure and rejection of arbitrary or removed launch paths.
Git control tests use disposable local bare origins and clones, without contacting
project remotes. They cover fetch-only, fast-forward sync, separate exact-target push,
dirty/detached/diverged branches, ignored-file preservation, upstream validation, in-progress operations, repository
locks, pre-push hook rejection, discovery revalidation and anonymous action denial.
Build `bin/devkit`, then run `python3 tests/git_runtime_acceptance.py` for the actual
authenticated dashboard job → CLI → local Git round trip (or set `DEVKIT_GIT_BINARY`
to an alternate build). It uses temporary credentials and stubbed Docker housekeeping,
and removes its server and disposable repositories afterward.
Container inventory tests cover managed/unmanaged metadata, stopped/paused status, secret
omission and Docker failures. These run in `go test ./...`.

For UI changes, exercise the Projects Git controls and Containers tab using synthetic
fixtures: signed-in/out states, action targets, text/status filters, empty/error/recovery,
Details/Logs availability, tab deep links and narrow viewports. Never test Git actions
against a user's project merely to validate the UI.

Installer behavior is
checked without sudo, package installation, or host changes by
`python3 tests/bootstrap_acceptance.py` (mocked Ubuntu, Debian and Fedora commands,
architecture profiles, existing daemon preservation, repeated group setup and failures).
It checks systemd ordering, runs the generated directory commands in a disposable
tree, simulates a fresh boot and tests safe repair of an empty Docker directory
with mocked ownership. When available, `systemd-analyze verify` validates the unit.

Run `python3 tests/vm_overlay_test.py` to check the AMD family cutoff, Fedora
identity, custom links, repeated provisioning and failure handling. The
exclusive creation test uses qemu-img when installed. For a live check, create
disposable [Fedora and Bazzite overlays](projects.md#new-fedora-overlays-on-amd)
on an AMD host. Verify the stock link is absent on Fedora, compare Bazzite
with its base using `qemu-img compare`, and check each offline disk with
`qemu-img check`. Keep active VM disks out of these tests.

Build the binary, then run `DEVKIT_VM_RUNTIME_TEST=1 python3 tests/vm_runtime_acceptance.py`
for the optional x86_64 QEMU smoke check. It needs `qemu-system-x86_64` with SPICE and
`qemu-img`. It creates two paused, 64 MiB TCG guests with no OS, one with a temporary
32 MiB qcow2 disk and SPICE, the other with a localhost SSH forwarding listener.
It verifies real process discovery, sizes, connection commands, metadata privacy
project mapping (including an unmatched guest), and `/api/vms` CPU sampling. Its temporary web server stubs Docker to isolate
background cleanup from real containers. It terminates only its own processes and
removes its temporary files. This does not test a booted guest login or graphical
session; those need an existing test guest and client. Libvirt parsing, access
failure and deduplication are covered by fixtures; live libvirt validation needs
an active domain visible to the devkit account.

### VM lifecycle acceptance

Build the binary, then run `DEVKIT_VM_RUNTIME_TEST=1 python3 tests/vm_lifecycle_acceptance.py`.
It creates a temporary paused 64 MiB TCG guest and project launcher, verifies
start/idempotence/restart/stop, failed-stop protection, stopped inventory and
unchanged disk contents, and cleans up its own QMP socket/guest. It never uses a
real user's VM. `DEVKIT_VM_BINARY` can select a test binary outside the checkout.
The no-OS fixture uses QMP quit; production adapters must use graceful guest shutdown.
Go tests cover local libvirt command arguments/state handling, missing/denied
providers, conflicts, lifecycle locking and authenticated dashboard target checks.

QEMU cleanup regressions cover exact name/project selection, dry-run and --yes, blocked
batches, missing stop/purge authority, retained files, adapter failures/timeouts, changed
identities/recipes, symlink rejection, legacy recipe names, unrelated JSON preservation,
lifecycle locking and partial-success history. The lifecycle acceptance runner also
starts its disposable guest for named and project cleanup and checks retained disk hashes.
It tests signed-in dashboard review and confirmed CLI cleanup of both running and
stopped registrations using a temporary Git repository and a Docker stub.
The separate VM-only --purge check removes only explicitly configured fixture files. No real
user guest or disk is used.


### Native resource shutdown

Build the binary, then run:

```sh
DEVKIT_SHUTDOWN_RUNTIME_TEST=1 DEVKIT_TEST_IMAGE=YOUR_LOCAL_IMAGE \
  python3 tests/resource_shutdown_acceptance.py
```

The default run uses a relative QMP socket inside the guest working directory.
Repeat with `DEVKIT_SHUTDOWN_ABSOLUTE_QMP=1` to cover the absolute socket path.
Choose an existing image with `/bin/sh` and `sleep`. The test never pulls images.
`DEVKIT_VM_BINARY` can point at an alternate build. This creates one isolated Docker
container/volume and a small disposable ACPI-aware QEMU/TCG boot guest. The guest
handles the virtual power button and exits itself. The test checks both VNC/SPICE,
authenticated actions, missing confirmation, actual graceful exit, unchanged disk and
recipe hashes, retained container data/volume, history and inventory refresh. Docker
visibility and mutation are restricted to the exact fixture ID; optional providers are
stubbed. Cleanup removes only test-created resources. Set `DEVKIT_SHUTDOWN_UI_READY`
to a temporary descriptor path to pause for browser testing; create that path plus
`.continue` afterward. Its generated password is test-only; do not publish descriptors.

## Managed OpenBao connections

Run `go test -race ./cmd/devkit -run 'VaultClient|VaultTransport' -count=1`.
The keep-alive fixture counts accepted connections on a local HTTP server.
Thirty serial requests, alternating two fixture credentials and anonymous
access, must share one connection. Concurrent requests to two ports check
credential isolation. A separate transport with a short idle timeout must close
its idle connection. Production limits are 30 seconds idle, 16 idle connections
overall, four idle and eight concurrent connections per host.

## Cleanup and client acceptance

The [repair plan](plans/2026-12-12-cleanup-and-client-v1.md) records the
revision and results for the 2026-12-12 checks. Use disposable state and an
isolated Docker daemon. An offline daemon needs the exact configured OpenBao
and Traefik images in advance, including the pinned Traefik tag for encrypted
recovery. The preview fixture also uses a local Python image.

- Preview acceptance checks container IDs after stop, preserved state after
  restart, verified saved rows in both CLI reports and absence after removal.
  Failed rebuild and same-candidate recovery must retain the data sentinel.
- VM lifecycle acceptance verifies that a delayed replacement leaves its
  registration intact. Run shutdown with both socket modes. Unreadable guest
  working directories and incomplete provider inventories are covered by Go
  fixtures. Real guests must exit through ACPI without losing their disks.
- OpenBao acceptance exercises a one-hour project deadline with a protected
  worktree and verifies recovery of the original key. The encrypted restore
  runner also checked cutover, rollback, preserved token revocations and
  disabled automation. Guided setup and terminal checks used synthetic input.
- The dashboard tests require renewed confirmation after a registry change,
  reject stale owner selections and offer restore only through the retirement
  owner. Compare the production output against the embedded files.

All these checks passed. The isolated daemon ended with no containers,
volumes or custom networks and no temporary QEMU process remained. The
tests did not exercise a live server, public ACME or real DNS enrollment.

## Review regression checks

Run `go test -race -count=1 ./...` for the integrated suite. For a faster
inventory comparison, use
`go test ./cmd/devkit -run '^TestDashboardInventoryCost$' -count=1 -v`.
The fixture uses a clean Git repository tracking origin, stub host facts and
empty Docker rows. It measures the overview, projects and container requests
together, then runs two overlapping refreshes. The pre-change fixture issued
26 Git commands, three of them status, and two Docker scans. The cold budget
is 18 Git commands, one status and one scan. Overlapping readers must add no
duplicate probes. Timings depend on the machine and are recorded separately.

Use a disposable daemon for `tests/runtime_acceptance.py`. The bridge option
`DEVKIT_PROXY_PROBE=bridge` exercises Traefik over the fixture network. The
runner checks live exec identity and stdin, refusal to collect a replacement
directory, storage retention, failed builds and explicit recovery. Its rebuild
fixture probes HTTP every 500 ms within the same four-second health deadline.
Use the normal Docker test setup above and run the existing-container check
below separately. Cloudflare ownership, legacy expiry, incomplete lists and
partial deletion use the Go fake provider only. Never test cleanup on a real
account.

## Existing-container registration

`DEVKIT_EXISTING_RUNTIME_TEST=1 DEVKIT_TEST_IMAGE=<existing-sh-image> python3 tests/existing_containers_acceptance.py`
uses only its own network-isolated container and named volume. Build first, or set
`DEVKIT_VM_BINARY` to the candidate binary. The test proves project grouping,
registered details/logs with masked environment, revocation, authentication,
confirmation, start/stop history, and unchanged container identity/image/mounts/data.
A scoped Docker wrapper prevents the test server from mutating user resources.
`DEVKIT_QA_HOLD=1` retains the fixture for up to 15 minutes for a browser check and
prints the location of a private fixture login descriptor; create `finish` alongside
that descriptor to clean up early. This flag never retains user credentials.

## Frontend development and checks

Use Node 22.12+ (24 recommended) and pnpm 10.33.0. SwiftDesign snapshots are included in
`frontend/vendor/` with provenance, so installation needs no private package token or
sibling checkout. Dependencies are pinned by `frontend/pnpm-lock.yaml`.

```sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend test
pnpm --dir frontend build
pnpm --dir frontend exec playwright install chromium
pnpm --dir frontend test:ui
go test ./...
go vet ./...
go build -o bin/devkit ./cmd/devkit
```

To use installed Chromium, set `CHROMIUM_PATH=/usr/bin/chromium-browser` for `test:ui`.
The browser suite starts an isolated server on `127.0.0.1:4178` with invented host data.
It covers all six views, anonymous/signed-in controls, exact confirmation targets,
sharing, details, log follow, pairing, system sampling, failed discovery, expired
sessions, theme selection and mobile navigation. Project checks cover list/detail navigation,
worktree resource isolation, project-wide branch links, ambiguous VM assignments, deep links,
reload/back behavior and missing selections. Unit tests pin exact container association and
opaque VM worktree mapping; Go tests retain UUID precedence, duplicate-claim handling and
private-path/command exclusion. It executes no host actions.
Screenshots are written to `/tmp/devkit-swift-*.png`; test artifacts stay gitignored.

For an interactive synthetic preview, run `node frontend/tests/fixture-server.mjs`
after building and open `http://127.0.0.1:4178`. Its password is `demo-password`; it
simulates operations only. For development against a deliberately chosen local devkit
server, `pnpm --dir frontend dev` proxies `/api` to `127.0.0.1:3780`. The production
server retains its same-origin checks; use the embedded build to verify real sign-in
and mutations, or configure a separate authorized test host.

Rebuild and commit `web/dist/` when changing frontend source or `project-template/AGENTS.md`.
The create-project form embeds that file at build time. The frontend CI job rebuilds and
rejects stale assets, while Go asset tests check that HTML references (including theme
boot) are actually served with the correct content type and caching. Release bundles
continue to build directly with Go, using these checked-in assets. Do not hand-edit
`web/dist/`. The standard-library-only backend and its auth/ownership tests remain intact.

### Compare the dashboards locally

After the frontend build, run `PORT=4197 node frontend/tests/fixture-server.mjs --demo`.
Open [classic](http://127.0.0.1:4197/?ui=v1#/projects) and
[WebUI v2](http://127.0.0.1:4197/#/projects) in separate tabs.
This loopback-only server uses synthetic projects and read-only sample secrets.
Use `demo-password` for the demo sign-in. Never enter real credentials.
Stop it with Ctrl+C. The Playwright suite uses the normal fixtures without
`--demo` and tests both interfaces, including session and checkout boundaries.

### Dashboard pre-commit hook

After installing frontend dependencies, enable the versioned hook once per trusted clone
with `git config --local core.hooksPath .githooks`. This replaces Git's hook directory
for this clone and its linked worktrees. If you already use custom hooks, call
`.githooks/pre-commit` from your existing pre-commit hook instead.

Stage changes normally, including with `git add -p`, then run `git commit` without
path arguments. Changes under `frontend/`, to `project-template/AGENTS.md` or to the
three public icons in `web/` trigger a build from a temporary copy of the index.
The hook stages only generated changes under `web/dist/`. It verifies any assets you
already staged. Unrelated commits skip the build. CI still checks the committed output.

If the build fails or staged assets disagree, the commit stops. Review local changes
in `web/dist/` before retrying. If the installed dependencies are out of date, run
`pnpm --dir frontend install --frozen-lockfile` for the staged lockfile.
Run `python3 tests/dashboard_hook_acceptance.py` to exercise the hook in a disposable
repository. To return to the default hooks directory, run `git config --local --unset core.hooksPath`.

### Project creation and document checks

Project creation coverage in `go test ./...` checks complete template copying, notes preservation,
origin and initial commit, duplicate paths/symlinks, concurrency, invalid input, missing identity,
retained partial failures and authenticated action planning. `tests/git_runtime_acceptance.py`
also exercises real HTTP job → CLI stdin → template/Git creation and duplicate rejection using
temporary directories. `DEVKIT_GIT_BINARY` selects the binary. Frontend `test:ui` covers the
Create Project modal, cancel, preserved guidance, duplicate errors, retained input and catalog refresh.

Document tests cover registered main/linked checkouts, empty catalogs, root agent aliases,
read-only guidance, nested creation, preserved modes, stale/concurrent writes, traversal,
links, special/oversized/non-text files and private stdin action plans. The real Git HTTP
acceptance test includes document creation above the old 64 KiB request limit, read/edit,
stale rejection and unchanged Git HEAD. Frontend tests cover Markdown escaping and safe
links; browser tests cover reading, checkout selection, relative links, create/edit preview,
authentication expiry, conflict retention and accepted/cancelled unsaved navigation.

## OpenBao Lite

Unit tests use synthetic credentials, temporary config/state and an in-process HTTP
KV fixture. They cover CAS/inheritance, protocol boundaries, disabled/`never`
cleanup, recovery and overdue-resume barriers, private runtime delivery, migration,
update backup ordering, Git HTTPS matching and preservation of edited agent assets.
The browser secret test verifies generation/metadata/reveal and clearing on
navigation/logout. These do not prove a real OpenBao restore or external DNS/TLS.

```sh
go test ./...
go test -race ./cmd/devkit -run 'TestSecrets|TestSecretCleanup|TestVault|TestGitCredentials'
python3 tests/bootstrap_acceptance.py
pnpm --dir frontend test
pnpm --dir frontend build
pnpm --dir frontend test:ui
# Build into a disposable path, not the running host binary:
go build -o /tmp/devkit-secrets-acceptance ./cmd/devkit
python3 tests/agent_secrets_acceptance.py --devkit /tmp/devkit-secrets-acceptance
python3 tests/vault_terminal_acceptance.py --devkit /tmp/devkit-secrets-acceptance
DEVKIT_GUIDED_SETUP_TEST=1 python3 tests/guided_setup_acceptance.py
DEVKIT_OPENBAO_RUNTIME_TEST=1 python3 tests/openbao_runtime_acceptance.py
# Also requires age and age-keygen (Fedora: sudo dnf install age;
# Debian/Ubuntu: sudo apt-get install age):
DEVKIT_OPENBAO_RUNTIME_TEST=1 DEVKIT_OPENBAO_ENCRYPTED_TEST=1 python3 tests/openbao_runtime_acceptance.py
# Production restore controller: rehearsal, confirmed cutover and rollback,
# all against the same disposable local fixture:
DEVKIT_OPENBAO_RUNTIME_TEST=1 DEVKIT_OPENBAO_ENCRYPTED_TEST=1 DEVKIT_VAULT_RESTORE_RUNTIME_TEST=1 python3 tests/openbao_runtime_acceptance.py
# Add real PTY checks for restore's multi-share/admin prompts and cancellation:
go test -c -o /tmp/devkit-restore-terminal.test ./cmd/devkit
python3 tests/vault_terminal_acceptance.py --devkit /tmp/devkit-secrets-acceptance --restore-test-binary /tmp/devkit-restore-terminal.test
# Includes encrypted recovery of the pre-upgrade backup:
DEVKIT_OPENBAO_RUNTIME_TEST=1 DEVKIT_OPENBAO_UPGRADE_TEST=1 python3 tests/openbao_runtime_acceptance.py
```

The terminal acceptance test uses a real PTY and a synthetic loopback API. It waits
31 seconds at hidden input, then verifies that unseal still reaches the API and
credential input is not echoed. Unit tests cover bounded KV-readiness retries and
permanent-error rejection.

The guided-setup runner builds a temporary Go test binary and invokes the production
`setup` coordinator through a real controlling PTY, with real OpenBao in two uniquely
named local Docker Compose projects and disposable homes/config/state. It uses
writable tmpfs under `/dev/shm` to verify runtime ownership and mode. It covers an
uninterrupted fresh run, interruption immediately after initialization, a 3-share/
2-share-threshold resume, ready reruns, and sealed restart/unseal without reprovisioning.
After a restart with the DNS file missing, the test verifies that it stays absent
until the final share and returns on tmpfs with the expected value and mode `0600`.
The proxy start is stubbed so it cannot supply the file.
The runner also checks native admin login, root revocation, DNS credential persistence, hidden input,
metadata/audit redaction, service-definition generation and both installed agent skills.
Only synthetic credentials are used; recovery material stays in runner memory and is
never written to a transcript. Cleanup removes the disposable containers/data and
checks that pre-existing running containers retain their start identities.

The `TestDNSRestore` Go tests cover native unseal detection, retries, concurrent
changes, private storage checks, redaction and preservation of existing credentials.

Tailscale, DNS, Cloudflare, certificate checks, proxy startup and service-manager
commands use existing test seams. Certificate route configuration is rendered, but
this runner does not start a real proxy/dashboard service or exercise public issuance,
real tailnet enrollment, remote client routing, bootstrap package installation or T3
installation. It selects the supported no-harness setup option. Those boundaries
remain separate host/network acceptance checks; this is a disposable host fixture,
not a complete VM installation. The runner refuses remote Docker endpoints and never
contacts Devbox or uses its credentials.

The OpenBao runner requires Docker, pulls the pinned image if absent, and uses a
unique test Compose project, private temporary bind directory and loopback ports.
It tests real initialization/provisioning, root retirement, restart/manual unseal,
Raft snapshot restore, KV version deletion/restoration, cleanup disabled past expiry,
explicit scope recovery/purge, and metadata/native-audit/container configuration
redaction. The native audit device is declared in server configuration and verified
during provisioning; API audit creation stays disabled. It never
uses deployed credentials or the `devkit-vault` Compose project. Opting in without
Docker is a failure, not a simulated pass.

The restore profile additionally invokes the production recovery controller against
that encrypted fixture: an internal Docker network with no published ports, original
shares, native login, registry/history verification, fresh backend/session identities,
wrong-key/share/login rejection, source preservation, recovery with the source stopped, retained previous data and
idempotent explicit rollback. It verifies that rollback never restores app tokens and preserves a stopped source’s prior state. Release CI enables this profile.
Unit tests inject interruption at every replacement boundary, exercise stale operation
IDs, path/checksum/schema rejection, cleanup after interrupted container creation,
local-Docker enforcement and guards on normal secret operations. Restore terminal
checks use a temporary Go test binary and synthetic input; they cover two hidden
shares, administrator input, SIGTERM/echo restoration and refusal without a terminal.
No test reads a production backup or contacts the deployed Devkit server.

The encrypted profile invokes Devkit's actual backup pipeline with a disposable
Traefik certificate volume. It checks encrypted Raft/registry/cleanup/host/ACME
components, wrong-key and tampered-ciphertext rejection, and proxy restart/partial
output cleanup after encryption failure. It restores into fresh OpenBao bind storage
using the original unseal key, logs in, provisions a new backend identity, and checks
values, inheritance, history, deleted-key recovery and cleanup off. A separate
Traefik volume restores the ACME archive with mode/owner checks and serves the
original generated test certificate through hostname-verified TLS. Test decryption
keys stay in a private `/dev/shm` directory and decrypted components in memory;
all disposable containers, volumes and files are cleaned up. It uses no public CA,
Cloudflare credentials or deployed proxy state. Release CI runs this profile.

The upgrade profile starts with OpenBao 2.7.1 and invokes the real `vault update`
CLI handler for 2.7.2. It checks read-only `--check`, failed encryption blocking the
upgrade, a complete pre-upgrade encrypted backup, preservation of the same bind
directory, target image/version, sealed reads, original-key manual unseal, secret
persistence across another restart, and rejection of an in-place downgrade. It
then decrypts the exact backup named in the update record and exercises the recovery
profile in fresh **2.7.1** storage, leaving the upgraded instance intact. This proves
that recovery route for this patch pair; it does not validate every permitted
minor-version transition. Release CI runs both the normal and upgrade profiles.

Actual public certificate issuance/renewal and real Cloudflare consumers,
and LAN/Tailscale clients still require the operational checks in
[Development secrets](secrets.md#backups-and-updates).

The agent asset runner creates a disposable home and checks all five bundled skills
in both install targets, identity/version, selected-agent missing-file repair and
user-edit preservation. The [project and external-secrets scenarios](agent-scenarios.md)
provide reusable fresh-agent requests and acceptance criteria, with actual results
separate from CLI contract checks. The runner **does not launch agents** or claim
fresh-session discovery. For that separate acceptance, use a disposable enrolled
project and fresh Codex, Claude Code and Google Antigravity sessions in their real
launch environment (including T3 when used). Request a temporary development
password without mentioning the skill. Verify context/list precede creation,
explicit scope, no value in chat/logs, correct UI metadata and runtime injection.
Repeat with a sealed vault and cleanup off; neither agent should use plaintext
fallback or change retention. Record each actual agent/version/result, plus LAN
and remote Tailscale client DNS/TLS/native-login results. Unavailable environments
remain pending. Respect any instruction prohibiting agent subprocesses.

For an explicitly authorized workflow test on an already-used host, keep the trial
binary, config/state, project root, dashboard port and user-service unit separate.
A dashboard connected to the host Docker socket may run share expiry even when
pruning is disabled. Set its `DOCKER_HOST` to a nonexistent private socket and unset
`DOCKER_CONTEXT` to test secrets without giving that dashboard container access;
Docker inventory/launches are then intentionally unavailable. Use a loopback SSH
tunnel and an isolated browser profile. Preserve and restore trial login/cleanup
settings, and use disposable credentials only. If the host has no Git identity,
provide a temporary `GIT_CONFIG_GLOBAL` file for project creation rather than
changing the user's global settings.

The controlled 2026-11-09 Devbox run passed CLI/UI save and generate round trips,
Reveal/Copy equality, anonymous denial, navigation/signout clearing, scope
inheritance, cleanup off/never through a real maintenance cycle, retirement
restoration, and explicit project purge. Secret values were absent from metadata,
history, audit logs and container configuration. Remove test worktrees using Git,
release active branch references before confirmed project-secret purge, stop the
trial dashboard, restore settings and verify the original services afterward.
This workflow acceptance does not substitute for fresh-agent discovery or remote
Tailscale-client validation.

Fresh direct-CLI checks on Devbox on 2026-11-09 used Codex 0.166.0 and Claude Code
2.1.317 with project-local copies of the bundled skill and an independent disposable
vault. Codex discovered the skill from an ordinary password request, checked
context/list, saved in worktree scope and verified runtime injection without
printing values. A fresh sealed-vault request stopped with an unseal request and no
plaintext fallback, Git edits or cleanup-policy changes. Claude discovered the skill
in its runtime inventory but exited before task execution because it was not logged
in; the user deferred its behavioral checks on 2026-11-09. Resume after explicit
authorization and login. These results do not claim T3-adapter
launch coverage or global skill installation on that host.

For isolated live tests, verify CLI resolution using the agent's actual login shell:
Devbox's Zsh startup selected the installed Devkit instead of a PATH-prepended trial
wrapper. A task-local `ZDOTDIR` can keep the test wrapper selected without editing
user startup files. Preserve original traces and inspect completed mutations before
rerunning an agent; successful generation must not be repeated merely to repair
launch bookkeeping. Stop and remove the disposable test processes/vault afterward.

### Agent operation reports and rebuilds

The report tests cover real daemonless Compose parsing, confined local includes/env
files, unresolved interpolation, secret sentinel suppression, full Git identities,
provider failures, VM authority/connection limits, lifecycle contention and rebuild
storage/recovery boundaries. `go test ./...` includes these and existing legacy
rendering, lifecycle and skill-distribution coverage.

`DEVKIT_RUNTIME_TEST=1 python3 tests/runtime_acceptance.py` now also builds a disposable
live app, changes its image behavior and verifies the same URL and SQLite sentinel
survive. It checks build failure, failed health application, blocked stale resume,
same-candidate recovery and stopped staging. Config/state directories are disposable;
fixture teardown explicitly retires only its own operation records before deletion.
`DEVKIT_REBUILD_PREFLIGHT=1` selects the early validate/context/dry-run fixture.
It plans immediately after creation with nested binds, SELinux relabeling, a
file secret, tmpfs and a named volume. It then changes the expected secret file
in the disposable inputs and requires a redacted runtime mismatch. Both dry runs
must preserve the running container, mounts and SQLite sentinel.
`DEVKIT_REBUILD_ONLY=1` selects the complete rebuild fixture. Both still require the
runtime opt-in. Downloaded/build image caches remain; containers and volumes are removed.

VM report checks are synthetic and invoke no lifecycle commands. These report-only
changes do not require restarting real VMs or rerunning guest lifecycle acceptance.
The read-only scenarios in `tests/agent_workflow_scenarios.txt` also cover operation
reports and recovery decisions. Fresh model-session evaluation is separate from
unit/distribution checks: run it only when authorized and the client is available.
Claude access is currently unavailable; do not report its behavioral scenarios as run.

### CLI connectivity fixtures

`go test ./cmd/devkit -run TestPreviewCheck -count=1` exercises the real TCP/TLS/HTTP
probe against a local HTTPS test server with an explicitly trusted test certificate.
Wrong-host and untrusted certificates fail; foreign DNS destinations, redirects and
environment proxies cannot redirect the probe. Test-only transport/trust seams do
not add production overrides. The existing runtime smoke test's `curl -k` is not
certificate verification evidence.

### CLI expansion acceptance

The full Docker runner also emits distinct live/review access-log markers, reads
an exact retained stopped review container without starting it, then dry-runs and
applies JSON GC to one disposable orphan. It asserts exact target outcomes and
unchanged surviving container identities, mounts and SQLite counters. Run the full
profile (without either rebuild-only selector) to exercise these assertions.

On 2026-11-17 the Go suite, vet, build, trusted-TLS fixture, six-skill validation and
disposable Codex/Claude asset acceptance passed. Final review corrected CPU accounting
so guest counters are not counted twice and malformed counters fail safely.
The first Docker attempt could not reach the daemon; after it became accessible
outside the sandbox, exact log checks passed. The existing loopback proxy probe then
stalled during TLS. A bounded probe confirmed TCP connection but TLS timeout, while
the same test proxy returned the expected HTTP 200 through the fixture Docker bridge.
The interrupted run cleaned up its resources; its original evidence was retained.

The runner now bounds both connection and request time. Its default remains
`DEVKIT_PROXY_PROBE=loopback`; use `DEVKIT_PROXY_PROBE=bridge` explicitly on hosts
where Docker published-loopback traffic is unavailable. This changes only the smoke
probe location, keeping the same proxy, Host route, app and lifecycle/data checks.
Neither smoke mode is certificate verification evidence; the trusted-TLS Go fixture
above provides that. Bridge success does not establish published-loopback or remote
LAN/VPN reachability. No host networking/firewall changes are made by the runner.

No deployed services or installed client skills were changed; fresh model-session
scenarios were not run under the single-agent instruction.

The full `DEVKIT_RUNTIME_TEST=1 DEVKIT_PROXY_PROBE=bridge python3
tests/runtime_acceptance.py` run passed on 2026-11-17, including all log/GC/rebuild
assertions and fixture cleanup. Original loopback and successful bridge logs were
retained at `/tmp/devkit-agent-cli-runtime.log` and
`/tmp/devkit-agent-cli-runtime-bridge.log` on the test host. Downloaded/build image
caches remain, as documented by the runner.

### Real-host CLI smoke check — 2026-11-17

The user-authorized server check ran an exact `3b94a04` static binary from a temporary
directory, without replacing the installed `5a1aa86` or restarting services. Projects,
containers, resources, history, shares and GC dry-run reports completed successfully.
Both selected running previews passed host-side pinned private DNS/TCP/trusted-TLS/HTTP
checks with HTTP 200. Exact logs worked for a running preview and an existing stopped
preview; raw log contents were neither displayed nor retained. The dashboard and an
application also returned HTTP 200 with certificate verification from a separate LAN
workstation using normal DNS; direct dashboard LAN resolution passed as well.

Container identities/states/start times, QEMU process/start identities and dashboard
PID were unchanged. The installed binary's doctor report was clean. The temporary
candidate's dashboard-unit warning is expected because its executable path differs
from the deployed service. The candidate reports both installed client skill catalogs
as outdated. Deployment, skill refresh and fresh-model discovery remain separate;
away/VPN-client reachability was not tested. Sanitized evidence was retained privately
at `/tmp/devkit-server-evidence-3b94a04` on the workstation; temporary server files were
removed after collection. No product change was needed following this smoke test.

### Authorized deployment verification — 2026-11-17

After explicit rollout authorization, the tested `3b94a04` binary replaced the previous
server binary and only `devkit-web` was restarted. Exact running binary and served
revision, trusted dashboard/application LAN HTTPS, installed doctor, resource report
and private-preview check passed. All observed container states/identities/start times,
VM identities/inventory, T3 and host configuration were preserved; the vault remained
ready/unsealed. Both server skill catalogs report all six skills current. Prior binary
and skill directories were retained in the host's private deployment directory with
verification receipt and binary rollback command. Project instruction files were not
changed. Fresh-model discovery and away-client routing remain untested.
