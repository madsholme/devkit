package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// vmSelector is an explicit project claim; identifying a VM never grants access to it.
type vmSelector struct {
	Name    string     `json:"name,omitempty"`
	Control *vmControl `json:"control,omitempty"`
	UUID    string     `json:"uuid,omitempty"`
}

func validateVMSelectors(selectors []vmSelector) error {
	if len(selectors) > 128 {
		return fail("devkit.json vms accepts at most 128 mappings.")
	}
	seen := map[string]bool{}
	for _, s := range selectors {
		if (s.Name == "") == (s.UUID == "") {
			return fail("devkit.json each vms entry needs exactly one name or uuid.")
		}
		key := "uuid:" + strings.ToLower(s.UUID)
		if s.Name != "" {
			if len(s.Name) > 255 || strings.TrimSpace(s.Name) != s.Name || strings.IndexFunc(s.Name, unicode.IsControl) >= 0 {
				return fail("devkit.json vms name must be 1–255 characters without outer whitespace or control characters.")
			}
			key = "name:" + s.Name
		} else if !vmUUID.MatchString(s.UUID) {
			return fail("devkit.json vms uuid must be a valid VM UUID.")
		}
		if seen[key] {
			return fail("devkit.json vms contains a duplicate selector.")
		}
		if err := s.Control.validate(s); err != nil {
			return err
		}
		seen[key] = true
	}
	return nil
}

// filepath.Glob silently drops directory read errors. Walk each wildcard
// level so an unreadable team cannot hide a competing registration. An
// optional literal prefix that has never been created is an empty match.
func vmHarnessRoots(ctx context.Context, pattern string) ([]string, error) {
	if !filepath.IsAbs(pattern) {
		return nil, filepath.ErrBadPattern
	}
	dirs := []string{"/"}
	for _, part := range strings.Split(pattern, "/") {
		if part == "" {
			continue
		}
		if _, err := filepath.Match(part, ""); err != nil {
			return nil, err
		}
		var next []string
		for _, dir := range dirs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !strings.ContainsAny(part, `*?[\`) {
				path := filepath.Join(dir, part)
				if _, err := os.Lstat(path); os.IsNotExist(err) {
					continue
				} else if err != nil {
					return nil, err
				}
				next = append(next, path)
				continue
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				if match, _ := filepath.Match(part, entry.Name()); !match {
					continue
				}
				path := filepath.Join(dir, entry.Name())
				if entry.Type()&os.ModeSymlink != 0 {
					info, err := os.Stat(path)
					if err != nil {
						return nil, err
					}
					if info.IsDir() {
						next = append(next, path)
					}
				} else if entry.IsDir() {
					next = append(next, path)
				}
			}
		}
		dirs = next
	}
	return dirs, nil
}

// Reuse Docker's devkit.worktree labels and the harness worktree glob, without
// running Git scans or requiring Docker for VM-only projects. Never read environments.
func vmDeclaredProjectRoots(ctx context.Context, cfg hostConfig, rows []virtualMachine) ([]string, []string) {
	roots, warnings := projectDirectories(cfg)
	roots = append(roots, cfg.VMProjects...)
	for _, root := range cfg.VMProjects {
		if info, err := os.Stat(expandHome(root)); err != nil || !info.IsDir() {
			warnings = append(warnings, "A vm_projects directory is unavailable; check the host configuration.")
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		roots = append(roots, cwd)
	} else {
		warnings = append(warnings, "Cannot discover VM recipes from the current directory.")
	}
	for _, vm := range rows {
		if vm.cwd != "" {
			roots = append(roots, vm.cwd)
		}
	}
	if cfg.Harness != nil && cfg.Harness.Worktrees != "" {
		trees, err := vmHarnessRoots(ctx, expandHome(cfg.Harness.Worktrees))
		if err != nil {
			warnings = append(warnings, "Cannot expand the harness worktrees glob; check its syntax and directory access.")
		} else {
			roots = append(roots, trees...)
		}
	}
	return roots, warnings
}

// An absent optional tool is different from a configured or previously
// observed integration that can no longer supply ownership evidence.
type vmDiscoverySources struct {
	docker, libvirt bool
}

func vmSources() vmDiscoverySources {
	_, dockerErr := exec.LookPath("docker")
	_, virshErr := exec.LookPath("virsh")
	return vmDiscoverySources{docker: dockerErr == nil, libvirt: virshErr == nil}
}

func vmProjectRoots(ctx context.Context, cfg hostConfig, rows []virtualMachine) ([]string, []string) {
	return vmSources().projectRoots(ctx, cfg, rows)
}

func (sources vmDiscoverySources) projectRoots(ctx context.Context, cfg hostConfig, rows []virtualMachine) ([]string, []string) {
	roots, warnings := vmDeclaredProjectRoots(ctx, cfg, rows)
	if !sources.docker && (os.Getenv("DOCKER_HOST") != "" || os.Getenv("DOCKER_CONTEXT") != "") {
		warnings = append(warnings, "Docker is configured but its CLI is unavailable.")
	}
	if !sources.libvirt && os.Getenv("LIBVIRT_DEFAULT_URI") != "" {
		warnings = append(warnings, "Cannot verify configured libvirt ownership without virsh.")
	}
	if sources.docker {
		probeCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		out, err := vmProbe(probeCtx, "docker", "ps", "-a", "--filter", "label="+managedLabel+"=true", "--format", `{{.Label "devkit.worktree"}}`)
		if err != nil || probeCtx.Err() != nil {
			warnings = append(warnings, "Docker project discovery unavailable; check access to Docker.")
		} else {
			for _, line := range strings.Split(out, "\n") {
				if filepath.IsAbs(line) {
					roots = append(roots, line)
				} else if line != "" {
					warnings = append(warnings, "Docker project discovery returned an invalid worktree label.")
					break
				}
			}
		}
	}
	return roots, warnings
}

// A dangling or inaccessible recipe must not be mistaken for a missing one,
// including when configFile would otherwise fall back to the legacy name.
func vmRecipePath(dir string) (string, error) {
	for _, name := range []string{"devkit.json", "devbox.json"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			info, err = os.Stat(path)
		}
		if err != nil || !info.Mode().IsRegular() {
			return "", fail("A VM project recipe is unreadable or not a regular file.")
		}
		return path, nil
	}
	return "", nil
}

// The closest recipe wins for a nested launch directory. A recipe discovers
// selectors only: proximity itself never assigns VM ownership.
func readVMProjects(roots []string) ([]projectConfig, []string) {
	projects := []projectConfig{}
	warnings := []string{}
	seen := map[string]bool{}
	for _, root := range roots {
		root = expandHome(root)
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil || !filepath.IsAbs(resolved) {
			warnings = append(warnings, "VM project discovery could not resolve a recipe root.")
			continue
		}
		for dir := resolved; ; dir = filepath.Dir(dir) {
			path, err := vmRecipePath(dir)
			if err != nil {
				warnings = append(warnings, err.Error())
				break
			}
			if path != "" {
				if seen[path] {
					break
				}
				if len(seen) >= 128 {
					return projects, append(warnings, "VM project discovery limited to 128 recipes; inventory may be unassigned.")
				}
				seen[path] = true
				cfg, err := loadConfig(dir)
				if err != nil {
					warnings = append(warnings, "A VM project recipe is invalid or unreadable; check devkit.json/devbox.json and its vms selectors.")
				} else {
					// A recipe still scopes names and UUIDs when it has no VM mappings.
					projects = append(projects, cfg)
				}
				break
			}
			if parent := filepath.Dir(dir); parent == dir {
				break
			}
		}
	}
	// Check the complete set before managedVMs truncates its display rows.
	// An omitted adapter must never yield a native stop capability.
	controls := 0
	needsLibvirt := false
	for _, project := range projects {
		for _, selector := range project.VMs {
			if selector.Control != nil {
				controls++
				needsLibvirt = needsLibvirt || selector.Control.LibvirtURI != ""
			}
		}
	}
	if controls > maxVMControls {
		warnings = append(warnings, vmControlLimitNote)
	}
	if needsLibvirt {
		if _, err := exec.LookPath("virsh"); err != nil {
			warnings = append(warnings, "Cannot verify configured libvirt ownership without virsh.")
		}
	}
	return projects, warnings
}

// Only a confirmed absence of a local recipe permits host-wide name lookup.
func currentVMRecipeRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", fail("Cannot determine the current directory for VM lookup.")
	}
	projects, warnings := readVMProjects([]string{cwd})
	if len(warnings) != 0 {
		return "", fail("Cannot determine the current VM recipe: %s", warnings[0])
	}
	if len(projects) == 0 {
		return "", nil
	}
	return projects[0].root, nil
}

func assignVMProjects(rows []virtualMachine, projects []projectConfig) {
	names, uuids := map[string]int{}, map[string]int{}
	byName, byUUID := map[string]map[string]bool{}, map[string]map[string]bool{}
	rootsByName, rootsByUUID := map[string]map[string]bool{}, map[string]map[string]bool{}
	add := func(index map[string]map[string]bool, key, project string) {
		if index[key] == nil {
			index[key] = map[string]bool{}
		}
		index[key][project] = true
	}
	for _, vm := range rows {
		names[vm.Name]++
		if vm.UUID != "" {
			uuids[strings.ToLower(vm.UUID)]++
		}
	}
	for _, cfg := range projects {
		for _, s := range cfg.VMs {
			if s.UUID != "" {
				add(byUUID, strings.ToLower(s.UUID), cfg.Project)
				if cfg.root != "" {
					add(rootsByUUID, strings.ToLower(s.UUID), cfg.root)
				}
			} else {
				add(byName, s.Name, cfg.Project)
				if cfg.root != "" {
					add(rootsByName, s.Name, cfg.root)
				}
			}
		}
	}
	for i := range rows {
		vm := &rows[i]
		vm.Project = ""
		vm.ProjectNote = ""
		vm.WorktreeKey, vm.WorktreeNote = "", ""
		claims := byUUID[strings.ToLower(vm.UUID)]
		roots := rootsByUUID[strings.ToLower(vm.UUID)]
		count := uuids[strings.ToLower(vm.UUID)]
		if len(claims) == 0 {
			claims = byName[vm.Name]
			roots = rootsByName[vm.Name]
			count = names[vm.Name]
		}
		if len(claims) == 0 {
			continue
		}
		if count > 1 {
			vm.ProjectNote = "Project mapping is ambiguous: multiple active VMs share this identifier. Use a unique VM UUID or name."
			continue
		}
		if len(claims) > 1 {
			vm.ProjectNote = "Project mapping conflicts: multiple projects claim this VM. Resolve their vms entries."
			continue
		}
		for project := range claims {
			vm.Project = project
		}
		// Presentation metadata only: retain existing project/control authority. Never
		// publish recipe paths, nor select one worktree when several claim the VM.
		if len(roots) == 1 {
			for root := range roots {
				vm.WorktreeKey = digest(root)
			}
		} else if len(roots) > 1 {
			vm.WorktreeNote = "Mapped by multiple worktrees"
		}
	}
}

func groupVMProjects(rows []virtualMachine) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Project != b.Project {
			if a.Project == "" {
				return false
			}
			if b.Project == "" {
				return true
			}
			return a.Project < b.Project
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}

func discoverVMProjects(ctx context.Context, cfg hostConfig, rows []virtualMachine) []string {
	if len(rows) == 0 {
		return nil
	}
	roots, warnings := vmProjectRoots(ctx, cfg, rows)
	projects, problems := readVMProjects(roots)
	assignVMProjects(rows, projects)
	groupVMProjects(rows)
	return append(warnings, problems...)
}
