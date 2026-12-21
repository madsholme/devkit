# Project recipe

Use `devkit project create` for a new project, or copy/adapt `project-template` into ONE existing project. Give `devkit.json` a unique
project slug per clone on a host. It identifies the web service, its internal port,
and separate live/review Compose files. Common configuration can be factored out
later; the tiny sample deliberately keeps each file self-contained.

devkit was called devbox before. Projects from then keep working: without a `devkit.json`
it reads `devbox.json`, and every `DEVKIT_*` variable (`DEVKIT_URL`, `DEVKIT_IMAGE`,
`DEVKIT_PUBLIC_URL`, ...) is also set as `DEVBOX_*`. Rename the file and variables when
convenient; the old names will go away in a later version.

`devkit.json` also holds the project's hooks: shell commands run with `sh -eu`
in the project root. `prepare` runs before live and review, `check` and `build`
during review, `publish` for `devkit publish`. All are optional except `build`
(review) and `publish` (publishing). Prepare/check must not modify tracked review
inputs. Build must produce `$DEVKIT_IMAGE`. Compose files must have health checks, isolated named volumes,
no fixed container names and no host port publishing in Compose. The explicit
`media_ports` exception below lets devkit allocate Tailscale-bound media ports. Review Compose uses the built
image and has no build entries or source mounts. `DEVKIT_URL` and `DEVKIT_COMMIT`
are available during rendering/building for project configuration. The starter
passes `DEVKIT_URL` to the web process in both modes. When adding a separate
API that checks hosts or origins, copy the `devkit.share.public-url: "true"`
service label and the private URL environment mapping to the API. At startup,
read the optional `DEVKIT_PUBLIC_URL` to admit the selected share hostname
alongside the private one. See [Public shares](shares.md).

The runner does not blindly copy `.env` from another checkout. Pass project-specific
development settings deliberately and generate per-preview connections/URLs. Never
include host secrets in the Docker build context. The supplied `.dockerignore` is
an allowlist for the sample. Rendered Compose config may contain environment secrets;
it is stored privately at `<git-common-dir>/devkit/runs/<preview>/compose.json`.
These are per-preview execution artifacts for restart/cleanup, not a task registry.

## Create a project

Configure `projects_dir` in the host config and create that parent directory first.
Discovery supports up to 128 direct, non-hidden folders, including folders without
a recipe. Devkit checks the limit while reserving the new folder so concurrent
creations cannot take the same remaining slot. Files and symlinks do not count.
Configure `git config --global user.name` and `git config --global user.email` for the
host account running devkit. Then use **Projects → New project** (**Create Project** in classic) after signing in,
or run from any directory:

```sh
devkit project create my-app
devkit project create another-app --remote git@github.com:you/another-app.git --agents-file notes.md
# Read additional instructions from stdin:
cat notes.md | devkit project create third-app --agents-file -
```

The name is 1–32 lowercase letters, digits or hyphens, starting with a letter or digit.
Creation copies the built-in `project-template` into `projects_dir/NAME`: the sample Python
app, message, Dockerfile, live/review Compose files, `devkit.json`, T3 actions, AGENTS.md,
CLAUDE.md and both dotfiles. Devkit sets the recipe's project slug, initializes Git on
`main` and verifies the staged paths and contents against the customized starter
before committing. Global Git ignores cannot omit starter files. Other files added
during creation stay local. If the staged tree differs, creation stops before the
commit and retains the folder for inspection. The binary embeds the starter files
and creates a fresh Git history without cloning devkit.
Adapt the sample app, Dockerfile and recipes together afterward for your own stack.

The optional remote accepts HTTPS or SSH (including `git@host:owner/repo.git`) without
embedded credentials, query strings or fragments. It only sets `origin`: it does not
create a hosted repository, verify remote access, fetch or push. Use an empty hosted
repository when you later publish this new history; importing an existing repository
is a separate workflow.

To create a new **github.com** repository at the same time, select **Create GitHub
repository** in the form or use:

```sh
devkit project create my-app --github-owner YOUR_USER_OR_ORG --github-repo my-app
# Explicitly publish the initial commit and track origin/main:
devkit project create another-app --github-owner YOUR_USER_OR_ORG --github-repo another-app --github-push
```

Repositories are **private by default**. `--github-public` (the form's **Public
repository** checkbox) makes one public. Initial push is off by default; select
**Push initial commit** or add `--github-push` to upload the template and appended
agent instructions. The dashboard repository name defaults to the project name.
CLI owner and repository name are both required. GitHub options cannot be combined
with `--remote`; GitHub Enterprise is not supported by this flow.

Follow [GitHub token setup](secrets.md#github-token-for-project-creation) before using
this option. Create a fine-grained token for the intended owner with **All repositories**
access, **Repository creation: Read and write** (or **Administration: Read and write**)
and **Contents: Read and write** for the initial push. Save it under **Secrets →
Integrations**, service `github`, key `token`, or run `devkit integrations github configure`.
The owner and push option are per-project choices, not global integration settings.

Creation reads `integrations.github.token` from host config using the existing secret
sources (OpenBao, private file, environment or command). A sealed/unavailable source
fails closed before local reservation. `devkit integrations github status --verify`
checks credential acceptance, not the exact creation/write grants; only a successful
create-and-push operation verifies the full workflow. GitHub enforces organization
policies and token permissions.

Creation never adopts an existing repository. It creates an empty remote only after
the local initial commit succeeds, then sets an HTTPS origin. If you request an
initial push, Devkit pushes the verified commit by ID. Later commits and tags stay
local. Devkit then sets `origin/main` as the upstream if `main` still contains
the initial commit. The push uses the host credential for this one operation,
disables hooks, refuses redirects and never force pushes. The token stays out of
the project, Git config, URLs, arguments, job output and history.
Later Git operations require separately configured credentials
(for example an [exact project credential binding](secrets.md#integration-credentials-and-existing-host-import));
the host integration token is not automatically shared with projects.

If GitHub rejects creation or its result is uncertain, the local project is retained.
Inspect the reported GitHub URL before retrying; devkit never retries creation or
deletes remote repositories automatically. If setting origin or pushing fails, the
created remote is retained too. For a failed push, inspect both sides and configure Git
credentials. Run `git push -u origin main` inside the retained project only after
checking that every commit on `main` should be published. If the push succeeded
but tracking failed, inspect the branches before setting the upstream manually.
Do not rerun project creation against an existing local folder.

Additional instructions are UTF-8 text up to 16 KiB, appended under **Project-specific
instructions** in AGENTS.md. Existing devkit guidance stays intact; CLAUDE.md references
AGENTS.md. The modal lets you review that guidance. Instructions travel to the CLI over
stdin and are excluded from job output and history, but are committed in the new project:
do not put secrets in them.

Existing destinations are refused, including empty folders, files and symlinks. Concurrent
attempts cannot overwrite one another. Missing Git identity is reported before creating
anything. If copying or Git fails afterward, the partial folder is retained and its path
is reported; inspect it before manually removing it or choosing another name. Creation
runs no template hooks and starts no containers or VMs. The initial commit is the sole
exception to devkit's rule against committing changes in an existing project.

## Discovering projects before launch

Set `"projects_dir": "~/Work"` in the host's `~/.config/devkit/config.json`, using
whatever directory contains your main project folders. Every immediate non-hidden
folder appears in **Projects**, including folders without a recipe. Git supplies the
main checkout and linked worktrees, even when T3 or another tool places them elsewhere.
The main checkout is Git's original working directory, not necessarily the `main` branch.
Independent clones remain separate; repeated discovery of one repository is deduplicated.
Child symlinks and nested folders are not scanned. Keep explicit `vm_projects` for
VM recipes outside that parent.

Linked checkouts must still report their registered Git common directory and
exact top level. A locked worktree can be used while present. Missing or
replaced paths are excluded from dashboard targets. Operations that require a
complete ownership check, including registered Compose controls, remain blocked
until ambiguous registrations are resolved. Dashboard Git and preview jobs and
linked document saves recheck their selected repository before acting.

Sign in to the dashboard and use **Launch containers** on the main checkout or a
worktree to run `devkit up` there. It needs a Git checkout and a valid recipe whose
`compose.live` file exists (or the default `compose.live.yaml`); it must stay inside
the checkout. A running preview has **Open app** and **Stop containers**;
a stopped one has **Start containers**. Reading the tree never executes hooks.

Associated VMs show their existing **Start**, **Stop** and **Restart** controls;
**Details & connect** opens their inventory and private connection instructions.
Each VM still needs an explicit mapping and lifecycle adapter below. Launching
containers never implicitly starts VMs, and launching a VM never starts containers.

## Read and edit documents

The dashboard's **Documents** tab reads Markdown from the selected project's main
checkout or linked worktree. Root `README.md` and `AGENTS.md`/`AGENT.md` are view-only (case-insensitive names); Markdown under
`docs/` can be created or edited after sign-in. To use the same behavior from the CLI,
run in the root of a registered project checkout:

The reader also displays relative project images and Mermaid flowcharts; see
[document media](dashboard.md#project-documents) for supported formats and limits.

```sh
devkit docs list
devkit docs read docs/plans/release.md
cat plan.md | devkit docs save docs/plans/release.md --expected new --file -
```

List and read produce JSON. `read` includes the exact content and its SHA-256 `version`.
For an edit, pass that version to `--expected VERSION` with the updated content supplied
through `--file FILE` or `--file -` (stdin). `new` only creates a nonexistent destination.
Paths must be non-hidden `.md` files under docs/; nested folders are created for new files.
The current folder must still be registered through project discovery when the save runs.

Saves preserve existing permission bits, use a sibling temporary file and atomic
publication, and serialize devkit saves per checkout. Version checks reject stale edits
and observed external changes. External editors do not share the lock: avoid editing the
same document simultaneously because a change after the final check can still race the
atomic replacement. No existing file is removed on failure, and failed drafts remain in
the dashboard editor. No commits, hooks, fetches or pushes occur. New files and edited
plans appear as ordinary Git working-tree changes.

The individual file limit is 256 KiB of UTF-8 text without NUL bytes. Symbolic/hard links
and special files are refused. Document contents travel to CLI jobs over stdin and are
excluded from job output/history; successful saves record the document path only.

## Existing Compose stacks

To show an existing stack under its project without recreating containers or moving
its data, add explicit registrations to the project's `devkit.json` (preserving any
existing VM entries):

```json
"existing_compose": [
  {"project": "shop-restored", "working_dir": ".validation/restored"}
]
```

Both values must match Docker's `com.docker.compose.project` and
`com.docker.compose.project.working_dir` labels. The directory is relative to this
recipe and must resolve within it. No container-name prefix matching is used.
Discover the project through `projects_dir`, `vm_projects`, or the harness worktree
glob; linked Git worktrees are included. Conflicting claims or incomplete discovery
block registration authority and show a warning. Removing the entry revokes access
on the next request. Registration itself makes no Docker changes.

In Projects and Containers, sign in to open Details and Logs, start a container,
or confirm a graceful shutdown. Start uses the existing full container ID and
preserves the original image and configuration without running Compose hooks. Start dependencies first
(for example PostgreSQL before an API); these are individual-container controls.
The existing container, mounts, certificates, ports and image remain in place.

```sh
devkit start --container EXACT_NAME_OR_FULL_ID
devkit stop --container EXACT_NAME_OR_FULL_ID
```

These are registered existing containers, not disposable devkit previews. They do
not acquire destroy, GC, review, or public-share actions. Registration does not
create a new URL or expose ports: use the original endpoints. Do not launch a
second writer against the same database to turn an active stack into a preview.

Only registered existing containers gain start/detail/log authority; unrelated
containers retain the earlier stop-only behavior. Details use the same environment
masking as previews. Only signed-in viewers can read logs and details. Logs may
contain application secrets. Register only stacks intended for that audience.

## Syncing a project with origin

Each Git checkout in Projects has signed-in controls for **Fetch origin**,
**Sync from origin**, and **Push to origin**. They run the same CLI commands:

```sh
devkit git fetch   # update origin tracking refs; keep working files as they are
devkit git sync    # fetch, then fast-forward the current branch from its origin upstream
devkit git push    # fetch/check, then push this commit to that exact origin upstream branch
```

Sync and Push require an existing commit, an attached branch tracking one branch on
`origin`, and a clean checkout (including staged, untracked and submodule changes).
Finish any merge, rebase, cherry-pick, revert or bisect first. If the branch is only
ahead, Sync retains those commits; use the separate Push action to publish them.
Diverged history is refused. Ignored local files are also protected from overwrite
when origin introduces a conflicting path. A behind branch must Sync before Push. No stashing,
rebasing, resetting, automatic commits, force pushes or upstream creation occurs.
Fetch remains available with local changes. Branch counts describe the last fetch;
opening/refreshing the dashboard never contacts Git remotes.

Configure credentials and the origin/upstream using Git on the host. Git controls
use existing Git/SSH configuration and hooks, do not prompt for passwords, and time
out after two minutes. Errors deliberately omit remote diagnostics that may contain
credentials. Commands serialize across a repository's linked worktrees; avoid
simultaneous manual Git edits while an action runs. Dashboard jobs revalidate that
the checkout still belongs to a discovered repository. Git actions for registered
projects remain available if Docker is unavailable. Successful actions and failures
appear in History. Syncing source does not rebuild or restart its containers or VMs.

## Virtual machines

Use the same `project` slug as your Docker previews, and list the VMs that belong
to it in `devkit.json`:

```json
{
  "project": "swiftconfig",
  "vms": [
    {"name": "native-ubuntu22-task30"},
    {"uuid": "f845843c-ec18-4c42-8298-d8aec5c22286"}
  ]
}
```

Merge `vms` into your existing recipe; keep its Compose settings and hooks. A
VM-only project can use just `project` and `vms`. Each mapping has exactly one
`name` or `uuid`, with at most 128 mappings per recipe. Names are exact and
case-sensitive (no prefix/glob matching); UUIDs are case-insensitive. QEMU gets
its identity from `-name` / `-uuid`; libvirt provides its domain name and UUID.
Find these with `devkit vms --json`. Existing launch scripts need no changes
when they already give their guests stable names. UUIDs are preferable when
names may repeat or change.

UUID mappings take precedence over name mappings. If several active VMs share
a mapped identifier, or different projects claim the same VM at the same priority,
those VMs stay in **Other VMs** with an explanation. The same project can repeat
its mapping across worktrees without causing a conflict. Grouping is informational;
it does not grant access or change VM ownership, lifecycle or SSH authentication.

Recipe discovery uses the host projects_dir folders, Docker preview worktree labels, the harness's worktree glob,
the current CLI directory, and readable QEMU working directories. For nested
working directories it reads the nearest recipe. A working directory only helps
find a recipe: the VM still needs an explicit mapping. No disk-path inference or
recursive home-directory scan is performed.

For a VM-only project outside projects_dir (particularly libvirt), add its directory to the host's
`~/.config/devkit/config.json` so the dashboard can find it independently of Docker:

```json
"vm_projects": ["/home/mads/Work/SwiftConfig", "/home/mads/Work/PlayWarden"]
```

These must be absolute paths or start with `~/`, with at most 128 directories.
Docker discovery is bounded and optional. A failed discovery probe leaves other
sources visible for inspection, but disables VM actions until discovery succeeds.
At most 128 unique recipes are read per inventory refresh. Recipes can use the
legacy `devbox.json` name. Configuration edits take effect on the next refresh
(the inventory cache lasts five seconds); there is no VM or dashboard restart.
Neither project discovery paths nor disk paths are returned in VM API metadata.

### Start, stop and restart VMs

Mappings do not authorize launcher commands. Native stop-only controls may be discovered independently. To enable start/restart and adapter lifecycle control, add `control` to
one unique VM definition. For standalone QEMU or a native engine, wrap your
existing launcher with start and stop commands:

```json
{
  "project": "swiftconfig",
  "vms": [{
    "name": "native-ubuntu22-task30",
    "control": {
      "start": "./scripts/native-vm start",
      "stop": "./scripts/native-vm stop",
      "timeout_seconds": 120
    }
  }]
}
```

The commands above illustrate a project adapter you supply; devkit does not ship
`native-vm` or change SwiftConfig's engine. Commands run as the devkit user with
`sh -eu -c` in that recipe's directory, like project hooks. They receive
`DEVKIT_PROJECT`, `DEVKIT_VM_NAME`, `DEVKIT_VM_UUID` (empty when not selected), and
the corresponding `DEVBOX_*` variables. Both commands are required. The launcher
must give the guest that exact stable QEMU `-name` or `-uuid`, detach it (for
example QEMU `-daemonize`), redirect its standard streams and return. The stop
adapter must request graceful shutdown of only that guest, preserve its disks,
and return. Use your engine's existing shutdown operation; do not use broad
process-name killing. These commands are trusted project code: devkit cannot
make an arbitrary script safe or prevent it from deleting files.

For an already defined persistent libvirt guest, use its UUID and local connection URI:

```json
{
  "uuid": "f845843c-ec18-4c42-8298-d8aec5c22286",
  "control": {"libvirt_uri": "qemu:///session", "timeout_seconds": 120}
}
```

`qemu:///system` is also supported with the devkit user's existing libvirt
permissions. No sudo, remote libvirt URI, VM provisioning or XML changes are
performed. Do not combine `libvirt_uri` with shell commands. Devkit uses native
`virsh start` / `shutdown`, and polls state because shutdown is asynchronous.
See the [libvirt command reference](https://www.libvirt.org/manpages/virsh.html).

```sh
devkit up --vm native-ubuntu22-task30      # start via the configured launcher
devkit start --vm native-ubuntu22-task30   # equivalent; already running is a no-op
devkit stop --vm native-ubuntu22-task30    # wait for shutdown; retain disks
devkit restart --vm native-ubuntu22-task30 # stop, wait, then start
devkit vms --json                         # includes stopped managed guests/control_id
```

Names and UUIDs resolve only within the nearest project recipe, even if it has
no VM mappings. Outside a recipe, a name or UUID must uniquely identify a
discovered definition. If discovery cannot determine the scope, the command
stops before running an adapter or editing a recipe. The opaque
`control_id` shown by `vms` works anywhere and is what dashboard buttons use.
Use `projects_dir` or `vm_projects` above so the dashboard can still discover a VM's recipe after
its last guest stops. Settings are read again when an action runs; removing
`control` revokes it. No VM actions are implicit: `devkit up` without `--vm` is
an alias for the existing Docker `live` command. Docker `start`/`stop` keep their
existing meanings, and `destroy --vm` is unsupported.

Each start or stop step has a timeout (default 120 seconds, maximum 600), including
its command and state polling. A successful start means the process/domain is
running. The guest OS, SSH or applications may still be starting. Restart requires
a running guest and waits for a successful stop before launching its replacement.
For a stopped guest, use `devkit start --vm TARGET`. A timeout reports failure
without escalating to a forced shutdown of a detached guest. Timed-out launcher
process groups are cancelled, including their shell children; a guest incorrectly
left in that group may be terminated too. Launchers must detach guests before
waiting for readiness. Check guest state before retrying. Paused guests must first
be resumed through their existing manager before a restart. Stop is available to
request graceful shutdown, which a paused guest may not be able to complete.

Only one devkit VM lifecycle operation runs at a time on a host, across both CLI
and dashboard. Conflicting definitions, duplicate live identities, provider
mismatches and incomplete process visibility disable control rather than guessing.
Unlike display-only grouping, duplicate control claims across worktrees are
ambiguous even with the same project slug: put control in one discovered recipe
and give worktree-specific guests unique identities. At most 128 discovered
control definitions are supported. Unavailable/missing libvirt domains remain
unavailable, not stopped. Inventory and private connection discovery still work
for guests without lifecycle configuration.

### Clean up a branch or project

Create new linked checkouts in your agent’s dedicated worktree directory outside
`projects_dir`. Keep archives there or in a separate archive location. Devkit
groups registered checkouts by Git common directory. A leftover sibling directory
without Git metadata can appear as its own project. Inspect existing folders
before moving anything, especially VM disks and source mounts.

From any surviving checkout, preview one exact branch or all checkouts that share
its Git common directory. Project names and folder prefixes never select targets.

```sh
devkit project cleanup --branch feature/search --json
devkit project cleanup --all --json
```

Choose the scope and options **before** reviewing. The following example explicitly
removes preview data and unregisters QEMU guests while keeping guest files.

```sh
devkit project cleanup --branch feature/search --previews remove --vms unregister --json
# After inspecting the result, replace PLAN with data.confirmation from that run.
devkit project cleanup --branch feature/search --previews remove --vms unregister --confirm PLAN --json
```

| Option | Default | Other choice |
|---|---|---|
| `--previews` | `stop` retains containers and data. Already stopped groups stay stopped. | `remove` includes exited containers, networks and disposable volumes, including databases. Both actions end active shares. |
| `--external` | `keep` leaves registered existing Compose stacks alone. | `stop` requests graceful stop by exact full container ID and retains data. |
| `--vms` | `keep` preserves guests, registrations and disks. | `unregister` stops registered standalone QEMU guests and edits the owning recipes. Disks remain. Save any files inside a checkout before removing it. |
| `--secrets` | `retire` uses the current recovery policy. | `keep` preserves credentials, for example when retained VMs still use them. |

A branch selects its live previews by exact branch identity. VM recipes and
registered stacks follow its current Git checkout. Inspect them before releasing
the branch. A review belongs to a commit and can serve several branches.
Handle it by exact preview ID or with whole-project cleanup. For a mixture of
saved and retired guests leave VMs on keep and use the individual commands below.
Unregistered guests, libvirt and unrelated containers remain under their existing
managers. Check `devkit vms --json` and `devkit containers --json` separately.

The broker retires the branch's own secret scope or the project and its
descendants. Worktree overrides stay independent of branch retirement. If also
retiring a worktree, record its verified ID before removal and use
[secret retirement](secrets.md#cleanup-is-configurable) on that ID. A checked-out
branch leaves branch or parent retirement pending. Other planned work can proceed.
After authorized Git work releases the branch, run a fresh review from a surviving
checkout and confirm the remaining targets. Keep the registered project root
available until retirement is verified. Devkit never switches or removes branches,
moves user files or changes cleanup policy during this operation.

Review `data.targets` for planned, kept and pending items. An absent confirmation
means there is nothing ready to apply. A changed target or option invalidates
the plan. Cleanup checks the source labels across all containers in each
preview, including its share connector. It checks the reviewed container IDs,
states, auto-removal settings and saved configuration again immediately before
running Compose. A preview with an auto-removing service stays pending when
you choose stop.

Application reports each result and exits nonzero for pending or failed
work. A failure stops the sequence and leaves subsequent planned targets marked
`not_attempted`. Earlier changes remain in effect. If a dashboard job times
out, Docker may still finish a request it already received. Check Docker, VM
recipes and `devkit secrets cleanup status --json` before retrying. No automatic
retry runs.

### Inspect a project before cleanup

Use [the inspection commands](../README.md#inspect-before-cleanup) to review
the current checkout, preview containers and registered guests together.
In `context --json` and `ls --json`, read `saved` only when `saved_known` is true.
A false or missing `saved_known` leaves the association unknown. Check
`complete` and `checks` before using the results. Each cleanup command keeps
its own scope and revalidates the target.

### Clean up standalone QEMU VMs

Cleanup stops a registered guest through its configured stop adapter and removes its
entry from the project recipe. Disks and other guest files are retained by default.

```sh
devkit cleanup --vm native-ubuntu22-task30                # dry run
devkit cleanup --vm native-ubuntu22-task30 --yes          # stop and unregister
devkit cleanup --project swiftconfig                     # list the whole batch
devkit cleanup --project swiftconfig --yes               # clean all registered QEMU VMs in that project
devkit cleanup --project swiftconfig --purge              # preview explicit purge adapters
devkit cleanup --project swiftconfig --purge --yes        # apply those adapters, then unregister
```

Choose exactly one `--vm` or `--project`. VM selection accepts an exact configured
name, UUID, or control ID, using the same current-recipe scope as lifecycle commands.
Project selection uses the exact recipe `project` slug across discovered recipes;
it includes stopped registrations. No name prefixes, arbitrary PIDs or guessed disk
paths are accepted. An unregistered guest must first have an explicit project mapping.

A stopped plain mapping can be removed without lifecycle commands. A running guest
needs its own configured stop adapter; plain mappings alone never permit cleanup to
terminate it. If any selected guest has missing authority, conflicting definitions,
unreadable inventory or an unsafe recipe, the whole batch is blocked before changes.
Use the existing manager for libvirt guests. Cleanup only handles standalone QEMU.

Both dry run and apply require complete discovery. Check the configured project
directories and harness worktree glob, Docker worktree labels, and access to both
local libvirt inventories when a probe fails. A standalone host can omit Docker
and virsh if those integrations are unused. Cleanup blocks if a configured tool
is missing, a probe fails, or a tool disappears during cleanup. An empty harness
glob is fine as long as every matching directory can be inspected.

For optional data removal, add `purge` to the existing standalone control block:

```json
{
  "name": "native-ubuntu22-task30",
  "control": {
    "start": "./scripts/native-vm start",
    "stop": "./scripts/native-vm stop",
    "purge": "./scripts/native-vm purge",
    "timeout_seconds": 120
  }
}
```

This is an adapter you provide, not a devkit-supplied script. It must remove only this
guest's disposable resources and return a failure if cleanup is incomplete. Devkit
does not infer deletion paths or check that arbitrary trusted shell code preserves
shared images; the adapter owns that responsibility. Start and stop remain required.
The purge command receives the same working directory, `DEVKIT_*`/`DEVBOX_*` identity
variables and bounded process-group execution as the other lifecycle adapters. It
runs only with `--purge --yes`, after the guest is confirmed stopped. Libvirt control
blocks cannot include it.

Cleanup holds the lifecycle lock and rechecks process identities and registrations
before each change. After a stop it samples QEMU processes every 250 ms for at
least two seconds, with a five-second verification budget. A replacement blocks
purge and removal without another stop attempt. Cleanup checks again after purge
before replacing the recipe. A supervisor can still relaunch a guest later.
The stop adapter must disable any automatic relaunch before it returns.

Cleanup preserves unrelated recipe fields, VM entries and file permissions when writing.
Symlink recipes are refused; the legacy `devbox.json` filename is retained. JSON
formatting/key order may change. After registration removal the stopped VM disappears
from inventory; starting it through devkit again requires restoring its mapping and
control settings. The disks retained by default remain available for reuse.

A stop timeout never escalates to forced shutdown. Stop/purge failure halts the batch
and retains that guest's registration and all unattempted entries; already completed
targets stay removed and are reported. A successful stop or purge may have happened
before a later failure, so inspect the output before retrying. Successful stop, purge
and unregister steps are recorded separately in history. Observed concurrent recipe
edits abort the operation rather than overwrite them. The lock coordinates devkit
commands; pause external launchers/editors while cleanup runs.

This is a CLI command; the dashboard has no cleanup button. Its next inventory refresh
reflects removed registrations.

## Media ports

WebRTC and other media protocols cannot travel through an HTTP preview route.
Opt a project into direct tailnet media by declaring named UDP/TCP listeners in
`devkit.json`:

```json
"media_ports": [
  {"name": "sfu_udp", "service": "web", "protocol": "udp"},
  {"name": "ice_tcp", "service": "web", "protocol": "tcp"},
  {"name": "turn_tls", "service": "turn", "protocol": "tcp", "target": 5349}
]
```

Names must be unique lowercase letters, digits and underscores, starting with a
letter (at most 32 characters). At most 16 mappings are allowed. `target` is an
optional fixed container port; when omitted, the container listens on the same
port devkit allocated on the host. This is useful for an SFU that advertises its
own listener port. Each mapping gets a distinct port number in 20000–29999.

During **Compose rendering**, devkit supplies `DEVKIT_MEDIA_IP` (the local
`tailscale ip -4` address) and `DEVKIT_MEDIA_<UPPERCASE_NAME>_PORT` for each mapping:

```yaml
services:
  web:
    environment:
      PLENUM_ICE_PUBLIC_IPS: ${DEVKIT_MEDIA_IP:?}
      PLENUM_UDP_PORT: ${DEVKIT_MEDIA_SFU_UDP_PORT:?}
      PLENUM_ICE_TCP_PORT: ${DEVKIT_MEDIA_ICE_TCP_PORT:?}
```

Do **not** put `ports` in the Compose file: devkit inserts only the mappings
declared above, bound to its local Tailscale IPv4. Raw Compose port publishing,
`network_mode`, and fixed container names remain rejected. HTTP/WSS still use
the normal preview URL. Media variables are not available to prepare/check/build
hooks; use them for runtime configuration in Compose.

Allocation is serialized across CLI processes and repositories, checks listening
host sockets and Docker bindings, and reserves stopped previews' ports. Private
port lease files live in `~/.local/state/devkit/media-ports/` (under
`DEVKIT_STATE_DIR` or `XDG_STATE_HOME` when configured). Saved Compose retains the
chosen address/ports across stop/start and [worktree moves](previews.md#moving-a-live-worktree).
Destroy releases the lease. Failed or
interrupted creation without saved Compose is reclaimed on the next allocation.
An unrelated host process can still claim a port before Docker binds it; Docker
then fails startup rather than changing or sharing the mapping. A changed
Tailscale address requires recreating the preview.

Tailnet/firewall policy must permit the selected media ports. These are private
tailnet listeners: a public `devkit share` only shares HTTP, and does not expose
media. TURN-TLS services must provide their own TLS certificate/configuration;
Traefik's HTTP routing does not terminate these raw TCP connections.

## Routes

The web service answers on the preview's host. A project with more than one public service lists
the others under `"routes"`; each route sends part of the preview's traffic to a Compose service:

```json
"routes": [
  {"service": "api", "port": 80, "paths": ["/api", "/admin"]},
  {"service": "core", "port": 8002, "subdomains": true}
]
```

- `paths`: requests to the preview's host whose path starts with one of these prefixes.
- `subdomains`: every host one level below the preview's host, e.g. `acme.<preview>.<domain>`, for
  apps that tell tenants apart by host name. The wildcard DNS record already resolves them; Traefik
  requests a certificate for `<preview>` and `*.<preview>` from its `dns` resolver, one per preview
  (Let's Encrypt allows 50 a week per registered domain). Combined with `paths`, both must match.

`"wait_timeout"` (seconds, default 120) is how long `live`, `review` and `start` wait for every
health check; raise it for stacks that migrate, seed or compile on start.

Routed services join the proxy network like the web service. The web service stays the one that
speaks for the preview: its health, `devkit exec`/`logs` without `-s`, and shares, which publish the
preview's own host only.

Seed data must be idempotent and wait for database readiness. A one-shot service
(such as a separate seed job) must set `restart: "no"` in the live Compose file, or
the restart policy would rerun it whenever it exits. The sample does this
on startup without resetting existing data. For a separate seed service, gate app
startup on its successful completion and make it safe to rerun.

## T3 actions

`project-template/t3.json` includes live preview, rebuild, review of HEAD, logs
and stop. **Rebuild preview** runs `devkit rebuild` in the thread's checkout.
After a successful preflight, type `yes` to run `devkit rebuild --yes` with
fresh checks, or press Enter to cancel. Existing projects can copy the new
script into their own `t3.json`. T3 reads `t3.json` from the repository root
and offers its scripts for import in the project's scripts menu; import them once
per project. They run in a T3 terminal in the thread's worktree, so each thread
drives its own preview. Add project-specific ones there too, e.g. tests through
`devkit exec`. T3 ignores the whole file if any field is invalid; check it against
https://t3.codes/schema/t3.json. This repository's own `t3.json` has test and
dashboard scripts and sets the CRT logo as the project icon.

## Agent integration

Use `devkit agents skills install --project /absolute/path/to/checkout` to install
managed guidance for previews, troubleshooting, VMs and secrets in AGENTS.md and
CLAUDE.md. The new-project template includes the same blocks. Start a fresh agent
session after installation; see [Agent skills](agent-skills.md) for versioning and
preservation of custom instructions.

The preview skill covers `devkit exec`, live previews, bounded logs, exact-commit
review handoff and data-aware lifecycle work. Troubleshooting separates application,
container and private-network failures before repair. Keep the project's own test,
reload and data-retention instructions alongside the managed guidance. Installation
does not authorize public exposure, destructive cleanup or unsolicited host changes.

Use Git worktree commands to discover existing workspaces, regardless of which
harness created them. The harness stays on localhost behind Traefik at
`<host>.<domain>` (T3: localhost:3773, https://t3.dev.example.com). If T3 used
Tailscale Serve on 443 before, remove that mapping only after the new HTTPS endpoint
is ready; clients then reconnect using the new address. Do not enable it again: it
would conflict with Traefik. No unverified automatic worktree hook is required.


### Turn off an individual VM or container

Signed-in dashboard users can choose **Turn off** in Virtual Machines, in a project's
VM list, or in Containers. The confirmation identifies the resource. Existing VM
adapters still take precedence; other discovered VMs get stop-only native controls:
local libvirt shutdown by UUID, or QMP `system_powerdown` for standalone QEMU with
a local Unix server socket (`-qmp unix:/path/to/qmp,server=on,wait=off`).
A relative socket must resolve beneath the running process's current working
directory without symlinks or `..` components. Devkit never searches for a missing
socket. If the launcher changes directories or the socket cannot be verified,
configure one absolute socket for the next authorized launch.
QMP must belong to the current user and the observed process. The guest must handle
its virtual power button. PID/start-time checks reject stale instances; devkit never
sends `quit`, `destroy`, or a kill signal to an observed VM. A VM without QMP or an
adapter explains why Turn off is unavailable. Resume paused resources first.

```sh
devkit vms --json                  # obtain the current control_id
devkit stop --vm live-...          # exact observed instance, stop only
devkit stop --container api        # exact name, resolved to a full Docker ID
devkit stop --container FULL_ID
```

Container stops address only that container, including containers outside devkit
projects. They use Docker's configured stop signal and `--timeout -1` to disable
the daemon's forced-kill fallback. Devkit reports a timeout after two minutes;
Docker may still be awaiting a later graceful exit. Auto-remove containers are
refused because stopping them could remove their data. A configured SIGKILL stop signal is also refused. VM disks, recipes, container
filesystems and volumes are retained. No native restart/start or cleanup authority
is implied by a discovered stop capability. Stopping a proxy/dependency may disconnect
the dashboard. Stopped plain-mapped VMs disappear from live inventory; configured
managed VMs remain listed and can use their existing start adapter.

### VNC and SPICE viewers

SPICE is the default graphical connection in **Connections** when the VM exposes it.
VNC remains available through **Connection type**. Each protocol shows its own
**SSH tunnel** and **Direct (LAN / Tailscale)** sections, with exact host, port,
viewer URI and commands. A dual-protocol VM is labeled **VNC + SPICE** regardless
of argument order. A VNC-only VM still needs SPICE enabled in its launcher before
SPICE can be selected. TLS/socket configurations retain their manual client guidance.

### New Fedora overlays on AMD

On AMD CPU families 16 and newer, the stock Fedora `mcelog` daemon rejects
the processor and can leave an otherwise healthy guest in the degraded state.
The [upstream CPU check](https://github.com/andikleen/mcelog/blob/master/mcelog.c)
explains the cutoff. The Devkit VM skill includes a creator for trusted,
installed qcow2 bases with host CPU passthrough. Run it on the **VM host**
as the normal VM owner, once for each new disk. For example, on Fedora with
the Codex skill installed, use the following in a provisioning script.

```sh
# One-time prerequisite on Fedora AMD hosts
sudo dnf install python3-libguestfs qemu-img
devkit agents skills install
devkit agents skills status --json

# Use an existing private directory and an unused output path
/usr/bin/python3 -I "$HOME/.agents/skills/devkit-vms/create-overlay.py" "$base" "$disk"
```

Keep the base and its backing chain stable and read-only. The creator builds
a temporary overlay, then publishes it only if the destination is still free.
On affected hosts a network-isolated libguestfs appliance checks for a single
installed OS with exactly one `ID=fedora` assignment. It inspects separate
`/usr` and `/usr/local` filesystems read-only. It removes only the stock
`multi-user.target.wants/mcelog.service` link when the unit matches the SHA-256
digest shipped in Fedora 43–45 and has no local replacement, mask or unit-specific
drop-ins. Unknown unit versions and additional mounts at or below `/etc`,
`/usr/lib` or `/usr/local/lib` leave the overlay unchanged. Other CPU families
skip the appliance. Bazzite, other distributions, ambiguous or unrecognized
images, and images without the stock link receive an unchanged overlay. Inspection
errors abort creation. Use a separate first-boot step for installer media
or images that cannot be inspected offline.

After boot, verify `systemctl is-enabled mcelog.service` reports `disabled`
for a previously enabled stock unit and check `systemctl --failed` inside the guest.
To undo the change in a guest, run `sudo systemctl enable mcelog.service` there.
Devkit inventory and lifecycle commands leave guest disks alone. Existing
project launchers need to call the helper when creating disks. Updating the
skill by itself does not rewrite launchers or change existing guests.

### VM connection rule

Agents use the bundled `devkit-vms` skill when creating, changing, starting or
connecting to VMs. Host setup installs it for Codex, Claude and Google Antigravity, even without a vault.
After upgrading, run `devkit agents skills install --project /absolute/checkout`
for each existing checkout that needs managed AGENTS.md/CLAUDE.md guidance. New
project templates already include the VM block. Restart agent sessions to refresh
the skill catalog; other machines need their own installation. These are agent
instructions, not automatic launcher/firewall enforcement.

When creating or changing a QEMU launcher for a devkit project:

- Default new graphical guests to **SPICE without a display password** unless the
  user requests one (`disable-ticketing=on` for this private-only default). Keep VNC
  only as an optional compatibility fallback. Headless guests use guest SSH instead of an invented display endpoint.
- Make each VM reachable **both through an SSH tunnel and directly** on a trusted
  private LAN and Tailscale network. Prefer an explicit private bind the client can
  reach. QEMU SPICE has one bind address: a wildcard serving both networks requires
  a verified deny guard for the allocated ports, allowing only the intended private
  interfaces, source networks and destination addresses, plus loopback for tunnels.
  Apply the guard before listeners start and fail closed on failure or changed host
  addresses; disable unprotected address families. Both methods can use the same listener;
  the tunnel destination must match its bind address. Loopback-only is insufficient
  for direct access. Never expose public access or disable guest SSH authentication to satisfy this rule.
- Reserve distinct ports per VM and document the protocol, private host address, port,
  client URI/command, and both **At home (LAN)** and **Away (Tailscale/VPN)**
  SSH destinations/tunnels. External access uses Tailscale, not a public display port. Configure the private firewall path
  explicitly as part of authorized host setup. Preserve existing guest/viewer credentials
  unless their change is explicitly authorized. If a display password is requested,
  store it with devkit-secrets and fail closed if it cannot be loaded; never silently
  downgrade a password-protected launcher.
- Keep running guests unchanged during inventory/UI work. Migrate old localhost-only
  or VNC-only launchers explicitly, and obtain approval before restarting their VMs.

Devkit discovers these settings; it does not rewrite launchers, open firewall ports,
create a new network proxy or restart guests to enforce the rule. A nonconforming
existing guest shows its available connection and an explanation. For example, with
an authenticated SPICE listener at `192.168.1.20:5931`:

```sh
# Direct from a client with access to that private network:
remote-viewer 'spice://192.168.1.20:5931'
# Or terminal 1 (keep open), using your existing host SSH account:
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:5931:192.168.1.20:5931 operator@192.168.1.20
# Terminal 2:
remote-viewer spice://127.0.0.1:5931
```

## Project credentials

Project and worktree detail pages have a **Secrets** panel supporting single values and paired username/password login entries, with a branch selector
for branch-owned overrides. Enroll the intended checkout explicitly with
`devkit secrets resources register`. Worktree values override branch values, then
project values. Cleanup changes secret state only; existing tools continue to own
Git/worktree lifecycle. See [Development secrets](secrets.md) for CLI use, immutable
context, retirement/recovery and configurable retention, including automatic off.

## Read-only project validation and context

`devkit project validate [--runtime all|containers|vms] [--json]` validates the closest
effective recipe without launching hooks, containers or guests. `--vm TARGET`
selects one exact VM mapping and cannot be combined with `--runtime`. Legacy
`devbox.json` and `DEVBOX_*` aliases remain supported. Missing/invalid recipes,
absent requested components and invalid Compose models fail explicitly. A VM-only
or registration-only recipe does not require preview files.

Compose validation uses the installed plugin without requiring the Docker daemon.
It checks preview isolation, web/route targets and enabled health checks before a
review image exists. A supplied review model needs a build hook; absent optional
review support is a warning. Application interpolation inputs must be available;
validation-only Devkit identifiers are not credentials. Runtime registration
ownership needs Docker access and exact unique registration labels.

Input inspection is intentionally bounded: plain-key YAML, ordinary scalar/list
values, literal short-form local includes and env files confined to the checkout.
Remote inputs, `extends`, quoted mapping keys, aliases/anchors/tags, flow mappings,
long-form include/env-file declarations and unsupported YAML notation are refused
before Compose reads them. Simplify unsupported notation explicitly; ordinary
launch syntax has not changed. Input files are limited to 2 MiB each and 128 tracked
files, with bounded parser output/time. No rendered environment is printed.

`devkit context --json` reports current Git identity (null for non-Git recipes),
saved/runtime preview associations and configured VM associations. Full source SHA,
dirty state and observed image IDs are separate facts. Docker failure preserves VM
results and saved metadata, with unavailable evidence explicit. Context does not
fetch Git, query vault values or record mutations.

For QEMU/libvirt, `devkit project validate --runtime vms --json` checks selectors,
provider/state/authority evidence and observed connection limitations. Plain mappings
grant no launcher control; existing exact-instance native stop capability stays
separate. Opaque launchers are not executed or interpreted as desired hardware.
Stopped listeners, future disk/firmware settings and remote client reachability
remain unknown. No new disk or `qemu-img` probes run. A wildcard bind does not verify
a firewall guard. A public SPICE, VNC or forwarded SSH listener fails validation
even when the guest also has private listeners. The report flags the issue
without publishing the public address or generating client commands for it.

`devkit restart --vm TARGET --dry-run --json` explains the exact configured control
ID, provider, observed state, stop/start sequence and blockers. It performs no
restart, purge, guest login or firewall change. Actual restart still requires user
authority and fresh existing lifecycle checks. There is no `rebuild --vm` command.

## CLI project and container inventory

`devkit projects --json` lists configured project roots, linked Git checkouts,
preview associations and registered containers. `devkit containers --json` lists
all host containers by full ID with observed registration and start/stop capabilities.
Both work outside a checkout and without the dashboard. These observations never
authorize an action; lifecycle commands revalidate ownership and state separately.

Reports use schema version 1 and omit commands, environments, raw labels, credential
sources and Git remotes. Project paths are intentional local inventory metadata.
`live_recipe` means a confined recipe exists, not that Docker is available or launch
will succeed. Unavailable Docker/discovery retains available facts with
`complete: false` and exit 1; a verified empty inventory stays complete. A 30-second
budget bounds command probes. Exit 2 denotes invalid arguments; stdout remains one
JSON object. Human-readable forms omit `--json`.
