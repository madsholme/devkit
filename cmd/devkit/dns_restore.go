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

var linkDNSCredential = os.Link

const dnsRestoreWarning = "DNS credential restoration failed. Check devkit doctor and retry with devkit proxy up."

// Maintenance follows the configured vault. CLI unseal pins its original endpoint.
func restoreDNSCredentials(ctx context.Context) (bool, error) {
	return restoreDNSCredentialsForVault(ctx, "")
}

func restoreDNSCredentialsForVault(ctx context.Context, unsealedAddress string) (bool, error) {
	cfg, err := loadHostConfig()
	if err != nil || !vaultEnabled(cfg) || cfg.Proxy == nil || cfg.Proxy.DNSProvider != "cloudflare" {
		return false, err
	}
	probe, err := newVaultClient(cfg.Secrets.Address, "")
	if err != nil {
		return false, err
	}
	if unsealedAddress != "" && probe.address != unsealedAddress {
		return false, fail("OpenBao address changed")
	}
	missing, err := missingDNSCredentials(cfg.Proxy)
	if err != nil || len(missing) == 0 {
		return false, err
	}

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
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
	if err := prepareSecretRuntime(); err != nil {
		return false, err
	}
	staged := map[string]string{}
	paths := sortedKeys(values)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		tmp, err := stagePrivate(path, []byte(values[path]))
		if err != nil {
			return false, err
		}
		defer os.Remove(tmp)
		staged[path] = tmp
	}

	current, err := loadHostConfig()
	if err != nil || !vaultEnabled(current) || current.Secrets.Address != cfg.Secrets.Address ||
		current.Proxy == nil || current.Proxy.DNSProvider != cfg.Proxy.DNSProvider ||
		!maps.Equal(current.Proxy.DNSEnv, cfg.Proxy.DNSEnv) {
		return false, fail("DNS configuration changed")
	}
	stillMissing, err := missingDNSCredentials(current.Proxy)
	if err != nil || !maps.Equal(stillMissing, missing) {
		return false, fail("DNS credential destinations changed")
	}

	// Each link is create-only. A later failure must not undo someone else's
	// concurrent replacement. Record partial delivery and retry the missing set.
	for i, path := range paths {
		err := ctx.Err()
		if err == nil {
			err = linkDNSCredential(staged[path], path)
		}
		if err != nil {
			if i > 0 {
				record(event{Action: "proxy dns restore", Detail: "Partial DNS credential delivery."})
			}
			return false, err
		}
	}
	if err := syncPrivateDir(secretRuntimeDir()); err != nil {
		record(event{Action: "proxy dns restore", Detail: "DNS credentials delivered but directory sync failed."})
		return false, err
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
