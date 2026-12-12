package main

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestPreviewLifecycleFlags(t *testing.T) {
	t.Run("invalid arguments and help never discover a target", func(t *testing.T) {
		swap(t, &repository, func() (string, string, error) {
			t.Error("unexpected repository discovery")
			return "", "", fail("no target")
		})
		for _, args := range [][]string{{"destroy", "--yes"}, {"destroy", "-f"}, {"stop", "--bogus"}, {"start", "--yes"}, {"destroy", "demo", "--yes"}, {"destroy", "demo", "other"}, {"destroy", ""}} {
			code, err := dispatch(args)
			var usage usageError
			if code != 2 || !errors.As(err, &usage) || (args[0] == "destroy" && !strings.Contains(string(usage), "devkit destroy [preview]")) {
				t.Errorf("%v returned %d, %q", args, code, string(usage))
			}
		}
		for _, cmd := range []string{"destroy", "stop", "start"} {
			_, err := dispatch([]string{cmd, "--help"})
			var help helpRequested
			if !errors.As(err, &help) {
				t.Errorf("%s help: %v", cmd, err)
			}
		}
	})
	t.Run("explicit and current preview", func(t *testing.T) {
		repo := newGitRepo(t)
		t.Chdir(repo.root)
		saveReportModel(t, repo, "demo-main", reportContainer(repo, "demo-main").Config.Labels)
		var selected string
		halt := fail("stop before mutation")
		swap(t, &assertOwner, func(name, common string) error {
			if common != repo.common {
				t.Error("unexpected repository")
			}
			selected = name
			return halt
		})
		for _, tc := range []struct {
			args []string
			want string
		}{{[]string{"destroy", "demo-other"}, "demo-other"}, {[]string{"destroy"}, "demo-main"}} {
			selected = ""
			_, err := dispatch(tc.args)
			if err != halt || selected != tc.want {
				t.Errorf("%v selected %q: %v", tc.args, selected, err)
			}
		}
	})
}

func TestPreviewLifecycleOtherSelectors(t *testing.T) {
	swap(t, &stdout, io.Discard)
	t.Run("container", func(t *testing.T) {
		c := stopContainerFixture(t)
		c.State.Running = false
		c.State.Status = "exited"
		if code, err := dispatch([]string{"stop", "--container", c.ID}); code != 0 || err != nil {
			t.Fatal(code, err)
		}
	})
	t.Run("VM", func(t *testing.T) {
		root := controlFixture(t)
		t.Chdir(root)
		swap(t, &dockerContainers, withContainers())
		if code, err := dispatch([]string{"stop", "--vm", "worker"}); code != 0 || err != nil {
			t.Fatal(code, err)
		}
	})
	t.Run("GC", func(t *testing.T) {
		repo := newGitRepo(t)
		t.Chdir(repo.root)
		swap(t, &dockerContainers, withContainers())
		if code, err := dispatch([]string{"gc", "--yes"}); code != 0 || err != nil {
			t.Fatal(code, err)
		}
	})
}
