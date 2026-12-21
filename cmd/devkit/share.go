package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A public share is a cloudflared container next to a preview. Its labels are the only record of it:
// the preview it belongs to, the public hostname, the Cloudflare tunnel and DNS record, and when it expires.
// New connectors also carry the installation ID from shares/owner.json.

type share struct {
	Owner      string
	Preview    string
	Container  string
	Host       string
	URL        string
	Tunnel     string
	DNS        string
	Expires    time.Time
	Fixed      bool
	Repository string
}

func shareOf(c container) (share, bool) {
	l := c.Config.Labels
	if l["devkit.service"] != "share" {
		return share{}, false
	}
	expires, _ := time.Parse(time.RFC3339, l["devkit.share.expires"])
	return share{Owner: l["devkit.share.owner"], Preview: l["devkit.preview"], Container: c.ID, Host: l["devkit.share.host"], URL: l["devkit.share.url"],
		Tunnel: l["devkit.share.tunnel"], DNS: l["devkit.share.dns"], Expires: expires,
		Fixed: l["devkit.share.fixed"] == "true", Repository: l["devkit.repository"]}, true
}

func allShares() ([]share, error) {
	containers, err := dockerContainers()
	var shares []share
	for _, c := range containers {
		if s, ok := shareOf(c); ok {
			shares = append(shares, s)
		}
	}
	return shares, err
}

func shareFor(preview string) (share, bool, error) {
	shares, err := allShares()
	if err != nil {
		return share{}, false, err
	}
	var current share
	found := false
	for _, s := range shares {
		if s.Preview == preview {
			if found {
				return share{}, false, fail("Multiple share connectors for %s. Resolve them before cleanup.", preview)
			}
			current, found = s, true
		}
	}
	return current, found, nil
}

// machine names this host in Cloudflare resource names and comments.
var machine = func() string {
	name, _ := os.Hostname()
	return slug(name, 20)
}

// shareName is the DNS label of a preview's share: prefix + preview ID, shortened with a digest
// when that would pass the 63-character limit of a DNS label.
func shareName(prefix, preview string) string {
	name := prefix + preview
	if len(name) <= 63 {
		return name
	}
	return strings.TrimRight(name[:63-clash], "-") + "-" + digest(preview)[:clash-1]
}

// shareTarget returns a preview's running web container, its name and the port Traefik routes to.
func shareTarget(preview string) (container, string, error) {
	containers, err := containersFor(preview)
	if err != nil {
		return container{}, "", err
	}
	target := observedPreviewTarget{ID: preview, Containers: containers}
	web, err := selectObservedService(target, "")
	if err != nil {
		return container{}, "", fail("Preview %s needs exactly one web container (see devkit ls).", preview)
	}
	if !web.State.Running || web.Name == "" {
		return web, "", fail("Preview %s is not running; start it first.", preview)
	}
	labels := web.Config.Labels
	target.URL = labels["devkit.url"]
	var port int
	if _, modern := labels["devkit.web"]; !modern && labels["traefik.http.routers."+preview+".service"] == "" {
		// Pre-route previews have one Traefik-enabled container and one
		// preview-named port. Never guess from a partial or competing route.
		for key := range labels {
			if strings.HasPrefix(key, "traefik.http.routers.") || (isPortLabel(key) && key != primaryPortLabel(preview)) {
				return web, "", fail("Cannot verify the legacy web route for %s.", preview)
			}
		}
		port, err = primaryPreviewPort(target, web)
	} else {
		var endpoint previewEndpoint
		endpoint, err = checkedPreviewEndpoint(target, web)
		port = endpoint.BackendPort
	}
	if err != nil {
		return web, "", err
	}
	return web, fmt.Sprintf("http://%s:%d", strings.TrimPrefix(web.Name, "/"), port), nil
}

// setLANShareRoute lets split DNS clients use the share name covered by the
// preview's wildcard certificate. More specific private routes keep precedence.
func setLANShareRoute(labels map[string]any, preview, publicURL string) bool {
	prefix := "traefik.http.routers.devkit_share_" + preview + "."
	zone, ok := strings.CutPrefix(str(labels, "devkit.url"), "https://"+preview+".")
	host, https := strings.CutPrefix(publicURL, "https://")
	name, sibling := strings.CutSuffix(host, "."+zone)
	active := ok && https && sibling && validDomain(host, 253) && domainLabel.MatchString(name) && name != preview &&
		str(labels, "traefik.http.routers."+preview+".service") == preview
	changed := false
	for k, v := range map[string]string{"rule": "Host(`" + host + "`)", "tls": "true", "service": preview, "priority": "1"} {
		key := prefix + k
		if active && labels[key] != v {
			labels[key] = v
			changed = true
		} else if _, exists := labels[key]; !active && exists {
			delete(labels, key)
			changed = true
		}
	}
	return changed
}

// setPublicURL updates the web service and any explicitly opted-in services.
var setPublicURL = func(common, preview, publicURL string, apply bool) error {
	path := filepath.Join(runDir(common, preview), "compose.json")
	project, err := readCompose(path)
	if err != nil {
		return err
	}
	if !applyPublicURL(project, preview, publicURL) {
		return nil
	}
	if err := writeCompose(path, project); err != nil {
		return err
	}
	if apply {
		return up(path)
	}
	return nil
}

func applyPublicURL(project map[string]any, preview, publicURL string) bool {
	changed := false
	for _, s := range object(project, "services") {
		service := asObject(s)
		labels := map[string]string{}
		for k, v := range object(service, "labels") {
			labels[k], _ = v.(string)
		}
		if !isWeb(labels) && labels["devkit.share.public-url"] != "true" {
			continue
		}
		if isWeb(labels) && setLANShareRoute(object(service, "labels"), preview, publicURL) {
			changed = true
		}
		env := ensureObject(service, "environment")
		// DEVBOX_PUBLIC_URL is its name from before devbox became devkit; projects may still read it.
		for _, key := range []string{"DEVKIT_PUBLIC_URL", "DEVBOX_PUBLIC_URL"} {
			if publicURL == "" {
				_, had := env[key]
				changed = changed || had
				delete(env, key)
			} else {
				changed = changed || env[key] != publicURL
				env[key] = publicURL
			}
		}
	}
	return changed
}

func shareLabels(web container, s share) []string {
	labels := map[string]string{
		managedLabel: "true", "devkit.service": "share", "devkit.share.host": s.Host, "devkit.share.url": s.URL,
		"devkit.share.tunnel": s.Tunnel, "devkit.share.dns": s.DNS, "devkit.share.fixed": fmt.Sprint(s.Fixed),
		"devkit.share.owner": s.Owner, "devkit.share.expires": s.Expires.UTC().Format(time.RFC3339),
	}
	// The share carries its preview's labels, so it groups with the preview wherever containers are listed.
	for _, key := range []string{"devkit.preview", "devkit.mode", "devkit.project", "devkit.repository", "devkit.worktree",
		"devkit.branch", "devkit.commit", "devkit.identity", "devkit.url"} {
		labels[key] = web.Config.Labels[key]
	}
	args := []string{}
	for _, key := range sortedKeys(labels) {
		args = append(args, "--label", key+"="+labels[key])
	}
	return args
}

// startCloudflared passes only a memory-backed file reference to Docker.
var startCloudflared = func(cfg shareConfig, web container, s share, token string) (string, error) {
	path, err := writeRuntimeSecret("tunnel-"+s.Preview, token)
	if err != nil {
		return "", err
	}
	args := append([]string{"docker", "run", "-d", "--quiet", "--name", s.Preview + "-share", "--network", "devkit-proxy", "--restart", "unless-stopped", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "--mount", "type=bind,source=" + path + ",target=/run/devkit-tunnel-token,readonly"}, shareLabels(web, s)...)
	args = append(args, cfg.Image, "tunnel", "--no-autoupdate", "run", "--token-file", "/run/devkit-tunnel-token")
	return runCommand(args, runOpts{capture: true})
}

var removeContainer = func(id string) error {
	_, err := runCommand([]string{"docker", "rm", "-f", id}, runOpts{capture: true})
	return err
}

// tunnelWait is how long share waits for cloudflared to connect.
var tunnelWait = 45 * time.Second

func waitHealthy(cf *cloudflare, id string) bool {
	deadline := time.Now().Add(tunnelWait)
	for {
		if t, err := cf.getTunnel(id); err == nil && t.Status == "healthy" {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Second)
	}
}

// resolvePreview returns the named preview, or the current worktree's one when name is empty.
func resolvePreview(name string) (string, error) {
	if name != "" {
		if !previewID.MatchString(name) {
			return "", fail("Use an exact preview ID from devkit ls.")
		}
		return name, nil
	}
	root, common, err := repository()
	if err != nil {
		return "", err
	}
	return currentPreview(root, common)
}

// sharePreview makes a running preview public at <preview>.<domain>, or at a chosen label under the share domain.
func sharePreview(name, fixedHost string, hours int) error {
	cfg, err := requireShareConfig()
	if err != nil {
		return err
	}
	if name, err = resolvePreview(name); err != nil {
		return err
	}
	unlock, err := lockPreview(name)
	if err != nil {
		return err
	}
	defer unlock()
	if err := previewRecoveryGuard(name, "share"); err != nil {
		return err
	}
	if hours == 0 {
		hours = cfg.DefaultHours
	}
	if hours < 1 || hours > cfg.MaxHours {
		return fail("--hours must be between 1 and %d (max_hours in the host config).", cfg.MaxHours)
	}
	label := shareName(*cfg.Prefix, name)
	if fixedHost != "" {
		if !domainLabel.MatchString(fixedHost) {
			return fail("Use a single lowercase DNS label for the share host.")
		}
		label = fixedHost
	}
	host := label + "." + cfg.Domain
	release, err := lockShares()
	if err != nil {
		return err
	}
	defer release()
	web, service, err := shareTarget(name)
	if err != nil {
		return err
	}
	if err := initialBuildGuard(filepath.Join(runDir(web.Config.Labels["devkit.repository"], name), "compose.json")); err != nil {
		return err
	}
	shares, err := allShares()
	if err != nil {
		return err
	}
	expires := time.Now().Add(time.Duration(hours) * time.Hour).UTC().Truncate(time.Second)
	var existing *share
	for _, s := range shares {
		if s.Preview == name {
			if s.Host != host {
				return fail("%s is already shared at %s; run devkit unshare first.", name, s.URL)
			}
			if existing != nil || s.Owner == "" || s.Repository != web.Config.Labels["devkit.repository"] {
				return fail("Cannot extend a legacy or ambiguous share. End it first.")
			}
			existing = &s
		} else if s.Host == host {
			return fail("%s is in use by the share of %s.", host, s.Preview)
		}
	}
	cf := newCloudflare(cfg)
	if _, err := cf.zoneID(cfg.Domain); err != nil {
		return err
	}
	owner, err := cf.loadShareOwner(existing == nil)
	if err != nil {
		return err
	}
	if existing != nil {
		if err := owner.checkShare(cf, cfg.Domain, *existing); err != nil {
			return err
		}
		if err := existing.checkConnectors(shares); err != nil {
			return err
		}
		return extendShare(cfg, cf, web, *existing, expires)
	}
	s := share{Owner: owner.ID, Preview: name, Host: host, URL: "https://" + host, Expires: expires, Fixed: fixedHost != "",
		Repository: web.Config.Labels["devkit.repository"]}
	records, err := cf.dnsRecords(url.Values{"name": {host}})
	if err != nil {
		return err
	}
	prior := s
	for _, r := range records {
		prior.DNS, prior.Tunnel = r.ID, owner.target(r, cfg.Domain)
		if len(records) != 1 || r.Name != host || prior.Tunnel == "" || prior.checkConnectors(shares) != nil || owner.checkShare(cf, cfg.Domain, prior) != nil {
			return fail("%s already has a DNS record that devkit on this machine did not create or cannot verify for this preview.", host)
		}
	}
	t, err := cf.createTunnel(owner.prefix() + name)
	if err != nil {
		return err
	}
	if owner.preview(t) != name || t.ID == prior.Tunnel {
		return fail("Cannot verify the newly created tunnel. Inspect Cloudflare before retrying.")
	}
	s.Tunnel = t.ID
	resetURL := false
	rollback := func(cause error) error {
		if resetURL {
			cause = errors.Join(cause, setPublicURL(s.Repository, name, "", true))
		}
		return errors.Join(cause, owner.removeRemote(cf, cfg.Domain, s, prior.Tunnel))
	}
	if err := cf.routeTunnel(t.ID, host, service); err != nil {
		return rollback(err)
	}
	if prior.DNS != "" {
		if err := owner.checkShare(cf, cfg.Domain, prior); err != nil {
			return rollback(err)
		}
	}
	if s.DNS, err = cf.pointDNS(prior.DNS, host, t.ID, owner.comment()); err != nil {
		return rollback(err)
	}
	if s.DNS == "" || (prior.DNS != "" && s.DNS != prior.DNS) {
		return fail("Cannot verify the saved DNS record. Inspect Cloudflare before retrying.")
	}
	if err := owner.checkShare(cf, cfg.Domain, s); err != nil {
		return rollback(err)
	}
	token, err := cf.tunnelToken(t.ID)
	if err != nil {
		return rollback(err)
	}
	resetURL = true
	if err := setPublicURL(s.Repository, name, s.URL, true); err != nil {
		return rollback(err)
	}
	// Recreating the web service kept its container name, so the tunnel's target is unchanged.
	id, err := startCloudflared(cfg, web, s, token)
	if err != nil {
		return rollback(err)
	}
	if !waitHealthy(cf, t.ID) {
		fmt.Fprintf(os.Stderr, "The tunnel has not connected yet; check docker logs %s-share.\n", name)
	}
	fmt.Fprintln(stdout, s.URL)
	fmt.Fprintf(stdout, "share=%s preview=%s expires=%s container=%s\n", host, name, expires.Format(time.RFC3339), shortID(id))
	happened("share", name, s.URL+" until "+localTime(expires))
	return nil
}

func shortID(id string) string { return id[:min(12, len(id))] }

func localTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

// extendShare gives an existing share a new expiry. Labels cannot change on a running container,
// so the connector is replaced; the tunnel, DNS record and URL stay the same.
func extendShare(cfg shareConfig, cf *cloudflare, web container, s share, expires time.Time) error {
	token, err := cf.tunnelToken(s.Tunnel)
	if err != nil {
		return err
	}
	if err := removeContainer(s.Container); err != nil {
		return err
	}
	s.Expires = expires
	if _, err := startCloudflared(cfg, web, s, token); err != nil {
		return err
	}
	fmt.Fprintln(stdout, s.URL)
	fmt.Fprintf(stdout, "share=%s preview=%s expires=%s (extended)\n", s.Host, s.Preview, expires.Format(time.RFC3339))
	happened("extend", s.Preview, s.URL+" until "+localTime(expires))
	return nil
}

// removeShare deletes the connector, the app's public URL, the DNS record and the tunnel.
// restartApp recreates a running web container without DEVKIT_PUBLIC_URL; stop and destroy skip that.
func removeShare(s share, restartApp bool) error {
	unlock, err := lockPreview(s.Preview)
	if err != nil {
		return err
	}
	defer unlock()
	if err := previewRecoveryGuard(s.Preview, "unshare"); err != nil {
		return err
	}
	return removeShareLocked(s, restartApp)
}

// Caller holds the preview lock (including lifecycle cleanup).
func removeShareLocked(s share, restartApp bool) error {
	return removeShareLockedWith(s, restartApp, removeContainer)
}

// Only a remote-only failure permits stop, destroy or GC to continue. An
// unknown error, including lock contention, leaves local revocation unproven.
type remoteShareFailure struct{ error }

func removeShareLockedWith(s share, restartApp bool, remove func(string) error) error {
	release, err := lockShares()
	if err != nil {
		return err
	}
	defer release()
	current, found, err := shareFor(s.Preview)
	if err != nil {
		return err
	}
	if !found || current != s || s.Container == "" {
		return fail("Share changed; refresh before removal")
	}
	// Local shutdown must still work when credentials or remote proof are lost.
	localErr := remove(s.Container)
	if s.Repository == "" {
		localErr = errors.Join(localErr, fail("Cannot verify the preview's saved public URL."))
	} else if err := setPublicURL(s.Repository, s.Preview, "", restartApp); err != nil && (!restartApp || !errors.Is(err, os.ErrNotExist)) {
		localErr = errors.Join(localErr, err)
	}
	remoteErr := endRemoteShare(s)
	if localErr != nil {
		return fmt.Errorf("unsharing %s: %w", s.Preview, errors.Join(localErr, remoteErr))
	}
	if remoteErr != nil {
		return remoteShareFailure{fmt.Errorf("unsharing %s: %w", s.Preview, remoteErr)}
	}
	return nil
}

func endRemoteShare(s share) error {
	cfg, ok, err := loadShareConfig()
	if err != nil || !ok {
		return fail("Sharing is unavailable. The Cloudflare tunnel and DNS record were left in place.")
	}
	cf := newCloudflare(cfg)
	if _, err := cf.zoneID(cfg.Domain); err != nil {
		return err
	}
	o, err := cf.loadShareOwner(false)
	if err != nil {
		return err
	}
	if s.Owner == "" {
		o.ID = ""
	}
	if s.DNS == "" || s.Tunnel == "" {
		return fail("Missing local share IDs. Check Cloudflare manually.")
	}
	return o.removeRemote(cf, cfg.Domain, s, "")
}

// unshareIfShared removes a preview's share before it is stopped or destroyed.
var unshareIfShared = func(preview string) error { return unshareCleanupWith(preview, stdout, removeContainer) }

func unshareCleanupWith(preview string, out io.Writer, remove func(string) error) error {
	s, ok, err := shareFor(preview)
	if err != nil || !ok {
		return err
	}
	if err := removeShareLockedWith(s, false, remove); err != nil {
		return err
	}
	fmt.Fprintf(out, "unshared: %s\n", s.URL)
	happened("unshare", preview, s.URL)
	return nil
}

func unsharePreview(name string) error {
	name, err := resolvePreview(name)
	if err != nil {
		return err
	}
	s, ok, err := shareFor(name)
	if err != nil {
		return err
	}
	if !ok {
		return fail("%s is not shared.", name)
	}
	if err := removeShare(s, true); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "unshared: %s\n", s.URL)
	happened("unshare", name, s.URL)
	return nil
}

// reapExpired removes every share whose time is up; it returns what it removed.
func reapExpired(now time.Time) ([]string, error) {
	shares, err := allShares()
	if err != nil {
		return nil, err
	}
	var removed []string
	var problems []string
	for _, s := range shares {
		if s.Expires.IsZero() || now.Before(s.Expires) {
			continue
		}
		if err := removeShare(s, true); err != nil {
			problems = append(problems, err.Error())
			failed("expire", s.Preview, err)
			continue
		}
		removed = append(removed, s.URL)
		happened("expire", s.Preview, s.URL)
	}
	if len(problems) > 0 {
		return removed, errors.New(strings.Join(problems, "; "))
	}
	return removed, nil
}

// Read both inventories before considering any deletion. Include legacy
// resources for diagnostics only, never as candidates for automated cleanup.
func shareInventory(cf *cloudflare, o shareOwner) ([]tunnel, []dnsRecord, error) {
	legacy := shareOwner{Machine: o.Machine}
	tunnels, err := cf.listTunnels(legacy.prefix())
	if err != nil {
		return nil, nil, fail("Cannot obtain a complete Cloudflare Tunnel list. Check access and pagination.")
	}
	records, err := cf.dnsRecords(url.Values{"comment.exact": {legacy.comment()}})
	if err == nil && o.ID != "" {
		var owned []dnsRecord
		owned, err = cf.dnsRecords(url.Values{"comment.exact": {o.comment()}})
		records = append(records, owned...)
	}
	if err != nil {
		return nil, nil, fail("Cannot obtain a complete DNS list. Check access and pagination.")
	}
	return tunnels, records, nil
}

func oldShareResource(created string, grace time.Duration) bool {
	t, err := time.Parse(time.RFC3339, created)
	return err == nil && time.Since(t) > grace
}

// Each candidate comprises a tunnel and, if present, its single bound CNAME.
// A DNS record alone does not establish which preview its target belongs to.
func leftovers(o shareOwner, domain string, tunnels []tunnel, records []dnsRecord, shares []share, grace time.Duration) ([]share, error) {
	candidates := map[string]share{}
	protected := map[string]bool{}
	legacy := shareOwner{Machine: o.Machine}
	var uncertain error
	for _, t := range tunnels {
		if t.DeletedAt != nil || !oldShareResource(t.CreatedAt, grace) {
			continue
		}
		s := share{Owner: o.ID, Tunnel: t.ID, Preview: o.preview(t)}
		if s.checkConnectors(shares) != nil {
			continue
		}
		if o.ID == "" || s.Preview == "" {
			if legacy.preview(t) != "" && !versionedTunnel.MatchString(t.Name) || o.ID == "" || strings.HasPrefix(t.Name, o.prefix()) {
				uncertain = fail("Unverified or legacy Cloudflare leftovers require manual reconciliation.")
			}
			continue
		}
		candidates[t.ID] = s
	}
	for _, r := range records {
		id := strings.TrimSuffix(r.Content, ".cfargotunnel.com")
		s, ok := candidates[id]
		s.DNS, s.Host, s.URL = r.ID, r.Name, "https://"+r.Name
		s.Tunnel = id
		if s.checkConnectors(shares) != nil || !oldShareResource(r.CreatedOn, grace) {
			protected[id] = true
			continue
		}
		if !ok || o.ID == "" || o.target(r, domain) != id || candidates[id].DNS != "" {
			protected[id] = true
			uncertain = fail("Unverified or legacy Cloudflare leftovers require manual reconciliation.")
			continue
		}
		candidates[id] = s
	}
	var lost []share
	for _, id := range sortedKeys(candidates) {
		if !protected[id] {
			lost = append(lost, candidates[id])
		}
	}
	return lost, uncertain
}

// sweepOrphans never takes a preview lock. Unshare and extension hold the
// installation lock across local changes and remote operations.
func sweepOrphans(cfg shareConfig, grace time.Duration) ([]string, error) {
	release, err := lockShares()
	if err != nil {
		return nil, err
	}
	defer release()
	shares, err := allShares()
	if err != nil {
		return nil, fail("Cannot list local share connectors.")
	}
	cf := newCloudflare(cfg)
	if _, err := cf.zoneID(cfg.Domain); err != nil {
		return nil, fail("Cannot resolve the Cloudflare share zone.")
	}
	o, err := cf.loadShareOwner(false)
	if err != nil {
		return nil, err
	}
	tunnels, records, err := shareInventory(cf, o)
	if err != nil {
		return nil, err
	}
	lost, problems := leftovers(o, cfg.Domain, tunnels, records, shares, grace)
	var removed []string
	for _, s := range lost {
		if s.DNS != "" {
			if err := o.recheckOrphan(cf, cfg.Domain, s, grace); err != nil {
				problems = errors.Join(problems, err)
				continue
			}
			if err := cf.deleteDNS(s.DNS); err != nil {
				problems = errors.Join(problems, fail("Cannot remove DNS record %s. Its tunnel was retained.", s.Host))
				continue
			}
			removed = append(removed, "DNS "+s.Host)
			happened("sweep", "", "DNS record "+s.Host)
		}
		s.DNS = ""
		if err := o.recheckOrphan(cf, cfg.Domain, s, grace); err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		if err := cf.deleteTunnel(s.Tunnel); err != nil {
			problems = errors.Join(problems, fail("Cannot remove the tunnel for %s. Check Cloudflare access and connections.", s.Preview))
			continue
		}
		name := "tunnel " + o.prefix() + s.Preview
		removed = append(removed, name)
		happened("sweep", "", name)
	}
	return removed, problems
}

func listShares() error {
	shares, err := allShares()
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, "PREVIEW\tURL\tEXPIRES\tHOST")
	for _, s := range shares {
		kind := "preview"
		if s.Fixed {
			kind = "fixed"
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", s.Preview, s.URL, s.Expires.Local().Format("2006-01-02 15:04"), kind)
	}
	return nil
}

// cleanShares is devkit unshare --expired: remove expired shares, then sweep leftovers.
func cleanShares() error {
	removed, err := reapExpired(time.Now())
	for _, r := range removed {
		fmt.Fprintf(stdout, "unshared (expired): %s\n", r)
	}
	if err != nil {
		return err
	}
	swept, err := sweepConfiguredShares()
	for _, r := range swept {
		fmt.Fprintf(stdout, "removed leftover %s\n", r)
	}
	return err
}

func sweepConfiguredShares() ([]string, error) {
	cfg, ok, err := loadShareConfig()
	if err != nil {
		return nil, fail("Cannot load sharing credentials or configuration.")
	}
	if !ok {
		return nil, nil
	}
	return sweepOrphans(cfg, 10*time.Minute)
}

// The CLI already records failure in dispatch. Background runs report their
// own single failure while retaining each successful removal in history.
func scheduledSweep(out, diagnostics io.Writer) {
	swept, err := sweepConfiguredShares()
	for _, r := range swept {
		fmt.Fprintf(out, "devkit web: removed leftover %s\n", r)
	}
	if err != nil {
		fmt.Fprintf(diagnostics, "devkit web: sweeping shares: %v\n", err)
		failed("sweep", "", err)
	}
}
