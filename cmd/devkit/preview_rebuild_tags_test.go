package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRebuildServiceTags(t *testing.T) {
	prefix := strings.Repeat("x", 80)
	names := []string{"api-v2", "api_v2", "API-v2", prefix + "-1", prefix + "-2"}
	for _, equal := range []bool{false, true} {
		t.Run(map[bool]string{true: "identical content", false: "different images"}[equal], func(t *testing.T) {
			t.Setenv("DEVKIT_STATE_DIR", t.TempDir())
			common := t.TempDir()
			preview := strings.Repeat("p", 63)
			path := filepath.Join(runDir(common, preview), "compose.json")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			services := map[string]any{}
			want := map[string]string{}
			for _, name := range names {
				services[name] = map[string]any{"build": map[string]any{"context": "."}}
				want[name] = "sha256:" + digest(name)
				if equal {
					want[name] = "sha256:" + strings.Repeat("a", 64)
				}
			}
			model := map[string]any{"services": services}
			if err := writeCompose(path, model); err != nil {
				t.Fatal(err)
			}
			op := rebuildOperation{Preview: preview, Common: common, Old: model, Model: model, Stopped: true}
			swap(t, &revalidateRebuild, func(candidate rebuildOperation, recovery bool) error {
				if candidate.Built && !recovery {
					return fail("interrupted before publication")
				}
				return nil
			})
			ids := map[string]string{}
			swap(t, &rebuildCompose, func(_ rebuildOperation, staged string, args ...string) error {
				if args[0] != "build" || len(ids) != 0 {
					t.Fatalf("unexpected start or repeat build: %v", args)
				}
				candidate, err := readCompose(staged)
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range names {
					ref := str(object(object(candidate, "services"), name), "image")
					_, tag, ok := strings.Cut(ref, ":")
					if !ok || len(tag) == 0 || len(tag) > 128 || ids[ref] != "" {
						t.Fatalf("invalid or duplicate tag for %s: %q", name, ref)
					}
					ids[ref] = want[name]
				}
				return nil
			})
			inspected := map[string]bool{}
			swap(t, &rebuildImageID, func(ref string) (string, error) {
				if ids[ref] == "" || inspected[ref] {
					t.Fatalf("missing or repeated image lookup: %q", ref)
				}
				inspected[ref] = true
				return ids[ref], nil
			})
			if err := applyRebuild(&op, false); err == nil || !op.Built || len(inspected) != len(names) {
				t.Fatalf("expected interruption after resolving each tag: %v", err)
			}
			recorded, err := loadRebuildOperation(preview)
			if err != nil || recorded == nil || !recorded.Built {
				t.Fatal("missing recovery evidence", err)
			}
			if err := applyRebuild(recorded, true); err != nil {
				t.Fatal(err)
			}
			published, err := readCompose(path)
			if err != nil {
				t.Fatal(err)
			}
			for name, id := range want {
				if got := str(object(object(published, "services"), name), "image"); got != id {
					t.Errorf("service %s pinned %s, expected %s", name, got, id)
				}
			}
		})
	}
}
