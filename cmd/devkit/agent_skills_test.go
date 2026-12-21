package main

import (
	"context"
	"encoding/json"
	projecttemplate "github.com/steenfeldt/devkit/project-template"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentSkillsInstallPreservesUserEdits(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "devkit-secrets")
	if e := installSecretsSkill(path); e != nil {
		t.Fatal(e)
	}
	if got := secretsSkillStatus(path); got != "current" {
		t.Fatal(got)
	}
	if e := installSecretsSkill(path); e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(path, "SKILL.md")
	original, e := os.ReadFile(target)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(original), "--scope worktree") || !strings.Contains(string(original), "--stdin") {
		t.Fatal("missing CLI workflow")
	}
	edited := append(original, []byte("\nUser addition\n")...)
	if e = os.WriteFile(target, edited, 0600); e != nil {
		t.Fatal(e)
	}
	if e = installSecretsSkill(path); e == nil {
		t.Fatal("overwrote edited skill")
	}
	actual, _ := os.ReadFile(target)
	if string(actual) != string(edited) {
		t.Fatal("user edit changed")
	}
	if e = os.Remove(target); e != nil {
		t.Fatal(e)
	}
	if e = installSecretsSkill(path); e != nil {
		t.Fatal("missing asset repair", e)
	}
}

func TestManagedAgentSkillsDistributeVMRulesAndPreserveEdits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := managedAgentSkills("install"); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{".agents", ".claude"} {
		path := filepath.Join(home, folder, "skills", "devkit-vms", "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal("VM skill was not distributed", err)
		}
		for _, rule := range []string{"SPICE", "Tailscale", "firewall", "devkit-secrets", "restart"} {
			if !strings.Contains(string(data), rule) {
				t.Fatalf("missing %s", rule)
			}
		}
	}
	path := filepath.Join(home, ".agents", "skills", "devkit-vms", "SKILL.md")
	original, _ := os.ReadFile(path)
	edited := append(original, []byte("\nUser customization\n")...)
	if err := os.WriteFile(path, edited, 0600); err != nil {
		t.Fatal(err)
	}
	status, err := managedAgentSkills("status")
	if err != nil || status["codex"] != "edited" || status["claude"] != "current" {
		t.Fatal(status, err)
	}
	if _, err := managedAgentSkills("repair"); err == nil {
		t.Fatal("edited VM skill overwritten")
	}
	actual, _ := os.ReadFile(path)
	if string(actual) != string(edited) {
		t.Fatal("user VM rules changed")
	}
}

func TestAgentCLIInstallsBothProjectGuides(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := newGitRepo(t)
	path := filepath.Join(repo.root, "AGENTS.md")
	if err := os.WriteFile(path, []byte("# Keep project rules\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := agentsSkillsCLI([]string{"skills", "install", "--project", repo.root}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		data, err := os.ReadFile(filepath.Join(repo.root, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"<!-- devkit-secrets begin", "<!-- devkit-vms begin", "<!-- devkit-previews begin", "<!-- devkit-troubleshooting begin", "<!-- devkit-projects begin"} {
			if strings.Count(string(data), marker) != 1 {
				t.Fatalf("%s missing/duplicated %s", name, marker)
			}
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# Keep project rules\n") {
		t.Fatal("project rules lost")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("mode changed")
	}
	for _, skill := range bundledAgentSkills() {
		edited := strings.Replace(string(data), "Use the "+skill.name+" skill", "My custom policy", 1)
		if edited == string(data) {
			t.Fatal("edit fixture did not match", skill.name)
		}
		os.WriteFile(path, []byte(edited), 0600)
		if _, err := agentsSkillsCLI([]string{"skills", "repair", "--project", repo.root}); err == nil {
			t.Fatal("edited guidance overwritten", skill.name)
		}
		after, _ := os.ReadFile(path)
		if string(after) != edited {
			t.Fatal("edited guidance changed", skill.name)
		}
	}
}

func TestWorkflowSkillsAreInstalledAndProtected(t *testing.T) {
	for _, name := range []string{"devkit-previews", "devkit-troubleshooting", "devkit-projects"} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			if _, err := managedAgentSkills("install"); err != nil {
				t.Fatal(err)
			}
			for _, agent := range []string{".agents", ".claude"} {
				data, err := os.ReadFile(filepath.Join(home, agent, "skills", name, "SKILL.md"))
				if err != nil {
					t.Fatal("workflow skill missing", err)
				}
				if !strings.HasPrefix(string(data), "---\nname: "+name+"\ndescription: Use when ") {
					t.Fatal("installed discovery metadata is invalid", name)
				}
			}
			path := filepath.Join(home, ".agents", "skills", name, "SKILL.md")
			original, _ := os.ReadFile(path)
			os.Remove(path)
			status, err := managedAgentSkills("status")
			if err != nil || status["codex"] != "missing" || status["claude"] != "current" {
				t.Fatal(status, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("status repaired a file")
			}
			if _, err := managedAgentSkills("repair"); err != nil {
				t.Fatal(err)
			}
			repaired, _ := os.ReadFile(path)
			if string(repaired) != string(original) {
				t.Fatal("repair differs from bundled skill")
			}
			edited := append(original, []byte("\nUser workflow customization\n")...)
			os.WriteFile(path, edited, 0600)
			if _, err := managedAgentSkills("repair"); err == nil {
				t.Fatal("edited workflow skill overwritten")
			}
			after, _ := os.ReadFile(path)
			if string(after) != string(edited) {
				t.Fatal("custom workflow lost")
			}
		})
	}
}

func TestVMSkillUpgradeAndSelectedAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := managedAgentSkillsFor("install", "codex"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Fatal("unselected agent modified", err)
	}
	dir := filepath.Join(home, ".agents", "skills", "devkit-vms")
	old := []byte("Previous managed VM guidance\n")
	m, _ := json.Marshal(secretsSkillManifest{"0", skillHash(old)})
	os.WriteFile(filepath.Join(dir, "SKILL.md"), old, 0600)
	os.WriteFile(filepath.Join(dir, ".devkit-managed.json"), m, 0600)
	status, err := managedAgentSkillsFor("status", "codex")
	if err != nil || status["codex"] != "outdated" {
		t.Fatal(status, err)
	}
	if _, err := managedAgentSkillsFor("repair", "codex"); err != nil {
		t.Fatal(err)
	}
	status, _ = managedAgentSkillsFor("status", "codex")
	if status["codex"] != "current" {
		t.Fatal(status)
	}
	outside := filepath.Join(home, "custom.md")
	os.WriteFile(outside, []byte("preserve"), 0600)
	os.Remove(filepath.Join(dir, "SKILL.md"))
	if err := os.Symlink(outside, filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := managedAgentSkillsFor("repair", "codex"); err == nil {
		t.Fatal("symlink accepted")
	}
	data, _ := os.ReadFile(outside)
	if string(data) != "preserve" {
		t.Fatal("symlink target changed")
	}
}

func TestProjectAndSecretSkillUpgradeAllAgents(t *testing.T) {
	for _, agent := range []struct{ name, folder, other string }{
		{"codex", ".agents", ".claude"}, {"claude", ".claude", ".agents"},
		{"antigravity", ".gemini/config", ".agents"},
	} {
		for _, name := range []string{"devkit-projects", "devkit-secrets"} {
			t.Run(agent.name+"/"+name, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				if _, err := managedAgentSkillsFor("install", agent.name); err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(home, agent.folder, "skills", name)
				path := filepath.Join(dir, "SKILL.md")
				current, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				old := []byte("Previous managed guidance\n")
				manifest, _ := json.Marshal(secretsSkillManifest{"0", skillHash(old)})
				if err := os.WriteFile(path, old, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".devkit-managed.json"), manifest, 0600); err != nil {
					t.Fatal(err)
				}
				status, err := managedAgentSkillsFor("status", agent.name)
				if err != nil || status[agent.name] != "outdated" {
					t.Fatal(status, err)
				}
				if _, err := managedAgentSkillsFor("repair", agent.name); err != nil {
					t.Fatal(err)
				}
				upgraded, err := os.ReadFile(path)
				if err != nil || string(upgraded) != string(current) {
					t.Fatal("upgrade did not restore current guidance", err)
				}
				status, err = managedAgentSkillsFor("status", agent.name)
				if err != nil || status[agent.name] != "current" {
					t.Fatal("upgrade did not update the manifest", status, err)
				}
				if _, err := os.Stat(filepath.Join(home, agent.other)); !os.IsNotExist(err) {
					t.Fatal("selected-agent upgrade touched other agent", err)
				}
			})
		}
	}
}

func TestProjectTemplatesContainCurrentGuidance(t *testing.T) {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		data, err := projecttemplate.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, skill := range bundledAgentSkills() {
			if !strings.Contains(string(data), skill.instructions) {
				t.Fatal(name, skill.name, "template differs from installed guidance")
			}
			marker := "<!-- " + skill.name + " begin sha256:" + skillHash([]byte(skill.instructions)) + " -->"
			if strings.Count(string(data), marker) != 1 {
				t.Fatal(name, skill.name, "invalid managed block")
			}
		}
	}
}

func TestProjectGuidancePreservesClaudeSiblingAlias(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := newGitRepo(t)
	alias := filepath.Join(repo.root, "CLAUDE.md")
	os.Remove(alias)
	if err := os.Symlink("AGENTS.md", alias); err != nil {
		t.Fatal(err)
	}
	if _, err := agentsSkillsCLI([]string{"skills", "install", "--project", repo.root}); err != nil {
		t.Fatal(err)
	}
	if link, err := os.Readlink(alias); err != nil || link != "AGENTS.md" {
		t.Fatal("alias changed", link, err)
	}
	data, _ := os.ReadFile(filepath.Join(repo.root, "AGENTS.md"))
	if !strings.Contains(string(data), vmInstructionBody) {
		t.Fatal("missing shared VM guidance")
	}
	for _, check := range agentProjectChecks(repo.root) {
		if check.Name == "CLAUDE.md" && check.Status != "ok" {
			t.Fatal(check)
		}
	}
	os.Remove(alias)
	outside := filepath.Join(t.TempDir(), "AGENTS.md")
	os.WriteFile(outside, []byte("outside"), 0600)
	os.Symlink(outside, alias)
	if _, err := agentsSkillsCLI([]string{"skills", "install", "--project", repo.root}); err == nil {
		t.Fatal("external symlink accepted")
	}
	data, _ = os.ReadFile(outside)
	if string(data) != "outside" {
		t.Fatal("external instructions changed")
	}
}
func TestAgentInstructionsPreserveSurroundingContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "AGENTS.md")
	if e := os.WriteFile(path, []byte("# User rules\nKeep these.\n"), 0644); e != nil {
		t.Fatal(e)
	}
	if e := installSecretsInstructions(path); e != nil {
		t.Fatal(e)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# User rules\nKeep these.\n") {
		t.Fatal("lost user instructions")
	}
	if e := installSecretsInstructions(path); e != nil {
		t.Fatal(e)
	}
	again, _ := os.ReadFile(path)
	if string(data) != string(again) {
		t.Fatal("not idempotent")
	}
	edited := strings.Replace(string(data), "Use the devkit-secrets skill", "My custom instruction", 1)
	os.WriteFile(path, []byte(edited), 0644)
	if e := installSecretsInstructions(path); e == nil {
		t.Fatal("overwrote edited managed block")
	}
}

func TestAgentInstructionsUpgradePreservesProjectRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "AGENTS.md")
	oldBody := "Use the devkit-secrets skill for development credentials.\n"
	before := "# Project rules\nKeep these.\n\n<!-- devkit-secrets begin sha256:" + skillHash([]byte(oldBody)) + " -->\n" + oldBody + secretsInstructionEnd + "\nCustom trailing rules.\n"
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installSecretsInstructions(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), secretsInstructionBody) || !strings.HasPrefix(string(data), "# Project rules\nKeep these.\n") || !strings.HasSuffix(string(data), "\nCustom trailing rules.\n") {
		t.Fatal("upgrade did not preserve surrounding project rules")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("upgrade did not preserve permissions", err)
	}
}

func TestAgentDoctorChecksProjectContextAndGuidance(t *testing.T) {
	secretFixture(t)
	repo := newGitRepo(t)
	missing := agentProjectChecks(repo.root)
	failures := 0
	for _, c := range missing {
		if c.Status != "ok" {
			failures++
		}
	}
	if failures == 0 {
		t.Fatal("missing project setup went unreported")
	}
	if _, e := executeSecret(context.Background(), secretRequest{Operation: "register", Root: repo.root}); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if e := installProjectAgentInstructions(filepath.Join(repo.root, name)); e != nil {
			t.Fatal(e)
		}
	}
	for _, c := range agentProjectChecks(repo.root) {
		if c.Status != "ok" {
			t.Fatal(c.Name, c.Detail)
		}
	}
	path := filepath.Join(repo.root, "AGENTS.md")
	data, _ := os.ReadFile(path)
	for _, name := range []string{"devkit-previews", "devkit-troubleshooting"} {
		start := strings.Index(string(data), "<!-- "+name+" begin")
		endMarker := "<!-- " + name + " end -->"
		end := strings.Index(string(data), endMarker) + len(endMarker)
		if start < 0 || end < start {
			t.Fatal("invalid block fixture")
		}
		os.WriteFile(path, append(append([]byte{}, data[:start]...), data[end:]...), 0644)
		missing := false
		for _, c := range agentProjectChecks(repo.root) {
			if c.Name == "AGENTS.md" && c.Status != "ok" {
				missing = true
			}
		}
		if !missing {
			t.Fatal("doctor missed absent workflow block", name)
		}
	}
}

func TestHostSkillCatalogUpgrade(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	found := false
	for _, skill := range bundledAgentSkills() {
		if skill.name == "devkit-host" {
			found = true
			continue
		}
		for _, agent := range []string{".agents", ".claude"} {
			if err := installAgentSkill(filepath.Join(home, agent, "skills", skill.name), skill.version, skill.content); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !found || len(bundledAgentSkills()) != 6 {
		t.Fatal("missing sixth host skill")
	}
	before, err := managedAgentSkills("status")
	if err != nil || before["codex"] != "missing" || before["claude"] != "missing" {
		t.Fatal(before, err)
	}
	if _, err := managedAgentSkills("install"); err != nil {
		t.Fatal(err)
	}
	after, err := managedAgentSkills("status")
	if err != nil || after["codex"] != "current" || after["claude"] != "current" {
		t.Fatal(after, err)
	}
}
func TestHostSkillSelectedAgentAndEdits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := managedAgentSkillsFor("install", "codex"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".agents", "skills", "devkit-host", "SKILL.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Fatal("unselected client changed")
	}
	edited := append(b, []byte("\nPreserve my host instructions.\n")...)
	if err := os.WriteFile(path, edited, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := managedAgentSkillsFor("repair", "codex"); err == nil {
		t.Fatal("edited asset overwritten")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(edited) {
		t.Fatal("host edits lost")
	}
}
func TestHostSkillTemplatesAndDoctor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := newGitRepo(t)
	if _, err := agentsSkillsCLI([]string{"skills", "install", "--project", repo.root}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(repo.root, "AGENTS.md"))
	if err != nil || !strings.Contains(string(b), "<!-- devkit-host begin") {
		t.Fatal("missing host block", err)
	}
	if err := os.WriteFile(filepath.Join(repo.root, "AGENTS.md"), append(b, []byte("\nUser deployment policy.\n")...), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(repo.root, "AGENTS.md"), 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := agentsSkillsCLI([]string{"skills", "repair", "--project", repo.root}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(repo.root, "AGENTS.md"))
	info, _ := os.Stat(filepath.Join(repo.root, "AGENTS.md"))
	if !strings.Contains(string(after), "User deployment policy.") || info.Mode().Perm() != 0640 {
		t.Fatal("guidance/mode changed")
	}
	checks := agentProjectChecks(repo.root)
	for _, c := range checks {
		if (c.Name == "AGENTS.md" || c.Name == "CLAUDE.md") && c.Status != "ok" {
			t.Fatal(c)
		}
	}
}

func TestAntigravitySkillSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := newGitRepo(t)
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if err := os.Remove(filepath.Join(repo.root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if code, err := agentsSkillsCLI([]string{"skills", "install", "--agent", "antigravity", "--project", repo.root}); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	for _, path := range []string{filepath.Join(home, ".agents"), filepath.Join(home, ".claude"), filepath.Join(repo.root, "CLAUDE.md")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("unexpected installation", path, err)
		}
	}
	guidance, err := os.ReadFile(filepath.Join(repo.root, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, skill := range bundledAgentSkills() {
		dir := filepath.Join(home, ".gemini", "config", "skills", skill.name)
		if agentSkillStatus(dir, skill.version, skill.content) != "current" || !strings.Contains(string(guidance), skill.instructions) {
			t.Fatal(skill.name)
		}
	}
	legacy, err := managedAgentSkillsFor("install", "both")
	if err != nil || len(legacy) != 2 || legacy["codex"] != "current" || legacy["claude"] != "current" {
		t.Fatal(legacy, err)
	}
	path := filepath.Join(home, ".gemini/config/skills/devkit-projects/SKILL.md")
	if err := os.WriteFile(path, []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := managedAgentSkills("repair"); err == nil {
		t.Fatal("expected protection for edited Antigravity skill")
	}
	status, err := managedAgentSkills("status")
	if err != nil || status["antigravity"] != "edited" {
		t.Fatal(status, err)
	}
}

func TestCleanupWorkflowDistributed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := managedAgentSkills("install"); err != nil {
		t.Fatal(err)
	}
	for _, client := range skillClients {
		for skill, required := range map[string][]string{
			"devkit-projects": {"outside", "projects_dir", "git worktree list --porcelain", "devkit project cleanup --branch", "--all", "--confirm", "--vms", "--external", "--previews", "pending"},
			"devkit-previews": {"devkit project cleanup", "devkit-projects", "projects_dir"},
			"devkit-vms":      {"devkit project cleanup", "--vms", "--purge"},
			"devkit-secrets":  {"devkit project cleanup", "devkit secrets cleanup retire", "--confirm"},
		} {
			content, err := os.ReadFile(filepath.Join(home, client.folder, "skills", skill, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range required {
				if !strings.Contains(string(content), text) {
					t.Errorf("%s %s misses %q", client.name, skill, text)
				}
			}
		}
	}
	for _, text := range []string{"projects_dir", "devkit project cleanup", "devkit-vms", "devkit-secrets"} {
		if !strings.Contains(projectsInstructionBody, text) {
			t.Errorf("missing project instruction %q", text)
		}
	}
}

func TestVMOverlayHelperDistribution(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := managedAgentSkills("install"); err != nil {
		t.Fatal(err)
	}
	for _, client := range skillClients {
		path := filepath.Join(home, client.folder, "skills", "devkit-vms", "create-overlay.py")
		original, err := readPrivate(path, 128<<10)
		if err != nil || len(original) == 0 {
			t.Fatalf("%s needs the offline creator: %v", client.name, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		status, err := managedAgentSkillsFor("status", client.name)
		if err != nil || status[client.name] != "missing" {
			t.Fatal(status, err)
		}
		if _, err := managedAgentSkillsFor("repair", client.name); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != string(original) {
			t.Fatal("repair did not restore the helper", err)
		}
		if err := os.WriteFile(path, []byte("custom"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := managedAgentSkillsFor("repair", client.name); err == nil {
			t.Fatal("edited creator overwritten")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "custom" {
			t.Fatal("custom creator lost", err)
		}
	}
}

func TestVMOverlayPreflight(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "devkit-vms")
	manifest := filepath.Join(dir, ".devkit-overlay.json")
	if err := os.MkdirAll(manifest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := installAgentSkill(dir, "5", []byte("guidance")); err == nil {
		t.Fatal("accepted a directory at the manifest path")
	}
	for _, name := range []string{"SKILL.md", "create-overlay.py"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("published %s before preflight: %v", name, err)
		}
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if err := installAgentSkill(dir, "5", []byte("guidance")); err != nil {
		t.Fatal(err)
	}
}

func TestVMOverlayInterruptedInstall(t *testing.T) {
	for _, mode := range []string{"new", "upgrade", "edited", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			dir := filepath.Join(home, ".agents/skills/devkit-vms")
			helper := filepath.Join(dir, "create-overlay.py")
			manifest := filepath.Join(dir, ".devkit-overlay.json")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "legacy" {
				// Earlier versions published the content before its first manifest.
				if err := writePrivate(helper, vmOverlayCreator); err != nil {
					t.Fatal(err)
				}
			} else {
				if mode == "upgrade" {
					old := []byte("old managed helper")
					m, _ := json.Marshal(secretsSkillManifest{"4", skillHash(old)})
					if err := writePrivate(helper, old); err != nil {
						t.Fatal(err)
					}
					if err := writePrivate(manifest, m); err != nil {
						t.Fatal(err)
					}
				}
				publish := saveSkillPath
				writes := 0
				swap(t, &saveSkillPath, func(path string, before, after []byte) error {
					if path == helper || path == manifest {
						writes++
						if writes == 2 {
							return os.ErrPermission
						}
					}
					return publish(path, before, after)
				})
				if _, err := managedAgentSkillsFor("install", "codex"); err != os.ErrPermission {
					t.Fatalf("expected interruption, got %v", err)
				}
				if mode != "upgrade" {
					if _, err := os.Lstat(helper); !os.IsNotExist(err) {
						t.Fatalf("unmanaged helper published: %v", err)
					}
				}
			}
			if mode == "edited" {
				if err := writePrivate(helper, []byte("custom")); err != nil {
					t.Fatal(err)
				}
				if _, err := managedAgentSkillsFor("repair", "codex"); err == nil {
					t.Fatal("repair accepted custom helper")
				}
				if b, err := os.ReadFile(helper); err != nil || string(b) != "custom" {
					t.Fatal("custom helper lost", err)
				}
				return
			}
			got, err := managedAgentSkillsFor("repair", "codex")
			if err != nil || got["codex"] != "current" {
				t.Fatal(got, err)
			}
			if b, err := readPrivate(helper, 128<<10); err != nil || string(b) != string(vmOverlayCreator) {
				t.Fatal("wrong helper after repair", err)
			}
		})
	}
}

func TestVMOverlayPreservesUnmanagedAndConcurrentEdits(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "devkit-vms")
	helper := filepath.Join(dir, "create-overlay.py")
	if err := writePrivate(helper, []byte("custom")); err != nil {
		t.Fatal(err)
	}
	if err := installAgentSkill(dir, "5", []byte("guidance")); err == nil {
		t.Fatal("adopted unmanaged helper")
	}
	for _, before := range [][]byte{nil, []byte("previous")} {
		if err := saveSkillPath(helper, before, vmOverlayCreator); err == nil {
			t.Fatal("overwrote a competing writer")
		}
	}
	if b, err := os.ReadFile(helper); err != nil || string(b) != "custom" {
		t.Fatal("custom helper lost", err)
	}
}
