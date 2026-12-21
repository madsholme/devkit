# Agent notes

This project runs on a devkit host: the app and its services run in Docker, one
preview per Git worktree, at a private HTTPS URL on the tailnet. The host may not
have the project's language or tools installed; the containers do.

Keep the "Previews with devkit" guidance when adapting this project. Update "This
project" as the app changes; additional project instructions can follow below.

## Previews with devkit

- Work in your own worktree and run every `devkit` command from it. devkit acts on
  the current worktree's preview; never act on another worktree's.
- Run project commands (tests, linters, migrations, package managers, scripts) in
  the container: `devkit exec <command...>`, or `devkit exec -s <service> ...` for
  another Compose service (e.g. the database). Files it writes belong to you.
- `devkit exec` needs this worktree's live preview. If it says there is none, run
  `devkit live`; it prints the preview URL. Starting a live preview is fine whenever
  you need one.
- The live preview mounts the worktree's files, so edits show up as the app's own
  reload allows. It does not rebuild images: after changing a Dockerfile, dependencies
  or Compose files, inspect `devkit rebuild PREVIEW --json`. Apply an authorized
  supported update with `--yes`; it preserves storage and URL. Unsupported storage
  changes require explicit migration work. Never destroy data to refresh code.
- Read the last 200 lines with `devkit logs`, including for a stopped container.
  Narrow the output with `devkit logs -s SERVICE --tail 50 --since 10m`. Add
  `--preview ID` for an exact live or review preview in this repository. Redact
  secrets from raw logs. Never use `devkit logs -f` because it keeps streaming.
- To hand work over for review: commit, then run `devkit review HEAD`. It builds from
  the committed files only, so uncommitted changes are not in it. Report the URL it
  prints and the full commit SHA.
- Use `devkit ls --json` for preview IDs and URLs, `devkit shares --json` for
  local share records and `devkit history -n 10 --json` for recent outcomes.
  Inspect `complete` and failed `checks` before relying on `data`.

Ask first, and only do when asked:

- `devkit destroy`, `devkit gc --yes` and `devkit prune --yes`: they delete data or
  affect the whole host.
- `devkit share`: it makes a preview public on the internet.
- `devkit publish`: it deploys to the team.

Never:

- run `docker`, `docker compose` or the app directly on the host to get around devkit;
- publish ports, set `container_name` or `network_mode` in Compose files, or put
  host secrets into an image;
- create or remove worktrees, or commit, push or merge, unless asked (devkit only makes the initial commit during explicit project creation);
- fix the host yourself (Traefik, DNS, certificates, `devkit setup`). Report what
  `devkit doctor` says instead.

When editing Compose files: every service needs a health check and named volumes; the
review file uses the built image (`${DEVKIT_IMAGE}`) with no `build:` and no source
mounts. Both recipes pass the private HTTPS origin in `DEVKIT_URL`. The web
service receives `DEVKIT_PUBLIC_URL` at runtime while shared. The sample uses
relative links and form actions so either hostname works.

When adding a separate API that checks hosts or origins, merge these settings into
its service in **both** Compose files (keep existing labels and environment):

```yaml
labels:
  devkit.share.public-url: "true"
environment:
  DEVKIT_URL: ${DEVKIT_URL:?Run through devkit}
```

At startup, use the private origin and the public origin when present. Parse
their hostnames for allowed-host settings and use the full HTTPS origins for
CSRF or CORS checks where applicable. Keep loopback readiness checks working.
Use relative API URLs in the browser and proxy those requests through the web
service. Devkit recreates participating services when a share starts or ends.
Read the values at runtime so unsharing removes trust for the public origin.

Hooks (`prepare`, `check`, `build`, `publish`) live in
`devkit.json`.



<!-- devkit-secrets begin sha256:b92ddd934c30cb0bf6e8f222012e23565990f1ed9bb93dd7fde0621ef7ad455e -->
## Development credentials with Devkit

Use the devkit-secrets skill whenever creating, generating, saving or using development usernames, passwords or API tokens, or connecting an external application to Devkit secrets or managed OpenBao. Store credentials through Devkit's integrated vault so the human can find and copy them in this project's Secrets tab.

- Run from the intended project checkout. Check `devkit secrets context --json` and `devkit secrets list --json` before creating credentials; reuse suitable existing entries instead of silently replacing them. Follow the skill for registration or context mismatches.
- Save a username and its password together as a login entry (`--type login`) with a descriptive key such as `dev-admin`, not the username. Standalone passwords and API tokens remain single-value secrets. Do not silently combine or delete existing entries.
- Choose an explicit scope. Use worktree scope for temporary checkout credentials; choose branch or project scope only when sharing is intended. Worktree overrides branch, which overrides project. Never modify an inherited parent merely to create a local override.
- Generate and store passwords with `devkit secrets generate`; send existing values through protected stdin or hidden prompts. Follow the skill for paired-login input and explicit username/password environment mappings.
- Use `devkit secrets run` for runtime injection. Never put credential values in chat, Git, recipes, command arguments, logs or permanent dotenv files. Report only the entry name, scope and location in the Secrets tab.
- Saving or rotating a vault entry does not create or update the application's account. Apply credentials to the application only within the authorized task, and verify without printing them.
- Preserve existing Git/T3/agent workflows. Cleanup retention is configurable, including never and automatic off; do not change cleanup settings or delete credentials as an incidental step.
- If the vault is sealed or unavailable, report it and ask the human to restore access. Never fall back to plaintext storage or read host backend tokens, root tokens or unseal material.
- External clients use context-bound, least-privilege Devkit API tokens for inherited project secrets; native OpenBao is for separately authorized app-owned storage. Follow the skill for endpoint/auth selection, private token delivery, expiry/revocation and version/confirmation handling. Keep credentials server-side; never bundle them into browser code or reuse host backend/admin tokens. Host provisioning, vault upgrades, encrypted backups and restore/recovery belong to devkit-host under explicit operator authority.

For branch or project cleanup use devkit project cleanup and follow devkit-secrets for pending retirement after Git releases the branch. A worktree has a separate secret scope.
<!-- devkit-secrets end -->

## This project

<!-- devkit-vms begin sha256:5bf0895703e727d731dd82e7107569e0c0000481703cc626752ffe18f987b9d2 -->
## VM connections with Devkit

Use the devkit-vms skill whenever creating, changing, starting or connecting to QEMU/libvirt VMs on this host. Default new graphical guests to SPICE without a display password unless the user requests one, with fixed per-VM ports and both direct access and optional SSH tunnels. Preserve existing display passwords unless removal is explicitly authorized. Discover actual host addresses and show separate At home (LAN) and Away (Tailscale/VPN) connection details; a public dashboard URL is not a VM route. Prefer explicit private binds. A wildcard serving both networks requires a verified private-interface/source/destination firewall guard before opening any listener; never expose public ports or disable guest SSH authentication. Use devkit-secrets when display credentials are requested. Preserve running VMs during discovery/UI work; launcher changes take effect on the next QEMU start, and restarts require explicit authorization unless already given. Preserve project-specific instructions and report untested client routes honestly. Use devkit project validate --runtime vms --json and devkit restart --vm TARGET --dry-run --json to inspect exact authority and blockers. Opaque launcher settings and stopped guest networking remain unknown; there is no VM rebuild or new disk inspection.

For cleanup, ask which VMs to save. Keep registrations unless authorized to unregister them and preserve guest files and access credentials.
<!-- devkit-vms end -->

<!-- devkit-previews begin sha256:4939db3980c1c380099e3cc920b7a68c78a18dd81fe2a15378a497594017d55d -->
## Preview workflows with Devkit

Use the devkit-previews skill for development, testing, review and preview lifecycle work. Confirm the owning checkout and exact preview; run project tools through devkit exec and use bounded logs. Resuming a preview does not rebuild images or reread saved Compose. Preserve data when recreation is needed. Review the intended committed revision and report its URL, full SHA and checks. Public sharing, publishing and destructive cleanup need explicit authorization unless already given; development work does not grant Git or host-maintenance authority. Honor project-specific commands and user constraints. Use devkit context --json and inspect devkit rebuild PREVIEW --json before an authorized --yes application. Rebuild retains storage and identity; app code can still migrate data. Interrupted rebuilds require --recover inspection and explicit same-candidate recovery, never automatic rollback or clearing records. Use devkit logs --preview PREVIEW --tail 200 --since 10m for exact retained live/review logs, including stopped containers. Raw logs may contain secrets. Use devkit check PREVIEW --json for host-only primary-route evidence; redirects/auth challenges are warnings, not application proof. Inspect gc --json before an authorized gc --yes --json and preserve partial outcomes.

Route worktree placement and branch or project cleanup to devkit-projects. Stopping keeps containers and volumes. Removing them requires explicit data-loss authorization.
<!-- devkit-previews end -->

<!-- devkit-troubleshooting begin sha256:913bee85af61624613bc9065ffe597ca5e5ad67f61137fb15e151864b07e4c1d -->
## Troubleshooting with Devkit

Use the devkit-troubleshooting skill for unavailable, unhealthy or stale previews, dashboard/private URLs and agent integration failures. Begin with bounded read-only evidence: version, preview identity, status, logs, history and doctor. Distinguish application/container failures from DNS, TLS, proxy and client LAN/VPN routing. Preserve HTTPS hostname verification and keep credentials out of output. Diagnostics alone do not authorize restarts, host/firewall changes or data deletion; continue repairs already authorized by the user. Verify the affected behavior and report untested routes honestly. Use devkit-vms and devkit-secrets for their respective boundaries. Prefer context/ls/doctor --json and doctor --agents --json for structured evidence. Inspect complete and failed checks; distinguish saved configuration, source HEAD and observed images. Use rebuild --recover diagnostics after interrupted application. Prefer projects/containers/resources/history/shares --json for bounded metadata and logs --preview PREVIEW for exact raw logs. Use check PREVIEW --json without disabling TLS or following redirects; host success does not prove remote-client access. Route authorized host maintenance and vault recovery to devkit-host.
<!-- devkit-troubleshooting end -->

<!-- devkit-projects begin sha256:49f332d2b82798e947fea02323a98ec124681abc05fa0a2dd54fb0211c3cabfa -->
## Projects with Devkit

Use the devkit-projects skill when creating a project, adapting an existing application for previews, or registering an existing Compose stack. Preserve the effective devkit.json/devbox.json recipe, VM mappings, user files and data. Distinguish isolated preview storage from existing-stack registration; registration never recreates containers or grants review/share/destroy authority. Follow the skill for live/review hooks, initial GitHub push recovery and project guidance installation. When adding a separate API, follow the skill to pass the private origin and opt the API into runtime custom share URLs in both Compose recipes. Use devkit project validate --json before launch and devkit context --json for exact checkout associations; missing inputs or incomplete evidence are not permission to launch. Use devkit projects --json and devkit containers --json for bounded inventory; inspect incomplete evidence and revalidate exact ownership before any action.

For authorized Git worktrees use the agent’s dedicated directory outside projects_dir. Keep archives outside it too. Follow devkit-projects for branch or project cleanup. Review devkit project cleanup --branch NAME or --all, ask which VMs to keep, and use devkit-vms and devkit-secrets to verify retained files and finish pending retirement after Git releases the branch.
<!-- devkit-projects end -->

<!-- devkit-host begin sha256:fbcbc33a0d8430c75f2ffc81d8ac42bc892fb576405613e28ee21a3046db9b58 -->
## Host operations with Devkit

Use the devkit-host skill for host provisioning/upgrades, private proxy maintenance and managed OpenBao backup, rehearsal, restore and recovery. Establish the exact installation and operator authority; project work does not authorize service changes. Preserve private networking, recovery material and rollback paths. Checksum verification is not restore rehearsal. Restore cutover repeats rehearsal, requires explicit web-service handling, revokes app tokens and leaves cleanup off. Never disclose unseal shares, private keys or backend credentials; interrupted recovery must retain its journal and data.
<!-- devkit-host end -->
