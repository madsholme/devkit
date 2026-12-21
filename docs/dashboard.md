# Dashboard

## WebUI v2

The dashboard opens WebUI v2 by default. Existing `?ui=v2` links still work.
Choose **Classic UI** in the desktop sidebar or the phone's **More** menu to open
the same view in v1 in another tab. The v2-only Secrets directory opens
Projects in classic. Bookmark classic with `?ui=v1` before the hash,
for example `https://devkit.<domain>/?ui=v1#/projects`. From classic, choose
**Settings → Open WebUI v2** or the **WebUI v2** footer link.
Both tabs use the same host, sign-in session and data. Changes you make in either
tab affect the same resources. Each version remembers its own theme, compact
layout and last global view.

- On desktop, use the sidebar. On phones, use the bottom bar and **More** for
  Worktrees, History and the system monitor. Tap the metrics on Projects to open
  the monitor. A dash means data has not arrived. The container ratio is omitted
  if inventory is missing or its total is below the host's running count.
  **Virtual machines** appears beside Containers only while at least one VM is
  running. It shows running guests out of the full VM inventory. Paused and
  stopped guests count toward the total only.
- **Containers** groups rows by project. Expand or collapse a group, filter by
  project, or search for a branch, container or image. Each group shows how many
  matching containers are running. **Open project** goes to that project's
  Containers tab. Outside Compose stacks stay separate even if their names match
  a project. Containers without a project appear under **Unassigned**.
  When signed in, choose the key count under **Source** to open secrets
  for the container’s exact worktree.
- **Virtual machines** uses the same collapsible project sections and running
  counts as Containers. Filter by project, running status or display type.
  Search by VM name, project or branch. **Open project** goes to the project's
  Virtual machines tab when Devkit can identify the repository. Guests with
  missing or conflicting project claims appear under **Unassigned**. Expand
  **Connections** on a guest to see its connection options. When signed in,
  choose the key count below the VM name to open its worktree secrets.
  Containers and VMs without a unique worktree match have no key count.
- **Previews** groups live and review previews by project and shows how many
  matching previews are running. Combine the project filter with mode, status,
  sharing or search. Expand a preview to inspect its services and history.
  When signed in, the key under **Source** counts secrets saved in that
  preview’s worktree. Select it to open **Preview secrets** without leaving
  the list. The dialog also includes inherited secrets.
- **Worktrees** groups checkouts by project and counts those with uncommitted
  changes. Filter by Git status or preview presence, or search for a branch,
  path, commit or preview. Unavailable Git status is shown separately.
  Choose a branch to open its checkout. When signed in, choose the key count
  below the Git status to open secrets saved in that exact worktree. The
  count excludes inherited entries. **Open project** in either view goes
  to the project's Worktrees tab. Unmatched repositories and previews remain
  visible without a project link. A preview with a missing checkout can still
  appear under its uniquely matched repository, but cannot open checkout secrets.
- **History** groups events by project, newest first within each group. Each
  collapsible header counts matching events and failures. Filter by project,
  outcome or initiator, or search for a project, action or target. **Open project**
  goes to the project overview. Classic UI keeps its daily timeline.
- Search Projects by name, path, branch or runtime. Switch between list and grid.
  The amber count includes local changes across all checkouts. Open a resource
  count to see the matching project section. When signed in, the key shows
  the total across all active scopes and opens the project’s Secrets tab.
  Press `/` to focus the current search
  field or open preview search on pages without one.
- **Secrets** in the sidebar or the phone header opens `#/secrets` after
  sign-in. Each collapsible project header shows its total saved secrets,
  shared and branch counts, and matching checkouts. **Local secrets** shows
  entries saved in each worktree, excluding inherited secrets. A dash means
  the count is unavailable. Filter by project, checkout type or preview presence.
  Choose **View secrets** to [find or copy a credential](secrets.md) for a checkout.
  **Project secrets** opens the shared scope, like the key on Projects.
- Settings includes the same SwiftDesign quick picker as PlayWarden. Choose
  **System**, **RN**, **RN Light** or **SW Light** to preview a theme while
  keeping the menu open. **All themes** includes the default v2 **Light** palette.

## Classic dashboard

https://devkit.<domain>/?ui=v1 is titled with the host's name (its hostname, or `name` in the host config)
and preview domain, and shows whether the harness (e.g. T3) and Traefik are up; the certificate
appears there only when it expires within three weeks. The header offers sign-in, and the gear menu holds sign-out and the theme;
the footer shows which devkit commit runs. Below is a CPU/memory/disk/containers summary bar (it
also mentions reclaimable Docker data from 5 GB up) that opens a system monitor: 10-minute history, swap,
per-container usage, top host processes and Docker disk use. Containers and processes
are sampled only while it is open.

After signing in, open a Git project and choose **Clean up**. A worktree detail
page starts with its branch selected. For a branch that is no longer checked out,
choose **One branch** and enter its exact name. Select **Review cleanup** to
inspect [targets, defaults and pending work](projects.md#clean-up-a-branch-or-project).
Changing any option clears the review. **Apply cleanup** runs the CLI as a job.
Check the output for pending secret retirement even if other actions succeeded.

Use **Settings → Compact layout** to reduce spacing in the header and inventory rows.
The preference stays in this browser and works with any theme.

Projects, Previews and Containers show the filtered count alongside the total.
Use **Clear filters** to reset the current view, or press Escape in search to clear just the text.
Projects can show only repositories with linked worktrees or reported changes in any checkout.
Previews can filter by the presence of a public share, independently of running status.
Containers can filter by Devkit management, existing stack registration or neither.
On phones, container details, port bindings and actions stack within each row.

The SwiftDesign navigation offers six views, remembered per browser. New links use `#/projects`,
`#/previews`, `#/containers`, `#/vms`, `#/worktrees` and `#/history`; existing links without
the slash continue to work. Projects, Previews, Containers, Virtual machines and Worktrees
show totals for their global inventories in the menu. Worktrees includes main and linked
checkouts; container and VM counts include stopped and unassigned resources. Counts refresh independently
of the selected project or local filters; a dash means the initial inventory has not loaded.
On narrow screens, use the navigation menu beside the logo:

- **Projects** (default for new browsers): a searchable directory of repositories and project
  folders, following SwiftConfig's host list/detail flow. Configure `projects_dir` in the host
  config to discover projects before anything runs. Open a project for **Overview**, **Documents**, **Worktrees**,
  **Containers** and **Virtual machines**. The top menu always remains global.
  On narrow screens, each directory entry stacks its checkout details and resource counts.
  Project and worktree menus wrap so every section is reachable without sideways scrolling.
  Overview shows project information and the main checkout. Worktrees includes the main and
  linked checkouts; selecting one opens **Information**, **Containers** and **Virtual machines**
  scoped to that checkout. Project-wide runtime tables show worktree/branch links. Search is
  preserved when returning to the directory, including after a reload.
  Signed-in users can launch containers, control configured VMs, and fetch/sync/push each Git
  checkout. Sync only fast-forwards a clean branch tracking origin; Push stays a separate action.
  Folders needing recipes remain visible. Project, container and VM discovery fail independently;
  errors retain previous inventory with a visible warning. Paths and Git metadata are readable
  just like the global Worktrees view; recipe commands and VM disk paths are never returned.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/project-overview-dark.png">
  <img alt="A project overview with local worktree, container and virtual machine tabs" src="images/project-overview-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/project-worktree-dark.png">
  <img alt="A selected feature worktree showing only its containers, with branch links and runtime controls" src="images/project-worktree-light.png">
</picture>

### Project resource ownership

Registered containers use their existing checkout mapping. Managed preview containers join to
an exact preview worktree and a unique service container ID. An unrelated Compose project with
a similar name is not added to the project. Resources with a known project but an unavailable
or conflicting checkout are labeled **Unassigned worktree** at project level.

The VM inventory supplies an opaque `worktree_key` when one discovered recipe claims the guest;
`/api/projects` checkout rows supply the corresponding key. UUID selectors take precedence over
names. Shared worktree claims stay project-level with an explanation, and conflicting project
claims stay in the global VM inventory. Stopped configured VMs follow the same rule. No raw VM
recipe/discovery paths or lifecycle commands are added to the public VM response. These keys
are presentation metadata, never action authorization. A VM without an exact worktree key is
not assigned to a branch by matching its name. If multiple repositories use the same recipe
project name and no exact checkout is known, the VM remains in the global inventory.

Project detail links encode the discovered project path as `#/projects/<encoded-path>/overview`.
Other sections are `worktrees`, `containers` and `vms`; a selected checkout uses the `tree` query
parameter and its local tab uses `resource`. Reload and browser back/forward retain this scope.
Missing projects or worktrees show a return link instead of selecting another target.

The remaining global views are:

- **Previews**: mode, health, branch/commit, uptime and URL. Below 768px, previews stack into compact entries with actions directly beneath their metadata, so no sideways scrolling is needed. Expanded service details stack with labels and wrap long paths and image names. Desktop keeps a bounded table with wrapping health summaries and metadata so Actions stay on screen. Click a preview name or its arrow to expand the same service information; each running row lists its private URL and, while shared, its public URL. Each address has its own link and copy button. Signed-in **Actions → Secrets** opens an overlay with that preview’s exact checkout secret context, including inherited values, without leaving the preview list. Use the overlay to refresh, copy or reveal effective secrets. WebUI v2 also filters by name. Scope selection, registration and editing stay on the project Secrets page. The overlay is disabled if the checkout is missing or ambiguous. Opening the overlay never reveals secret values automatically; closing it clears revealed values and preserves the preview filters and expanded rows. A live preview shows its
  worktree's current commit and uncommitted changes, a review how far its worktree has
  moved on. Expand one for all its containers with ports (a routed port lists where it
  answers: paths such as `/api` as links, subdomain routes as `*.<preview>`), plus signed-in Details and Logs.
  Details include health status, networks, mounts and masked environment. Logs
  offer recent lines or live follow. The list marks previews whose source was
  confirmed removed. Always check a fresh `devkit gc` dry run before applying.
- **Containers**: all running and stopped Docker containers on this host, including
  containers outside devkit. Filter by name, project, image, ID or status. Rows show
  state, image, project and configured host-to-container port mappings (mappings may
  be inactive while stopped). Managed preview containers retain Details/Logs links;
  registered existing stacks also offer Start, Details and Logs and appear in their owning project checkout. Registration preserves runtime and endpoints; see [existing Compose stacks](projects.md#existing-compose-stacks). Unregistered containers offer confirmed Turn off where safe and gain no detail/log access. `/api/containers` exposes only this inventory metadata,
  never raw labels, environment, mount paths or commands. Probes are bounded to five
  seconds, 512 containers and 2 MiB per batch. Errors retain the last result with a
  visible warning and Refresh button. The tab refreshes while visible.
- **Virtual machines**: active standalone QEMU and libvirt VMs grouped by project, with display/headless icons,
  allocated RAM/vCPUs, disk capacity, graphics and host CPU/resident-memory usage. Expand
  **Connections** for separate SSH tunnel and direct connection details, with SPICE preferred. See below.
- **Worktrees**: each repository's worktrees with their last commit, uncommitted
  changes, upstream distance and preview.
- **History**: what devkit did, grouped by project in v2 and by day in classic. The tab
  counts failures of the last 24 hours, and an expanded preview lists its last few events.

The dashboard reads Docker, Git, QEMU processes and libvirt. Overlapping readers
share successful Docker and Git observations for two seconds. Refresh requests
new data, and completed jobs invalidate the display cache even on failure. VM
inventory keeps its separate short cache. Registration, protected reads, action
planning and cleanup always check fresh evidence. Inventory requests have a
15-second budget with up to five seconds per Git or Docker probe and 2 MiB per
structured batch. Git-only projects remain available when Docker fails. A failed
Git status check means changes are unknown.

The interface uses SwiftDesign components and SwiftConfig’s navigation, typography and table
layout. The settings menu offers all shared themes, including RN, RN Light, high-contrast
options and Match system. The initial theme is RN (dark); existing light/dark/auto choices
are migrated. Theme selection stays local to the browser.

Anyone who can reach the dashboard can read inventories, project documents,
summary metrics and event metadata. Host process summaries omit arguments.
For actions, container details and logs, set a password on the host with
`devkit web password`; only a salted PBKDF2 hash is stored, in `~/.config/devkit/config.json`.
A browser that signs in can for 7 days start, stop, share, unshare and destroy previews,
start a live preview or review HEAD for a worktree, and clean up previews of removed
worktrees; changing the password signs every browser out. Each action runs the `devkit`
binary itself, as the CLI would, and the page shows its output live. The server only
accepts known host targets (or a new child of projects_dir for explicit project creation),
requests from the dashboard's own page, and an explicit confirmation for destroy and clean-up; five wrong passwords lock an address out for five
minutes. `exec` stays in the CLI.

With the T3 harness, a signed-in browser also gets **Pair device** beside the host services: it
shows a QR code, link and code from `devkit pair` that connect one phone or computer to T3 Code
within 10 minutes. devkit asks the `t3` version the T3 service runs (`t3 auth pairing create`),
returns the link to that page only, without keeping it, and records only that a pairing happened.

## Diagnostics and job limits

Both preview and registered-container details and logs require a valid session.
Without a web password these views are unavailable. Sign in, then explicitly
reopen the view. The browser clears diagnostic content on sign-out or session
failure. Details omit commands, entrypoints, arbitrary labels, health commands
and probe output. Only validated `MODE`, `DB_HOST` and `TZ` values can appear
unmasked. Application logs are raw and may contain sensitive data.

Snapshots are limited to 4 MiB and eight seconds. Live follow ends after 15
minutes, on disconnect or at session expiry. The server rechecks the session
at least once per minute. The browser keeps up to 5,000 lines and 4 MiB,
including unfinished lines. Truncation and ended streams are marked.

The dashboard accepts up to eight running jobs. A job keeps the newest 1 MiB
of output on both server and browser. A gap in the absolute byte cursor means
earlier output was discarded. Completed jobs expire after one hour or when
more than 32 are retained. Closing the page does not cancel a job. The normal
deadline is 30 minutes, extended for longer declared Compose health waits.
After a timeout, check the target and history before deciding whether to retry.
The command may have partially succeeded. No action is replayed automatically.

## Create Project

On the Projects directory page, **New project** (**Create Project** in classic) opens a signed-in form for a name,
optional Git remote and additional agent instructions. The form shows the destination
under the configured `projects_dir` and the preserved devkit guidance. It copies the
complete starter template, initializes `main`, and makes one initial commit. An optional
remote only sets origin locally. Alternatively, **Create GitHub repository** accepts a
user/organization owner and repository name. Repositories start private; **Public
repository** is explicit. **Push initial commit** starts unchecked and uploads the
starter files and appended instructions only when selected. The host GitHub integration
must be configured first under **Secrets → Integrations**, service `github`, key `token`.
Follow [GitHub token setup](secrets.md#github-token-for-project-creation) for permissions,
safe storage and verification limits. Owner and push are selected for each project.
Existing destinations are refused; validation errors
keep your entries in the form. Successful jobs refresh the project catalog and global
counts. See [project creation](projects.md#create-a-project) for CLI usage and failure handling.

## Project documents

Open **Projects → a project → Documents** to read plans, specs and other Markdown
under `docs/`, including nested folders. Choose the main checkout or a linked worktree
from the checkout selector. The file list also exposes root `README.md`, `AGENTS.md` or `AGENT.md`
(case-insensitive names) as read-only documents. File and checkout choices are deep-linked
in the URL. The sidebar's **View** selector offers **Folder tree**, **Files only** (filenames without
folders or paths), and **Flat paths** (full relative paths). The choice is remembered in
this browser. Search works in every mode; hover a file to see its full path when names
repeat. Switching views keeps the selected document, draft and tree expansion state.
**Show** filters by **All documents**, **Milestones**, **Plans**, **Specs**, or **README**.
Milestones match path tokens such as milestone, milestones, m1 and m2; Plans match
plan/plans; Specs match spec/specs/specification/specifications. README matches the
filename README.md. Matching is case-insensitive and combines with search in all views.
A milestone under plans/ appears in both categories. Filtering keeps the open document
and draft intact.
Expand folder rows in the file tree, or use **Expand all** / **Collapse all** above it.
Search matches full paths and automatically expands matching folders; clear search to
restore your previous expansion state. Arrow keys navigate and expand/collapse the tree.
The selected document’s parent folders open automatically. Use **On this page** to
navigate longer plans.

The reader formats headings, lists, tables, quotes and code blocks. Relative Markdown
links open another supported document in the same checkout. Markdown images and HTML `<picture>`, `<source srcset>` and `<img>` render local images
relative to the selected document and checkout. PNG, JPEG, GIF, WebP and SVG files up to
8 MiB are supported, including root logos; hidden paths, links and special files remain
blocked. SVG responses are sandboxed. Other raw HTML remains inert text. External HTTP(S)
images show **Load external image** and contact that host only after a click, without a
referrer; remote picture sources are omitted in favor of the image fallback. External
HTTP(S) links open separately. Other project source/assets are not served.

Fenced `mermaid` blocks render flowcharts (`flowchart` or `graph`, with a direction such
as `LR` or `TD`). Wide diagrams scroll horizontally; **Diagram source** reveals the code.
Invalid or unsupported diagrams keep their source and an explanation. Rendering is lazy,
limited to 20 diagrams per document, 20,000 characters and 250 edges per diagram.
Author Mermaid configuration, extended image/icon shapes and external resources are
not supported. Other Mermaid diagram types stay as readable source. The same media
rendering is used in the editor's Markdown preview.

Click any displayed picture or flowchart to open a large viewer. **+ / −** zoom in/out,
**Fit** fits the media to the window, and **100%** shows its natural size. Use the mouse wheel
directly to zoom around the pointer, without a modifier key.
On touch screens, pinch with two fingers to zoom around their midpoint. Drag with the
mouse or one finger to pan. These gestures affect only the media canvas, not page zoom.
Keyboard shortcuts are `+`, `-`, `0` (100%) and `F` (Fit). Escape or Close returns focus
to the item you opened. The viewer preserves the active picture source, resets when
the document changes, and releases temporary diagram images when closed.

**New document** and **Edit** require sign-in. The checkout must belong to the
displayed project. If it disappears during editing, saving is disabled and the
draft stays open. Enter a path inside docs/ (for example
`plans/release.md`), write Markdown and use **Preview Markdown** before saving. New parent
folders are created as needed. Saves leave ordinary uncommitted changes in the selected
checkout; no Git commit or hook is run. Root README and agent guidance cannot be edited here.

A stale version, an existing new-file destination, or a failed save leaves the editor's
draft intact. If another tool changed a plan, copy your draft before reloading and reconcile
it with the new disk version. There is no force-overwrite button. Unsaved navigation asks
before discarding your draft; refresh/close uses the browser's unsaved-change prompt.
Drafts live in the current page, not persistent browser storage.

As with other dashboard reads, these files are visible to anyone who can reach the
private dashboard. Use docs/ for material suitable for that audience. Files must be
regular UTF-8 Markdown up to 256 KiB; hidden paths, symlinks, hardlinks and special files
are excluded. The listing stops at 1000 documents, 5000 scanned entries or 16 nested
levels and reports omissions. See [document CLI](projects.md#read-and-edit-documents).

## History

WebUI v2 matches recorded checkout paths, project names and control IDs to the
current inventory. For preview actions without a path, it uses the exact preview
name from the inventory or a successful launch in the loaded history. Checkouts
missing from the inventory have their own sections by recorded path without a
project link. Host-wide operations appear under **Host activity**. Events with
no usable target or conflicting matches remain visible under **Unassigned**.
These groups can change as inventory and history change. They do not modify the log. Opening all events from an expanded preview
clears other history filters and searches for that preview.

Every command that changes something records an event: project creation, setup, proxy up, a DNS record
setup created, live and review (created or resumed), start, stop, destroy (including `gc`), prune, publish, share, extend, unshare,
shares that expired and leftover tunnels or DNS records removed. QEMU cleanup records
successful stop, purge and registration removal separately so partial work remains visible. A failed command is
recorded with a safe summary. Each event says who caused it: `cli` (also T3 actions),
`dashboard`, or `auto` for what the web service does by itself, such as expiring shares or the daily prune.
The log is one JSON line per event in `~/.local/state/devkit/history.jsonl`
(`$XDG_STATE_HOME/devkit` if set). At 1 MB it moves to `history.jsonl.1`, replacing the
older one, so about the last two megabytes are kept. Read it with `devkit history`
for local detail. The dashboard and `devkit history --json` expose validated
metadata and outcomes without free-form detail, including for rotated events.
Pre-upgrade files may still contain sensitive diagnostics. Keep them private.
The upgrade leaves them intact.

`devkit web` binds to 127.0.0.1 and `web.port` (3780). `devkit setup` installs it as the user
service `devkit-web`, and Traefik publishes it at `devkit.<domain>` on the tailnet. Repositories
appear from `projects_dir`, a preview, or a worktree matching the harness's `worktrees` glob.
The Projects tree also includes explicit `vm_projects` folders. See [project discovery](projects.md#discovering-projects-before-launch).

## Virtual machines

`devkit vms` lists the same inventory in a terminal; `devkit vms --json` returns the
read-only `/api/vms` response. Discovery needs no recipe, but project grouping uses
explicit `vms` name/UUID mappings in each project recipe (see [VM project mappings](projects.md#virtual-machines)).
Unmatched or ambiguous VMs appear under **Other VMs**, after the project groups.
Each VM includes a `project` slug (empty if unassigned) and, for conflicts, a
`project_note`; JSON remains a flat list. Filters match project names as well as VM
names. Group counts reflect the filtered rows.
The dashboard refreshes VMs while the Projects or VM tab is visible (every ten seconds, pausing
while a VM control has keyboard focus). It retains expanded connection sections.
A failed libvirt provider is a warning; other VM sources and Docker stay usable.

Discovery covers readable `qemu-system-*`/`qemu-kvm` processes and active domains
from `qemu:///session` and `qemu:///system` when `virsh` is installed. Session VMs
belong to the account running devkit. Guests with the same UUID deduplicate against
QEMU processes. Stopped guests with lifecycle settings remain listed; other stopped
libvirt definitions are not listed. Stopped standalone guests have no process to
inspect, so their allocation/display fields are unavailable until started. Standalone state means
host process state; it cannot tell whether the guest CPUs were paused via QMP.
Display type comes from configuration, not a check that a desktop has booted.

- A terminal icon means headless (`-display none`, `-nographic`, or no libvirt graphics).
  A monitor icon means a configured display. Unrecognized settings show **Display unknown**.
- RAM and vCPUs are configured allocations. Disk capacity is virtual capacity, excluding
  firmware and CD-ROMs, not host disk consumption. Simple local raw/qcow2 drives and
  libvirt block statistics are supported. Advanced standalone `-blockdev` graphs,
  network storage and unreadable disks may show **Unavailable**.
- CPU is sampled host usage: 100% means one core, and four busy vCPUs can reach 400%.
  The first sample is pending; the CLI's one-shot inventory has no CPU baseline.
  Resident memory is QEMU's host RSS, including overhead, not guest memory usage.
- Graphics lists configured virtual adapters. PCI passthrough is only called a GPU
  when host PCI class information confirms it. GPU utilization is not collected.

### Connecting from another device

Use the generated commands on your client computer, connected to the tailnet or
otherwise able to SSH to this host. They use the devkit user's account and configured
Tailscale IP (or detected tailnet IP, falling back to the hostname). Substitute your
SSH alias if you use a different destination/account. SSH authentication and host-key
verification remain your existing configuration; no private keys are read by devkit.

For SPICE on port 5931:

```sh
# Terminal 1 on your computer; keep this running:
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:5931:127.0.0.1:5931 mads@100.64.0.1
# Terminal 2 on your computer:
remote-viewer spice://127.0.0.1:5931
```

VNC uses `remote-viewer vnc://127.0.0.1:<port>`. Install the client with
`sudo dnf install virt-viewer` on Fedora or `sudo apt install virt-viewer` on Ubuntu.
If a local port is busy, change the first port in `-L` and the client command to the
same free port. End the tunnel with Ctrl+C. Display passwords are entered in the
viewer; devkit never reads or returns them.

Headless QEMU `-netdev user`, `-nic user`, and `-net user` TCP `hostfwd` entries to
guest port 22 get a private SSH tunnel and an SSH command that asks for the guest
username. Add your existing `-i` identity option if required. devkit does not infer
usernames, keys or bridged guest IPs. A headless libvirt guest also offers a serial
console through `ssh -t ... virsh --connect ... console <uuid>`; this requires a
configured guest serial console and libvirt permission. Ctrl+] leaves that console.

Open **Connections for <VM name>**. SPICE is selected by default when discovered;
choose VNC or Guest SSH in **Connection type** when available. The two sections keep
SSH tunnel steps separate from direct host, port, URI and copyable commands. This
same panel appears in project VM lists.

**Direct (LAN / Tailscale)** requires a listener reachable from your computer. For
example, a SPICE listener bound to `192.168.1.20:5931` shows:

```sh
remote-viewer 'spice://192.168.1.20:5931'
```

The SSH tunnel for that same VM forwards to `192.168.1.20:5931` on the host,
so both methods reach the same listener. Direct guest SSH likewise uses the discovered
private host address and forwarded port, prompting for the guest username.

The SSH section explicitly shows **At home · LAN** and **Away · Tailscale** variants.
Choose a LAN destination while on the home network; while away, connect your computer
to Tailscale and choose its destination. Both forward to the VM's actual listener;
the second viewer/guest-SSH command is the same. Serial consoles also show both SSH
destinations. Direct endpoints carry the same network labels. A LAN-only direct
listener can still be reached from away through the Tailscale SSH tunnel, without
opening the display port publicly. A loopback-only listener uses a tunnel in either
location. No public-internet endpoint or router forwarding is created.

Discovery accepts loopback, wildcard, private LAN IPv4/IPv6 and Tailscale's shared
address range. An explicit private listener shows its exact address. A wildcard
listener shows matching-family private addresses assigned to the host (IPv4 for
`0.0.0.0` or an omitted QEMU address, IPv6 for `::`); common Docker/libvirt guest-bridge/veth and inactive interfaces are excluded from
host destination suggestions. Other bridge/VPN addresses may require client routing. An omitted libvirt listener address does not advertise direct access. Reachability is not probed or guaranteed: select an address
your client can route to and allow the connection in the host firewall. Loopback-only
listeners remain tunnel-only and explain the launcher change required for direct access.

Public/link-local addresses, Unix display sockets and TLS-enabled SPICE retain manual
client-configuration guidance. No display port is opened, no VM is modified, and VM
connections are not published through Cloudflare. Direct displays require a trusted
private network (Tailscale encrypts traffic); keep viewer authentication enabled.
Devkit never reads display passwords or SSH keys. Anyone who can read the dashboard
can read this sanitized connection inventory. See the [VM launcher rule](projects.md#vm-connection-rule).

### VM lifecycle controls

VMs with [project lifecycle settings](projects.md#start-stop-and-restart-vms) show
Start when stopped, and Turn off/Restart when running, after you sign in. Plain VM
mappings do not authorize adapters; discovered native QMP/libvirt instances may separately offer stop-only Turn off. The page lists stopped managed guests too; register
VM-only projects through host `projects_dir` or `vm_projects` so their recipes remain discoverable.
Unavailable providers or conflicting definitions show an explanation instead of
action buttons. Paused adapter-managed guests offer Turn off; resume with their existing manager
before restarting.

Buttons run the same CLI commands through the dashboard's authenticated job
system. The job window shows progress/errors, then refreshes VM state. A failed
stop prevents restart. There is no dashboard VM destroy action or public display tunnel.
The CLI [QEMU cleanup command](projects.md#clean-up-standalone-qemu-vms) can stop and
unregister guests by name or project, retaining files unless an explicit purge adapter
is requested. Removed registrations disappear on the next inventory refresh.
The API adds `control_id`, supported `actions`, and optional `control_note` to
managed rows, without exposing recipe paths or launcher command text.


Turn off is available to signed-in users for individual active containers and VMs
with an existing adapter or verified native shutdown capability. Each action confirms
the resource and uses the CLI job flow; VM/project and container inventory refresh
when the job finishes. Anonymous users see a sign-in hint. Unsupported/paused resources
show their reason. This does not grant container log/detail access outside managed
previews or introduce deletion/force-off controls. See [projects](projects.md#turn-off-an-individual-vm-or-container).
VNC and SPICE can both appear under Connections, each with its own tunnel and
direct details; the VM must actually expose the selected protocol.

## Building the dashboard

The Vue frontend compiles into `web/dist/`, which is embedded in the Go binary. Released
hosts need no Node runtime, CDN, or SwiftDesign checkout. To change the dashboard, see
[frontend development and checks](testing.md#frontend-development-and-checks). Go-only
builds use the committed production assets; frontend edits must regenerate them before
building the binary.

## Secrets

Choose Single value or Login when creating an entry. A login stores its username and password together, with separate reveal/copy controls and optional environment-variable mappings. The tab counts each login once; metadata does not expose either field.

Project tabs show counts for Documents (files in the selected checkout) and Secrets (active saved entries across all project scopes). Worktree Secrets badges count entries owned by that worktree. Secret counts require sign-in; unavailable counts show a dash. The Secrets panel provides separate scope and worktree/branch dropdowns (including a single checkout), explains project → branch → worktree inheritance, and identifies the selected branch and checkout path. Worktree-owned secrets stay local to that checkout; they do not appear in the parent branch even when both are labelled `main`. Per-secret History opens a dismissible modal with version timestamps/status and no values. The panel reveals values within their own rows, and provides copy icons without displaying values.

Project/worktree **Secrets** panels and **Settings → Secrets** require sign-in for
metadata and values. Reveal/copy requests are transient responses outside retained
action jobs; values clear on navigation/logout and after 30 seconds. Settings
include OpenBao status/native UI, manual update preview, encrypted backups,
integration credentials, agent skill repair and cleanup durations/`never`/automatic off.
All operations have [CLI equivalents](secrets.md). A sealed vault also prevents
authenticated dashboard access; use terminal unseal/recovery independently.

If the server returns a new confirmation token, your change has not been applied.
The dashboard replaces the preview with the latest settings or affected scopes
and deadlines. Review the changes and confirm again, or cancel. The dashboard
never retries automatically. Signing out or changing scope clears the review.
The dashboard checks the selected scope's owner before saving, generating,
rotating, deleting or restoring a key. Reveal, copy and history check the
effective owner, including inherited keys. If the owner changes, for example
after a Git branch switch, the dashboard stops the operation and reloads the
list. Check the scope and select the key again. Writing and retirement stay
disabled until the context and key list agree on the owner.

Editing a login starts with that scope's own environment mappings. A new
override starts with the effective inherited login's mappings. Review the
mapping toggle before saving.

## One-shot CLI resources

`devkit resources --json` samples this host without starting the dashboard or its
background sampler. CPU is a percentage measured over two observations 250 ms
apart; `interval_seconds` reports the actual interval. Load averages cover 1/5/15
minutes, memory/swap/disk values are bytes, disk covers `/`, and uptime is seconds.
Container CPU/memory percentages and Docker-formatted memory/network/block usage
are keyed by full container ID. A replacement container never inherits an old
container's association merely because it has the same name.

The 10-second budget includes Docker sampling. Missing metrics are null, not zero;
partial reports retain available values with `complete: false` and exit 1. No
process arguments or per-process inventory are included. The human-readable form
is `devkit resources`.
