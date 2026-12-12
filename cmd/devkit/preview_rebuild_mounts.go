package main

import (
	"path"
	"strings"
)

// Compare the saved Compose model with Docker's effective mount destinations.
// Never include sources, volume names or option values in operation reports.
func validateRebuildMounts(model map[string]any, service string, c container) error {
	saved := object(object(model, "services"), service)
	want, got := map[string]containerMount{}, map[string]containerMount{}
	problem := func(target, reason string) error {
		return fail("Service %q mount %q: %s", service, target, reason)
	}
	add := func(set map[string]containerMount, m containerMount) error {
		if !path.IsAbs(m.Destination) {
			return problem(m.Destination, "invalid destination")
		}
		if _, exists := set[m.Destination]; exists {
			return problem(m.Destination, "duplicate destination")
		}
		set[m.Destination] = m
		return nil
	}

	volumes, _ := saved["volumes"].([]any)
	for _, entry := range volumes {
		v := asObject(entry)
		m := containerMount{Type: str(v, "type"), Destination: str(v, "target"), RW: !truthy(v["read_only"])}
		source := str(v, "source")
		switch m.Type {
		case "volume":
			m.Name = str(object(object(model, "volumes"), source), "name")
			options := object(v, "volume")
			m.volumeOptions = containerVolumeOptions{NoCopy: truthy(options["nocopy"]), Subpath: str(options, "subpath")}
			if m.Name == "" {
				return problem(m.Destination, "unresolved volume name")
			}
		case "bind":
			m.Source = source
			m.Propagation = str(object(v, "bind"), "propagation")
			m.Mode = str(object(v, "bind"), "selinux")
		default:
			return problem(m.Destination, "unsupported type")
		}
		if err := add(want, m); err != nil {
			return err
		}
	}

	// Compose implements local file secrets and configs as read-only binds.
	for _, kind := range []string{"secrets", "configs"} {
		refs, _ := saved[kind].([]any)
		for _, entry := range refs {
			ref := asObject(entry)
			source := str(ref, "source")
			target := firstOf(str(ref, "target"), source)
			if !path.IsAbs(target) {
				base := "/"
				if kind == "secrets" {
					base = "/run/secrets"
				}
				target = path.Join(base, target)
			}
			file := str(object(object(model, kind), source), "file")
			if !path.IsAbs(file) {
				return problem(target, "cannot verify file source")
			}
			if err := add(want, containerMount{Type: "bind", Source: file, Destination: target}); err != nil {
				return err
			}
		}
	}

	// Service tmpfs entries appear in HostConfig.Tmpfs, outside Mounts.
	tmpfs, _ := saved["tmpfs"].([]any)
	for _, entry := range tmpfs {
		spec, _ := entry.(string)
		target, options, _ := strings.Cut(spec, ":")
		if err := add(want, containerMount{Type: "tmpfs", Destination: target, Mode: options}); err != nil {
			return err
		}
	}
	for _, m := range c.Mounts {
		if err := add(got, m); err != nil {
			return err
		}
	}
	for _, spec := range c.HostConfig.Mounts {
		if spec.Type == "volume" {
			m := got[spec.Target]
			if m.Type != "volume" {
				return problem(spec.Target, "missing or conflicting volume mount")
			}
			m.volumeOptions = spec.VolumeOptions
			got[spec.Target] = m
		}
	}
	for target, options := range c.HostConfig.Tmpfs {
		if err := add(got, containerMount{Type: "tmpfs", Destination: target, Mode: options}); err != nil {
			return err
		}
	}

	targets := sortedKeys(want)
	for _, target := range targets {
		if _, ok := got[target]; !ok {
			return problem(target, "missing destination")
		}
	}
	for _, target := range sortedKeys(got) {
		if _, ok := want[target]; !ok {
			return problem(target, "unexpected destination")
		}
	}
	for _, target := range targets {
		if fields := rebuildMountDifferences(want[target], got[target]); len(fields) > 0 {
			return problem(target, "different "+strings.Join(fields, ", "))
		}
	}
	return nil
}

func rebuildMountDifferences(want, got containerMount) []string {
	if want.Type != got.Type {
		return []string{"type"}
	}
	var fields []string
	if want.RW != got.RW {
		fields = append(fields, "read-only access")
	}
	switch want.Type {
	case "volume":
		if want.Name != got.Name {
			fields = append(fields, "volume name")
		}
		if want.volumeOptions != got.volumeOptions {
			fields = append(fields, "volume options")
		}
	case "bind":
		if want.Source != got.Source {
			fields = append(fields, "bind source")
		}
		if firstOf(want.Propagation, "rprivate") != firstOf(got.Propagation, "rprivate") {
			fields = append(fields, "propagation")
		}
		// Docker may omit ro/rw from Mode. RW is authoritative for access.
		var relabel string
		for _, option := range strings.Split(got.Mode, ",") {
			if option == "z" || option == "Z" {
				relabel += option
			}
		}
		if want.Mode != relabel {
			fields = append(fields, "SELinux options")
		}
	case "tmpfs":
		if want.Mode != got.Mode {
			fields = append(fields, "tmpfs options")
		}
	}
	return fields
}
