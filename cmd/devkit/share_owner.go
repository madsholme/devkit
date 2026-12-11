package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type shareOwner struct {
	ID      string `json:"id"`
	Machine string `json:"machine"`
	Account string `json:"account"`
	Zone    string `json:"zone"`
}

func shareStateDir() string { return filepath.Join(stateDir(), "shares") }

// Lock the directory itself so a sweep cannot see the gap while replacing a
// connector. Lifecycle callers already hold their preview lock. Sweep never takes one.
func lockShares() (func(), error) {
	dir := shareStateDir()
	if err := privateDir(dir); err != nil {
		return nil, fail("Share state needs a private directory owned by this user.")
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fail("Another share operation is running. Retry after it finishes.")
	}
	return func() { f.Close() }, nil
}

var ownerID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var cloudflareID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,64}$`)

// Resolve the zone first. Only new shares may create the identity, under lockShares.
// A missing file gives legacy checks a machine name but no installation authority.
func (cf *cloudflare) loadShareOwner(create bool) (shareOwner, error) {
	if !cloudflareID.MatchString(cf.account) || !cloudflareID.MatchString(cf.zone) {
		return shareOwner{}, fail("Invalid Cloudflare share account or zone.")
	}
	dir := shareStateDir()
	path := filepath.Join(dir, "owner.json")
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		if err != nil || privateDir(dir) != nil {
			return shareOwner{}, fail("Unsafe share state directory.")
		}
	}
	b, err := readPrivate(path, 4096)
	if errors.Is(err, os.ErrNotExist) {
		o := shareOwner{Machine: machine(), Account: cf.account, Zone: cf.zone}
		if create {
			var id [16]byte
			rand.Read(id[:])
			o.ID = hex.EncodeToString(id[:])
			data, _ := json.Marshal(o)
			if err := writePrivate(path, data); err != nil {
				return shareOwner{}, fail("Cannot save the share owner.")
			}
		}
		return o, nil
	}
	var o shareOwner
	if err != nil || json.Unmarshal(b, &o) != nil || !ownerID.MatchString(o.ID) || slug(o.Machine, 20) != o.Machine {
		return shareOwner{}, fail("Invalid or unreadable share owner. Restore the original private shares/owner.json.")
	}
	if o.Account != cf.account || o.Zone != cf.zone {
		return shareOwner{}, fail("The share owner belongs to a different Cloudflare account or zone.")
	}
	return o, nil
}

func (o shareOwner) prefix() string {
	prefix := "devkit-" + o.Machine + "-"
	if o.ID != "" {
		prefix += o.ID + "-"
	}
	return prefix
}

func (o shareOwner) comment() string {
	if o.ID == "" {
		return "devkit share " + o.Machine
	}
	return "devkit share " + o.Machine + " " + o.ID
}

func (o shareOwner) preview(t tunnel) string {
	name, ok := strings.CutPrefix(t.Name, o.prefix())
	if !ok || !cloudflareID.MatchString(t.ID) || !domainLabel.MatchString(name) || t.DeletedAt != nil {
		return ""
	}
	return name
}

func (o shareOwner) target(r dnsRecord, domain string) string {
	label, hasZone := strings.CutSuffix(r.Name, "."+domain)
	id, ok := strings.CutSuffix(r.Content, ".cfargotunnel.com")
	if !hasZone || !domainLabel.MatchString(label) || !cloudflareID.MatchString(r.ID) || r.Type != "CNAME" || r.Comment != o.comment() || !ok || !cloudflareID.MatchString(id) {
		return ""
	}
	return id
}

func (o shareOwner) checkTunnel(cf *cloudflare, id, preview string) error {
	if cloudflareID.MatchString(id) && preview != "" {
		if t, err := cf.getTunnel(id); err == nil && t.ID == id && o.preview(t) == preview {
			return nil
		}
	}
	return fail("Cannot verify Cloudflare tunnel ownership. Check the share manually.")
}

// Legacy ownership is only valid for ending an exact existing local share.
// Never use the machine name alone to extend a connector or reclaim an orphan.
func (o shareOwner) checkShare(cf *cloudflare, domain string, s share) error {
	if o.ID == s.Owner && cloudflareID.MatchString(s.DNS) && s.URL == "https://"+s.Host {
		if err := o.checkTunnel(cf, s.Tunnel, s.Preview); err != nil {
			return err
		}
		r, err := cf.getDNS(s.DNS)
		if err == nil && r.ID == s.DNS && r.Name == s.Host && o.target(r, domain) == s.Tunnel {
			return nil
		}
	}
	return fail("Cannot verify share ownership and DNS target. Check the share manually.")
}

// A second connector claiming either ID or the same host is not evidence that
// the resource is free, even if its other labels do not match.
func (s share) checkConnectors(shares []share) error {
	for _, other := range shares {
		if other != s && (s.Preview == other.Preview || s.Host == other.Host || s.Tunnel != "" && s.Tunnel == other.Tunnel || s.DNS != "" && s.DNS == other.DNS) {
			return fail("A share connector claims this resource. Check the share manually.")
		}
	}
	return nil
}

// On rollback the tunnel may be the only resource created so far. If a
// previously proven record was repointed, restore it instead of deleting it.
func (o shareOwner) removeRemote(cf *cloudflare, domain string, s share, restore string) error {
	shares, err := allShares()
	if err != nil {
		return err
	}
	if err := s.checkConnectors(shares); err != nil {
		return err
	}
	if s.DNS != "" {
		if err := o.checkShare(cf, domain, s); err != nil {
			return err
		}
		if restore != "" {
			if err := o.checkTunnel(cf, restore, s.Preview); err != nil {
				return err
			}
			_, err = cf.pointDNS(s.DNS, s.Host, restore, o.comment())
		} else {
			err = cf.deleteDNS(s.DNS)
		}
		if err != nil {
			return err
		}
	}
	if err := o.checkTunnel(cf, s.Tunnel, s.Preview); err != nil {
		return err
	}
	return cf.deleteTunnel(s.Tunnel)
}

var versionedTunnel = regexp.MustCompile(`-[0-9a-f]{32}-`)

func (o shareOwner) recheckOrphan(cf *cloudflare, domain string, s share, grace time.Duration) error {
	t, err := cf.getTunnel(s.Tunnel)
	if err != nil || t.ID != s.Tunnel || o.preview(t) != s.Preview || !oldShareResource(t.CreatedAt, grace) {
		return fail("Cannot revalidate the leftover tunnel for %s.", s.Preview)
	}
	if s.DNS != "" {
		r, err := cf.getDNS(s.DNS)
		if err != nil || r.Name != s.Host || r.ID != s.DNS || o.target(r, domain) != s.Tunnel || !oldShareResource(r.CreatedOn, grace) {
			return fail("Cannot revalidate the leftover DNS record for %s.", s.Preview)
		}
	}
	shares, err := allShares()
	if err != nil {
		return fail("Cannot recheck share connectors.")
	}
	return s.checkConnectors(shares)
}
