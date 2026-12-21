package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const dnsRestoreWarning = "DNS credential restoration failed. Check devkit doctor and retry with devkit proxy up."

// Traefik mounts the directory, so replacing missing files needs neither a
// Compose update nor a proxy restart. Leave rotations to explicit proxy up.
func restoreDNSCredentials(ctx context.Context) (bool, error) {
	cfg, err := loadHostConfig()
	if err != nil || !vaultEnabled(cfg) || cfg.Proxy == nil || cfg.Proxy.DNSProvider != "cloudflare" {
		return false, err
	}
	missing, err := missingDNSCredentials(cfg.Proxy)
	if err != nil || len(missing) == 0 {
		return false, err
	}

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	probe, err := newVaultClient(cfg.Secrets.Address, "")
	if err != nil {
		return false, err
	}
	status, err := probe.status(ctx)
	if err != nil || status.State != "ready" {
		return false, err
	}
	unlock, err := lockSecretState()
	if err != nil {
		return false, err
	}
	defer unlock()
	client, err := managedVaultClient()
	if err != nil {
		return false, err
	}
	if client.address != probe.address {
		return false, fail("OpenBao address changed")
	}

	// Resolve the whole set first. A failed read must leave the directory untouched.
	values := map[string]string{}
	for _, path := range sortedKeys(missing) {
		value, _, err := client.read(ctx, missing[path])
		if err != nil || strings.TrimSpace(value) == "" {
			return false, fail("DNS credential unavailable")
		}
		values[path] = value
	}
	current, err := loadHostConfig()
	if err != nil || !vaultEnabled(current) || current.Secrets.Address != cfg.Secrets.Address ||
		current.Proxy == nil || current.Proxy.DNSProvider != cfg.Proxy.DNSProvider ||
		!maps.Equal(current.Proxy.DNSEnv, cfg.Proxy.DNSEnv) {
		return false, fail("DNS configuration changed")
	}
	if err := prepareSecretRuntime(); err != nil {
		return false, err
	}
	for _, path := range sortedKeys(values) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if err := publishPrivate(path, []byte(values[path]), os.Link); err != nil {
			return false, err
		}
	}
	happened("proxy dns restore", "", "")
	return true, nil
}

// Validate every source and destination before making any authenticated request.
func missingDNSCredentials(proxy *proxyConfig) (map[string]string, error) {
	if err := checkProxy(proxy); err != nil {
		return nil, err
	}
	if err := prepareSecretRuntime(); err != nil {
		return nil, err
	}
	missing := map[string]string{}
	for key, source := range proxy.DNSEnv {
		// Background work must never execute commands or export system secrets.
		ref, err := vaultReferencePath(source.OpenBao)
		if err != nil || !strings.HasPrefix(ref, "devkit/integrations/") ||
			source != (secretSource{OpenBao: source.OpenBao}) || !vaultSegment.MatchString("dns-"+key) {
			return nil, fail("Expected a managed DNS integration")
		}
		path := filepath.Join(secretRuntimeDir(), "dns-"+key)
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			missing[path] = ref
			continue
		}
		if err != nil {
			return nil, err
		}
		owner, ok := st.Sys().(*syscall.Stat_t)
		if !ok || int(owner.Uid) != os.Getuid() || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() == 0 {
			return nil, fail("Unsafe DNS credential file")
		}
	}
	return missing, nil
}
