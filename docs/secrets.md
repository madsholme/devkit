# Development secrets

Devkit stores development passwords in a managed OpenBao instance. An agent can save or generate a password through the CLI; you find, reveal and copy it in the project's **Secrets** tab. Settings → Secrets contains vault status, cleanup, encrypted backups, integration credentials and agent skill repair.

In [WebUI v2](dashboard.md#webui-v2), choose **Secrets** in the sidebar or
the key in the phone header. Checkouts are grouped by project. Search by
project, path, branch or preview. Each header shows the project total across
all active scopes, how many are shared, and any entries saved on branches.
Filtering changes the checkout count and leaves the project total intact.
**Local secrets** counts only entries saved in that worktree. Zero means no
local entries, even if the checkout inherits secrets. A dash means the count
is unavailable. Use **Refresh** to check for changes made elsewhere.

When signed in, select the key count in **Projects** to open shared project
secrets, or the count in **Worktrees** to open that checkout’s local secrets.
**Previews** and **Containers** show the same local count under **Source**.
**Virtual machines** shows it below the VM name. The count appears only
when Devkit can match a single worktree. Select it to open that worktree’s
secrets, including inherited entries, without leaving the list.
Zero is clickable too. Browsing these views requests count metadata without
secret names or values.
Choose **View secrets** on the exact checkout, then filter by name to find
effective values including inherited ones. **Copy** retrieves just the requested field without showing it. The
clipboard may retain it. **Reveal** displays it for up to 30 seconds. Changing
the name filter, changing checkout or closing the picker clears the reveal.
Use **Manage secrets** for that worktree or **Project secrets** in the group
header for shared secrets. Check the selected scope before choosing **Add or update**.

This is a trusted single-user development host. Project operations validate scope and cannot address system credentials. An unrestricted process running as your user, or with Docker access, is still trusted; this is not isolation between hostile agents. Existing T3, Codex, Claude Code, Git and SSH workflows remain in place.

## How the vault and Devkit work together

OpenBao owns encrypted KV versions and persistent Raft data. Devkit keeps a private metadata registry mapping projects, branches and worktrees to those entries; its CLI, dashboard and external secrets API all use that registry for inheritance, version checks and cleanup. A paired login stores username/password together in one entry; ordinary values remain supported. Devkit's own DNS/integration/session credentials use separate system paths.

External applications can use [scoped Devkit API tokens](secrets-api.md) to get the same project inheritance and cleanup behavior. The native OpenBao HTTPS API is also available for separately managed app-owned paths, with independent OpenBao authentication. Direct native writes to Devkit-owned paths are unsupported because they bypass its registry. The API guide includes issuance/revocation, permissions, request examples, a Python client and a native OpenBao policy example. Both routes use existing LAN/Tailscale HTTPS access; no public exposure is enabled.

## Storage and first setup

OpenBao uses a **bind-mounted directory**, not a Docker named volume:

- Data: `~/.local/state/devkit/secrets/openbao/data` → `/bao/data` in the container.
- Compose/server configuration: `~/.config/devkit/secrets/openbao/`.
- Restricted backend token: `~/.config/devkit/secrets/backend-token` (0600).
- Resource registry, cleanup policy and metadata audit: `~/.local/state/devkit/secrets/`.

`DEVKIT_STATE_DIR` and `DEVKIT_CONFIG_DIR` relocate their corresponding roots. Data directories are owner-only and run under your UID/GID. Recreating or updating the container keeps the bind directory. Never delete it to fix a sealed vault. Data capacity is not capped at an estimate: monitor the directory, including the audit log, as it grows. The container starts with 512 MiB memory, no additional swap, a soft CPU weight, and core dumps disabled.

The native file audit device is declared in the generated server configuration, with sensitive values HMAC-protected (`log_raw=false`) and an owner-only audit file. Provisioning verifies that device before creating the backend identity; API audit creation remains disabled.

Fresh setup defaults to OpenBao. Existing hosts retain their current provider until explicitly selected. To preserve local Devkit credentials and disable managed project secrets, use `devkit setup --secrets-provider local`. There is no parallel local implementation of project-secret versioning.

```sh
devkit setup --secrets-provider openbao
```

Setup asks for share count/threshold (defaults 1/1), confirms that you saved recovery material off-host, then prompts for unseal shares, the bootstrap token and your chosen admin password. No separate commands or setup restart are needed. Rerun setup after interruption to resume from live state. `--yes` stops when human input is required. Standalone `vault init`, `vault unseal` and `vault provision` remain available for recovery.

Choose your own share count/threshold. One share is the simple single-user option; losing it loses recovery access. Init writes recovery material only to the controlling terminal. Store it outside this host. Unseal and provisioning use hidden terminal prompts, not command arguments or web jobs. Provisioning establishes a human `userpass` login (`admin`), a restricted renewable backend identity, and revokes the bootstrap token. Devkit does not save unseal keys or the bootstrap token. Existing installations retain their previously provisioned username (`devkit-admin` on earlier versions); updating Devkit does not rename accounts or change passwords. Native administrator password custody is yours. API timeouts start after credential entry, so taking time at a hidden prompt does not expire the request. Provisioning briefly retries the known KV initialization response on first startup; other KV configuration failures stop with a stage-specific error. If provisioning stops before completion, retry it with the original bootstrap token—do not initialize the vault again. Root is revoked only after backend verification succeeds.

After a restart, run `devkit vault unseal` for each required share. The backend token is renewed while Devkit web runs; if it has expired after extended downtime, use a human administrator token with `vault provision` to replace it. Recovery through the local CLI does not depend on Traefik, Cloudflare, or a dashboard session. A sealed/unavailable vault fails closed; signing in and authenticated dashboard actions also depend on the vault-backed session key.

## LAN and Tailscale access

`devkit vault ui` prints `https://vault.devkit.<domain>/ui/`. Completing `devkit setup --secrets-provider openbao` automatically configures this route and requests its exact certificate through the existing Cloudflare DNS resolver. Setup waits for trusted certificates for both the dashboard and vault before continuing; a vault certificate failure stops setup and identifies the hostname. Traefik routes the vault only on explicit private listeners. `devkit vault setup` alone starts the container; complete the full setup flow above to configure HTTPS. The existing `*.<domain>` certificate alone does not cover it. Keep Traefik on port 443; do not turn T3's Tailscale Serve back on.

Use the Tailscale IP for remote tailnet DNS. For direct LAN clients, add the host's stable LAN address to `proxy.listen` and configure local split DNS for the vault hostname to that LAN address. Clients on your LAN do not need Tailscale. `devkit doctor` accepts local DNS answers only when every answer matches a configured private vault listener, including a LAN split-DNS listener. It also probes the configured private listeners and exact certificate; only a client on each network can confirm its DNS/firewall path.

## DNS credentials after reboot

Run `devkit vault unseal` once for each required share, entering it at the hidden
terminal prompt. When the last share unseals OpenBao, the CLI immediately restores
missing Cloudflare DNS files for Traefik, even if the dashboard is stopped.
If you unseal with OpenBao's native UI or CLI, the next `devkit-web` maintenance
pass does the same work. It checks once a minute and retries failed delivery.
Human unseal is still required.

Bootstrap prepares the [private runtime directory](setup.md#private-runtime-directory)
at `$XDG_RUNTIME_DIR/devkit-secrets` before Docker starts. Devkit delivers DNS
credentials there on tmpfs and mounts the directory read-only for Traefik.
Cloudflared uses a runtime token file too. If the directory belongs to root on
an older host, rerun the updated `./bootstrap.sh` as the devkit user.

Certificate/ACME state remains in Traefik's existing protected local volume.
A running proxy can continue serving existing certificates while the vault is sealed.
Fresh credential delivery and issuance or renewal require an unsealed vault.
Automatic delivery requires managed OpenBao and Cloudflare DNS with integration
references for all `proxy.dns_env` entries. Devkit reads them with its restricted
backend identity and creates missing `dns-<KEY>` files with mode `0600`. It
preserves existing files and leaves Traefik and public shares running as they were.
There is no persistent plaintext cache.

Devkit stages the missing files and rechecks the full set before publishing.
If another writer has supplied a file, Devkit leaves it alone. A failure during
publication can leave some files in place. `devkit history` records partial
delivery as a failed `proxy dns restore` and the next maintenance pass retries
only the missing files.

A delivery warning after unseal means the vault opened but DNS delivery needs
attention. You do not need to submit the recovery shares again. Check the
configured vault address, runtime directory and backend identity. The CLI
skips delivery if the endpoint changed while you were unsealing it.
Run `devkit doctor` to check the configuration. Use `devkit proxy up` to
refresh all configured DNS files or start a stopped proxy.

After rotating a managed Cloudflare token, run `devkit proxy up` to write the
new value. [Compose can keep the existing container](https://docs.docker.com/reference/cli/docker/compose/up/)
and [Traefik can reuse an ACME client](https://github.com/traefik/traefik/blob/v3.7/pkg/provider/acme/provider.go#L250-L357)
that [loaded the previous token](https://github.com/go-acme/lego/blob/v5.10.3/providers/dns/cloudflare/cloudflare.go#L94-L137).
If Traefik stayed running, restart it during a brief HTTPS maintenance window
so it loads the new credentials on the next DNS challenge.

```sh
docker compose -f "${DEVKIT_CONFIG_DIR:-$HOME/.config/devkit}/proxy/compose.yaml" restart traefik
```

Verify a fresh DNS challenge succeeds before retiring the old token.
An existing certificate can still work with stale credentials.

## Save and use a password

Run from the intended Git checkout. Enrollment is explicit and records project, branch and worktree identities without changing Git:

You can also run commands from a subdirectory of that checkout. Running them from a non-Git directory such as `~` reports: `Run this command from a project's Git checkout: cd /path/to/project, then try again.`

```sh
devkit secrets resources register
devkit secrets context --json
devkit secrets list --json
devkit secrets generate DATABASE_PASSWORD --scope worktree --length 32
devkit secrets set API_KEY --scope project             # hidden input
# A producer can pipe its output into this command; never put a literal secret in shell text:
# producer | devkit secrets set API_KEY --scope project --stdin
devkit secrets get DATABASE_PASSWORD                   # metadata only
devkit secrets get DATABASE_PASSWORD --reveal          # explicit plaintext
devkit secrets run --scope worktree -- your-command
```

Generation does not print its value. The dashboard lists name, version, owner, inheritance and effective source; values are fetched only on Reveal/Copy. Reveal displays the value within its own row and hides it after 30 seconds or context/logout changes. Each row has a copy icon (labeled Copy username, Copy password or Copy value according to its name); copying writes directly to the clipboard without displaying the value, and briefly shows a checkmark. Clipboard history may retain copied values. `secrets run` injects effective values into the child environment and preserves its exit status/signals. Avoid environment dumps, tracing, or programs that log their credentials.

The project Secrets tab badge counts active saved entries across all project scopes (overrides count separately); deleted entries are excluded. Worktree tab badges count entries saved in that worktree. Counts require sign-in, and an unavailable count is shown as a dash rather than zero. The panel identifies the selected branch and checkout path, lets you choose a checkout, and reports the effective entries in that scope, including inherited values.

Inheritance is **worktree > linked branch > project**. Detached worktrees inherit project values only. Branch selection is available in the Secrets panel; worktree details also have their own Secrets tab. Optional `--project ID`, `--branch ID`, and `--worktree ID` selectors use registered IDs and remain constrained to the current project.

Writes require an explicit scope. Saving the same name in a child makes an override. Updating/rotating an existing owned key requires `--expected VERSION` from `list`; conflicts require a refresh. `history KEY` returns version metadata only. Stored-password rotation does not change the password in an application or revoke a remote API token.

Moved worktrees and renamed/recreated branches need explicit `resources bind ID` preview/confirmation. `resources reconcile` reports missing or ambiguous Git resources without deleting secrets. Missing inventory is not proof of deletion. Branches with unavailable/rewritten reflog identity require investigation; Devkit does not silently transfer old secrets. Temporary Devkit review checkouts cannot register secret scopes. Non-Git folders do not currently support secret contexts.

Use Devkit for contextual writes. Native OpenBao administration is available for advanced recovery, but direct edits to Devkit-managed KV paths can create version/registry conflicts requiring reconciliation; listing arbitrary native keys is not a registry import.

## Paired logins and single values

Choose **Single value** for an API token or one environment value. Choose **Login (username + password)** when the two fields describe one account. A login named `dev-admin` is stored as one OpenBao KV entry with `username` and `password` fields; the username is not its key name. Existing separate username/password entries remain unchanged. Each login is one row and one counted entry, with independent reveal/copy controls for both fields. Copying does not reveal the field on screen.

```sh
# Hidden prompts for both fields:
devkit secrets set dev-admin --type login --scope worktree
# Hidden username prompt; generate the password and return metadata only:
devkit secrets generate test-admin --type login --scope worktree --length 32
# Explicitly reveal one field:
devkit secrets get dev-admin --field username --reveal
devkit secrets get dev-admin --field password --reveal
# Rotate only the stored password, preserving username and mappings:
devkit secrets rotate dev-admin --scope worktree --expected 1
```

For programmatic input, add `--stdin`: `set/update --type login` accepts one JSON object with string `username` and `password` fields; `generate --type login` accepts `username` only. Use a pipe from the credential producer or a protected input file, never literal values in shell arguments/history. Neither field is included in routine metadata, audit events or the registry. Explicit reveal prints the selected field to your terminal; use runtime injection when possible.

The generic Git HTTPS helper continues to bind a single-value project token and its separately configured username; paired logins do not automatically replace existing Git bindings.

Logins used only for human sign-in need no environment mapping. To use one in a child process, supply both mappings when saving/generating:

```sh
devkit secrets set dev-admin --type login --scope worktree \
  --username-env APP_USERNAME --password-env APP_PASSWORD
devkit secrets run -- your-command
```

Unmapped logins are skipped by `secrets run`. Mapped logins supply the two named variables; a collision with any other effective entry stops injection before the child starts. Reserved `DEVKIT_`, `VAULT_` and `BAO_` prefixes are refused. Updates with omitted mappings preserve an owned login's mappings; `--no-env` explicitly removes them. The dashboard exposes the same mapping toggle and field names. An override selects the whole login, not a mixture of parent and child fields. Existing entry types cannot be changed under the same effective name; create a new entry instead. Delete/restore, retirement and purge apply to both fields together. Rotation does not change the real application's password.

Legacy single-value entries and registry schema 1 remain readable. The first login write upgrades the registry to schema 2 to prevent older binaries from overwriting typed entries. After that, use a login-capable Devkit binary: a binary-only downgrade cannot resume project-secret operations. Keep the current vault and registry together during backup/recovery; do not restore an older registry alone. No automatic combination, conversion or deletion of existing entries occurs.

## Cleanup is configurable

[Coordinated cleanup](projects.md#clean-up-a-branch-or-project) requests
retirement through the same broker. It keeps checked-out branches pending and
never purges credentials. Recheck the exact scope after Git releases the branch.
Use `--secrets keep` to preserve credentials needed by a retained guest.

Defaults: branch 7 days, worktree 7 days, project 30 days, automatic cleanup enabled. Each retention accepts a positive duration from 1 hour through 36,500 days, or `never`.

```sh
devkit secrets cleanup config show --json
devkit secrets cleanup config set --automatic off
# Review the result, then repeat with --confirm PREVIEW_ID.
devkit secrets cleanup config set --branch-retention never --worktree-retention 14d --project-retention 90d
devkit secrets cleanup status --json
```

**Automatic off means no automatic retirement, deletion or purge.** `never` prevents automatic expiry for that scope type. Explicit deletion, retirement, restoration and confirmed permanent deletion remain available. These controls do not use OpenBao TTL deletion that could bypass them. At 1,000 stored versions, further writes are refused to prevent silent version eviction; manage the key explicitly before continuing.

```sh
devkit secrets delete KEY --scope worktree              # preview first
devkit secrets restore KEY --scope worktree
devkit secrets cleanup preview RESOURCE_ID
devkit secrets cleanup retire RESOURCE_ID
devkit secrets cleanup restore RESOURCE_ID
devkit secrets cleanup purge RESOURCE_ID                # irreversible live deletion
```

Review the affected resources and keys, then repeat the operation with `--confirm PREVIEW_ID`. A changed confirmation means the impact changed. Review the new preview before deciding again. Retirement starts the recovery window at confirmation and never changes Git or files.

A project retirement covers its branches and worktrees. Each child keeps the latest of its own deadline, the project's deadline and any existing retirement protection. Indefinite protection wins. For example, with a one-hour project policy and `never` for worktrees, the worktree remains recoverable after the hour. Independently deleted keys also keep their own deadlines. Automatic purge must be due for every affected resource and key. Restoring a project leaves independently retired children and independently deleted keys alone. Restore each scope through the resource that retired it. Settings shows the owning project next to a child retired with that project. A restore request for that child alone is refused before confirmation.

A checked-out branch blocks retirement and permanent deletion of that branch or its project. Devkit checks every affected branch against the registered Git worktrees, including linked checkouts. If membership is uncertain, repair or verify Git registration before retrying. These checks also apply when maintenance or a recovery operation resumes.

Settings changes apply to new retirements. Turning automation off preserves existing deadlines. Turning it on holds overdue resources and keys until you review and confirm `devkit secrets cleanup resume`. A current `never` still vetoes automatic purge, including for previously finite deadlines.

### Interrupted and legacy cleanup

Use `devkit secrets cleanup status --json` to inspect retired resources and `management.holds`. An older registry or restored backup may record only the project's policy for a child. Devkit holds that ambiguous cascade for manual review. Restore the original retirement owner to recover available entries, or review and explicitly confirm permanent deletion. Do not edit the registry or roll back to an older cleanup binary to clear a hold.

An interrupted operation keeps its place in the journal. Eligible automatic purges can resume after the checks pass. An unknown or manual purge origin requires a new decision. Use `devkit secrets cleanup reconcile` as the host operator. For a pending purge, this previews the remaining target and keys. Confirm only if permanent deletion is intended, even when automatic cleanup is off or retention would otherwise protect them. Other interrupted operations resume their authorized work. Reconciliation cannot recover versions already purged. Backup copies may retain deleted values independently of cleanup policy.

In older versions a single-key purge could finish before Devkit cleared its journal. If the registry entry is already gone, `devkit secrets cleanup reconcile` verifies the exact owner and checks OpenBao for the key's version metadata. When the metadata is absent, the operator can review and confirm clearing just the journal. Devkit repeats the check at confirmation and sends no vault writes. If the key exists, ownership conflicts or the check fails, the journal stays in place. Verify the matching vault and registry before trying again.

## Integration credentials and existing-host import

```sh
devkit integrations cloudflare configure                 # hidden input
# producer | devkit integrations cloudflare configure --token-stdin
devkit integrations cloudflare status --json
devkit integrations cloudflare get --reveal
devkit integrations cloudflare rotate-token              # saves an already issued token
devkit integrations github configure
devkit integrations github status --verify
```

Cloudflare `token` binds the private proxy's DNS credential. A share token may need broader Tunnel permissions; keep it separate and point `share.token.openbao` to its saved integration reference. GitHub verification checks token identity, not access to every repository. Explicit [project creation](projects.md#create-a-project) can use this host integration to create a GitHub repository and optionally push its initial commit; it does not install or share the credential in the new project. Tailscale API credentials can be stored explicitly as an integration; normal Tailscale connectivity needs no API credential. SSH keys/agent are unchanged. Managed DNS runtime delivery currently supports Cloudflare.

Existing source files are imported only by explicit preview/confirmation:

```sh
devkit vault migrate --source dns --remove-source
devkit vault migrate --source share --remove-source
devkit vault migrate --source session --remove-source
# Repeat each with --confirm PREVIEW_ID after reviewing it.
```

Import verifies private readback and consumer read access before switching a reference. It checks DNS zone access (plus tunnel account access for shares); real issuance/tunnel creation still need operational validation. File removal is optional and refuses an observed changed original. Env/command sources are not executed during discovery/import; configure their values explicitly through protected stdin. Old backups/copies are not erased. Managed consumers reject legacy plaintext sources rather than falling back.

For generic Git HTTPS, save a **project-owned** credential and bind one exact remote:

```sh
devkit secrets set GIT_PASSWORD --scope project
devkit integrations git bind --url https://git.example.com/team/repo.git --key GIT_PASSWORD --username YOUR_LOGIN
# Review, then repeat with --yes.
devkit integrations git status --url https://git.example.com/team/repo.git
devkit integrations git unbind --url https://git.example.com/team/repo.git --yes
```

Bindings match protocol, host, port, repository path and username. They reset helpers only for that URL, enable `useHttpPath`, and preserve unrelated/global helpers. Tokens never enter Git config/URLs/argv. Existing URL-specific settings block binding. A failed bound lookup tells Git to stop rather than consult stale helpers. `store`/`erase` do not silently write or delete vault credentials. A moved checkout or changed helper configuration needs explicit rebinding/repair; operator GitHub credentials are not silently shared with projects.

## GitHub token for project creation

The host GitHub integration lets **Create Project** create a private repository and,
when selected, push its initial commit. The owner and push option are chosen per
project; saving a token does not set a default owner or enable automatic pushing.

### Create the token

Sign in to GitHub as the account that will create the repositories, then open
[Generate a fine-grained personal access token](https://github.com/settings/personal-access-tokens/new).
Give it a descriptive name such as `Devkit server` and an expiration, such as 90 days.

| Setting | Value |
|---|---|
| Resource owner | Your personal account, or the organization where you will create repositories |
| Repository access | **All repositories**, so the token covers newly created repositories |
| Repository creation | **Read and write**; if this permission is unavailable, use **Administration: Read and write** |
| Contents | **Read and write**, needed for the initial push |
| Metadata | Keep the automatically included **Read-only** permission |

All-repository access also grants these permissions on the owner's existing repositories.
Organization policy may require approval or restrict token use. GitHub documents the
accepted creation permissions in its [repository API reference](https://docs.github.com/en/rest/repos/repos#create-a-repository-for-the-authenticated-user)
and token setup in its [personal access token guide](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens).
A classic token with the `repo` scope is an alternative, but grants broader access to
repositories the account can access.

### Save it in devkit

Generate the token and copy it directly into **Secrets → Integrations** on your devkit
host. Set **Service** to `github`, **Key** to `token`, paste the value into **Token**,
and select **Save credential**. This stores the credential in OpenBao and configures
`integrations.github.token`. Keep the token out of project files, chat and shell arguments.

The equivalent host CLI command prompts for hidden input:

```sh
devkit integrations github configure
devkit integrations github status --verify
```

Verification checks that GitHub accepts the stored credential; it does not create a
repository or push a commit. A successful identity/read check, including a repository
response showing `permissions.push`, does not prove the fine-grained token has every
required creation/write grant. A successful create-and-push operation is the definitive
end-to-end check. Replace an expired or revoked token through the same integration form,
or use `devkit integrations github rotate-token` to save an already issued replacement.

### Create a private repository and push

In **Projects → Create Project**, enable **Create GitHub repository**, enter the owner
matching your token's resource owner and a new repository name, leave **Public repository**
unchecked, and select **Push initial commit**. For a personal account, the authenticated
GitHub user must match the owner. Organization access remains subject to GitHub permissions.

The equivalent CLI is:

```sh
devkit project create my-app --github-owner YOUR_USER_OR_ORG --github-repo my-app --github-push
```

The initial push includes the starter files and additional agent instructions. Omitting
`--github-push` leaves the commit local and creates an empty remote. The host token is
used only for creation and the optional initial push; later Git operations need their
own configured credentials. See [project creation](projects.md#create-a-project) for
partial-failure recovery and the existing integration section above for exact project
Git credential bindings.

## Backups and updates

Install `age` and `age-keygen` (`sudo dnf install age` on Fedora, or `sudo apt-get install age` on Debian/Ubuntu). Create its recovery key outside Devkit and retain the private key separately; Devkit stores only the public recipient. Choose an absolute backup directory owned by the Devkit user. A local directory such as `/opt/vault_backup` is supported; syncing encrypted copies elsewhere is optional and protects against loss of this host:

```sh
devkit vault backup configure --directory /mnt/backup/devkit-vault --recipient age1YOUR_RECIPIENT --daily on --retain 30
devkit vault backup create
devkit vault backup list --json
devkit vault backup verify BACKUP_ID
devkit vault update --check
devkit vault update --image openbao/openbao:VERSION --check
devkit vault update --image openbao/openbao:VERSION --yes
```

`--check` without an image reports the currently installed and compiled candidate image; it does not poll a release service. Updates are explicit, accept a newer patch or next minor within the same major, require a successful encrypted backup, preserve the bind directory, and verify the expected running version. A sealed upgraded instance is reported as needing manual unseal. No automatic updates or downgrade of a migrated directory. The [Docker upgrade profile](testing.md#openbao-lite) validates 2.7.1 → 2.7.2 and recovery of its pre-upgrade backup into fresh 2.7.1 storage. Other version transitions need separate validation.

Daily backups run while `devkit web` is running. Devkit streams a Raft snapshot,
the existing registry, effective cleanup settings (including defaults) and host
recovery metadata through `age`. When the proxy is configured, Devkit pauses
Traefik only while reading its ACME archive into memory, then attempts a restart.
Before encryption, Devkit checks the archive against the same 32 MiB limit and
file rules as restore. An invalid archive blocks publication and pruning.
Unseal keys, decryption keys and backend token files are excluded. Back up host configuration, Git checkouts and recipes,
instruction files and Git helper bindings separately.

Initial provisioning records the installation identity before creating the KV
mount. Manual, scheduled and pre-update backups refuse a missing registry or an
interrupted secret operation. If the registry was lost, follow same-host recovery
below before registering any projects. On older installations that have never
had a registry, explicit project enrollment initializes it.

Before a scheduled capture, Devkit saves a one-hour retry window in
`secrets/maintenance.json` under the state directory. If this file is invalid,
unreadable or cannot be saved, scheduled backups pause until the issue is
fixed. DNS delivery, cleanup and backend renewal continue independently.
After a failure or interruption, Devkit waits until the window expires before
retrying. A recorded publication schedules the next capture in 24 hours, even
if pruning fails. If the outcome stays pending, check the backup directory
and the `devkit-web` service log. Settings → Secrets shows maintenance warnings.
Incomplete or damaged copies and unknown files inside a backup stop pruning.
Devkit deletes only verified copies belonging to this installation.

`backup verify` and restore planning check the required encrypted components
and their checksums. Neither decrypts the contents. Use the restore rehearsal
below to test the selected backup. Synthetic acceptance does not validate your
real backup or public certificate issuance.

### Same-host restore

```sh
# Read-only plan: validates encrypted files and prints the target/installation.
devkit vault backup restore BACKUP_ID
# Restores only into a disposable local OpenBao instance.
devkit vault backup restore BACKUP_ID --test --identity /private/recovery.agekey --admin-user YOUR_USERNAME
```

The identity file must be a private regular file owned by your user. Enter the
**original backup's unseal shares and native administrator password** at the hidden
terminal prompts. The administrator username defaults to `admin`; select another
with `--admin-user NAME`. Never put shares, passwords or key contents in flags,
environment variables, pipelines, agent chats or job output. A controlling terminal
is required; Ctrl-C cancels and restores terminal echo. Login failures report the HTTP
status without the response body, to distinguish authentication rejection from
missing mounts, throttling or availability errors.

Rehearsal requires Linux, `age`, writable tmpfs `/dev/shm`, and a local Docker Unix
socket with host access to an internal bridge. It checks bounded private files,
checksums, metadata and optional certificate archives (both `acme.json` and
`acme-staging.json`, including empty initialized stores); rejects unknown files,
duplicate paths, links and unsafe permissions; decrypts only into private
tmpfs; then restores and unseals a fresh instance using the backup's exact official
OpenBao image. The instance has a unique internal network with **no published ports**
or source-vault mounts. It verifies native login, a fresh restricted backend, managed
key versions and recoverable history. Temporary containers and data are removed;
a cleanup failure reports an error and retains uncertain storage. The configured
vault, registry, proxy and web service remain unchanged.

For an intentional replacement, stop the Devkit web service yourself. The command
checks that the managed unit is inactive; it never stops or starts that service automatically. Stop any manually launched Devkit web process as well.

```sh
systemctl --user stop devkit-web
devkit vault backup restore BACKUP_ID --yes --identity /private/recovery.agekey --admin-user YOUR_USERNAME
devkit vault status
# Inspect recovered secrets and integrations, then resume the dashboard:
systemctl --user start devkit-web
```

`--yes` **repeats the isolated test before any vault replacement**; a previous test
never bypasses this requirement. The backup installation, domain and exact data path
must match this host. If the local registry is missing or corrupt, explicitly supply
`--installation INSTALLATION_ID` from the plan. This cannot override a different
existing installation. Original checkout/resource identities remain unchanged;
replacement-host migration and automatic path rebinding are unsupported. Config/state
directories must be owner-only, real directories; unsafe or changed paths fail closed.

Replacement holds the secret-state lock, verifies the exact managed container and
binds, stops it, retains its old encrypted data and metadata, and installs the tested
data with its matching registry. It preserves host settings except the selected
OpenBao image, preserves current TLS certificates and leaves the proxy running.
Missing or damaged source data does not prevent testing/recovery from a valid backup.
No Git checkout, application database, VM, external account or agent file is restored.

Devkit app API tokens are all revoked and browser sessions invalidated. Re-enroll
external clients after validating recovery. Automatic secret cleanup stays **off**;
review retention/deadlines before explicitly enabling it again. Native OpenBao users,
policies, tokens and leases follow the snapshot's own state and expiry semantics;
this command does not promise revocation preservation for native OpenBao identities.
Integration credentials also revert to their backed-up values; verify external access.

### Interrupted restore and rollback

Before replacement, Devkit writes a private journal at
`$DEVKIT_STATE_DIR/secrets/restore.json` (normally
`~/.local/state/devkit/secrets/restore.json`). An incomplete operation blocks normal
secret access, setup/update, cleanup, backups and competing restores. Status and
read-only backup inspection remain available. Keep the web service stopped and use
the operation ID printed on failure or stored in that journal:

```sh
devkit vault backup restore --rollback OPERATION_ID --yes --admin-user YOUR_USERNAME
```

Rollback accepts only the latest operation and checks storage identity and retained
metadata before changing anything. It requires the **previous vault's** original
unseal shares and native administrator login, which may differ from those in the
backup. It restores the previous data/metadata, issues a fresh backend and browser
signing key, keeps app tokens revoked and cleanup off, and preserves the previous
running/stopped state. Repeating a completed rollback is harmless. If the original
data was missing, rollback restores that unavailable state; if it was damaged and
cannot unseal, rollback remains blocked for manual recovery. Changed ownership,
missing retained files or changed host configuration after success require manual
inspection, never a forced overwrite.

Each operation retains private recovery material under
`secrets/restore-operations/OPERATION_ID/`: `previous-data`, saved metadata and a
journal; rollback retains replaced data as `replaced-data`. An interruption before
installation can also retain `secrets/openbao/devkit-restore-candidate-*`.
Later writes to a successfully restored vault are not merged on rollback. Neither
restore nor backup retention automatically purges these directories. Preserve both
data sets until recovery is verified; do not delete or edit the active journal to
bypass a failed recovery.

### Advanced manual recovery

Use this procedure for replacement-host migration, explicit certificate restoration,
or a journal requiring manual inspection. Validate an isolated copy first:

1. Preserve the live bind directory. Use a disposable Docker instance with separate storage, ports and Compose project (on the same or a separate host), running the backup's exact OpenBao image; never test a downgrade against the live directory.
2. Verify checksums, decrypt components with the human-held `age` key into a private memory-backed temporary directory, and inspect `host.json`. Do not copy recovery material into an agent chat.
3. Initialize/unseal the disposable instance with temporary recovery credentials. With its human administrator token, restore the original snapshot through OpenBao's `operator raft snapshot restore -force` procedure. The restored instance then requires the **original snapshot's unseal shares**.
4. Stop its Devkit web service while restoring the matching `registry.json` and `cleanup.json` as owner-only files under its state directory. Preserve installation/resource IDs. Set automatic cleanup off during validation. Rebind verified checkout paths explicitly; do not map resources by names alone.
5. Log in with the restored native administrator, provision a fresh restricted backend identity, and verify a known key, version history, inheritance, recovery settings, and a sample restoration. Reconfigure host references/agent guidance/Git bindings as needed for the new host.
6. Restore decrypted ACME files into the intended proxy certificate volume with Traefik stopped and original restrictive permissions. Verify the volume owner and certificate hostname before starting it. Validate LAN and Tailscale DNS/TLS from their clients.
7. Only after that validation choose a production cutover. Restore the compatible pre-update backup into a fresh directory if an update must be rolled back. Keep the failed directory until recovery is confirmed; never automatically downgrade it.

See OpenBao's [Raft storage API and snapshot recovery](https://openbao.org/api-docs/system/storage/raft/) and [integrated storage](https://openbao.org/docs/configuration/storage/raft/). The pinned image tracks the reviewed [2.7.2 release](https://github.com/openbao/openbao/releases/tag/v2.7.2); actual deployment/recovery validation remains host-specific.

## Agent guidance and diagnostics

Setup installs the embedded versioned `devkit-secrets`, `devkit-vms`, `devkit-previews` and `devkit-troubleshooting` skills into `~/.agents/skills/` for Codex, `~/.gemini/config/skills/` for Google Antigravity and `~/.claude/skills/` for Claude Code, including hosts without a configured vault. New project templates include bounded guidance. Existing projects opt in explicitly. After upgrading Devkit, rerun the project installation command below to refresh unedited managed blocks in both `AGENTS.md` and `CLAUDE.md`; updating the template does not change existing repositories:

```sh
devkit agents skills install --project /absolute/path/to/checkout
devkit agents skills status --json
devkit agents skills repair
devkit doctor --agents
devkit doctor
```

`doctor --agents` checks each skill, CLI availability, current project context and all guidance blocks. The existing per-agent JSON status fields are `current` only when all bundled skills are current. Installation is idempotent and preserves unrelated instructions. An exact `CLAUDE.md -> AGENTS.md` sibling symlink is preserved and shares the regular AGENTS.md file; other symlinks remain rejected. Edited/unmanaged skill files and modified managed instruction blocks are not overwritten. Resolve those changes yourself before reinstalling. Restart an agent session after installation so discovery refreshes. The skill tells agents to check context/list, choose scope, save without printing values, and use runtime injection. Fresh-session discovery still needs validation in the actual Codex, Claude and Google Antigravity environments; installing a file alone does not prove discovery.

The shared catalog and workflow skill responsibilities are documented in [Agent skills](agent-skills.md).

The bundled `devkit-host` skill covers operator backup, update, rehearsal, cutover
and interrupted recovery. Routine project credentials remain in `devkit-secrets`;
installing either skill grants no new administration authority. See [agent skills](agent-skills.md).
