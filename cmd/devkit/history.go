package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"
)

// The history is an append-only log of what devkit changed on this host: previews started, stopped
// and destroyed, shares created, extended, ended and expired, and commands that failed. Every devkit
// process appends one JSON line per event; the dashboard and devkit history read it back. It is the
// event record outside Docker labels; losing it loses nothing but the past.

type event struct {
	Time     time.Time `json:"time"`
	Action   string    `json:"action"`
	Preview  string    `json:"preview,omitempty"`
	Worktree string    `json:"worktree,omitempty"`
	Detail   string    `json:"detail,omitempty"`
	By       string    `json:"by"`
	OK       bool      `json:"ok"`
}

// historyLimit is the size at which the log moves to history.jsonl.1, replacing the older one.
const historyLimit = 1 << 20

func stateDir() string {
	if dir := os.Getenv("DEVKIT_STATE_DIR"); dir != "" {
		return dir
	}
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "devkit")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "devkit")
}

func historyPath() string { return filepath.Join(stateDir(), "history.jsonl") }

// actor says who caused an event: "dashboard" for actions the page runs (it sets DEVKIT_BY),
// "auto" for the dashboard's own background work such as expiring shares, and "cli" otherwise.
var actor = func() string {
	if by := os.Getenv("DEVKIT_BY"); by != "" {
		return by
	}
	return "cli"
}()

// record appends an event. A history that cannot be written never fails the command itself.
func record(e event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Time = e.Time.UTC().Truncate(time.Second)
	if e.By == "" {
		e.By = actor
	}
	if err := appendEvent(e); err != nil {
		fmt.Fprintf(os.Stderr, "devkit: history: %v\n", err)
	}
}

func appendEvent(e event) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(stateDir(), 0o700); err != nil {
		return err
	}
	path := historyPath()
	if info, err := os.Stat(path); err == nil && info.Size() > historyLimit {
		// Rename is atomic; a process still holding the old file finishes its line there.
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	// One write per line keeps concurrent appends from interleaving.
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// happened records something devkit did.
func happened(action, preview, detail string) {
	record(event{Action: action, Preview: preview, Detail: detail, OK: true})
}

// noted records a failed command and passes its error on.
func noted(action, preview string, err error) error {
	if err != nil {
		failed(action, preview, err)
	}
	return err
}

var (
	historyContainer = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,254}$`)
	historyVM        = regexp.MustCompile(`^[\pL\pN._][\pL\pN\pM._ +()'-]{0,254}$`)
)

func historyCheckout(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && strings.IndexFunc(path, unicode.IsControl) < 0
}

// Failed commands can carry unchecked arguments in both Action and Preview.
// Use the same allowlist before writing a failure and when projecting old logs.
// Target historically occupies Preview even for non-preview actions.
func historyMetadata(e event) event {
	e.Detail = ""
	switch e.By {
	case "cli", "dashboard", "auto":
	default:
		e.By = "other"
	}
	if !historyCheckout(e.Worktree) {
		e.Worktree = ""
	}
	target := e.Preview
	valid := false
	switch e.Action {
	case "live", "review", "start", "stop", "destroy", "publish", "rebuild", "share", "extend", "expire", "unshare":
		valid = previewID.MatchString(target)
	case "document-save":
		valid = validDocumentPath(target, true) && strings.IndexFunc(target, unicode.IsControl) < 0
	case "git credentials bind", "git credentials unbind":
		valid = historyCheckout(target)
	case "project-create", "github-create", "github-push":
		valid = projectSlug.MatchString(target)
	case "container-start", "container-stop":
		valid = historyContainer.MatchString(target)
	case "vm-start", "vm-stop", "vm-restart", "vm-cleanup", "vm-purge":
		valid = len(target) <= 255 && strings.TrimSpace(target) == target && historyVM.MatchString(target)
	case "agents skills install", "agents skills repair", "agents-install", "agents-repair":
		valid = validSkillSelection(target)
	case "integration configure", "integration rotate-token":
		valid = vaultSegment.MatchString(target)
	case "vault backup", "vault restore":
		valid = restoreIDPattern.MatchString(target)
	case "vault restore rollback":
		valid = restoreOperationPattern.MatchString(target)
	case "vault update":
		valid = pinnedVaultImage.MatchString(target)
	case "vault migrate":
		valid = target == "dns" || target == "session" || target == "share"
	case "gc", "prune", "sweep", "unshare --expired", "setup", "dns", "proxy up", "proxy dns restore", "pair", "git-fetch", "git-sync", "git-push":
		// No target argument.
	default:
		e.Action = "other"
	}
	if !valid {
		e.Preview = ""
	}
	return e
}

// A userError can interpolate untrusted data. Keep only approved messages,
// never the surrounding text of a wrapped error.
func failureSummary(preview string, err error) string {
	var command *commandError
	if errors.As(err, &command) {
		return command.Error()
	}
	var message userError
	if errors.As(err, &message) {
		switch message {
		case "No saved preview configuration in this repository.",
			"Use an exact preview ID.",
			"Owning repository is unavailable.",
			"Cleanup selection is unavailable.",
			"Cleanup stopped after a failure; inspect per-target outcomes.",
			"Share cleanup failed; external resources may remain.":
			return message.Error()
		}
		if previewID.MatchString(preview) {
			switch message.Error() {
			case "Preview " + preview + " is gone.", "Preview " + preview + " is not running; start it first.":
				return message.Error()
			}
		}
	}
	return "Operation failed."
}

// failed records a command that ended with an error.
func failed(action, preview string, err error) {
	worktree := ""
	if preview == "" {
		worktree, _ = os.Getwd()
	}
	e := historyMetadata(event{Action: action, Preview: preview, Worktree: worktree, By: actor})
	e.Detail = failureSummary(e.Preview, err)
	record(e)
}

// readHistory returns the most recent events, newest first, optionally only those of one preview.
func readHistory(preview string, limit int) ([]event, error) {
	var events []event
	for _, path := range []string{historyPath(), historyPath() + ".1"} {
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		err = readHistoryTail(f, func(line []byte) bool {
			var e event
			if len(line) > 0 && json.Unmarshal(line, &e) == nil && (preview == "" || e.Preview == preview) {
				events = append(events, e)
			}
			return limit > 0 && len(events) >= limit
		})
		f.Close()
		if err != nil {
			return nil, err
		}
		if limit > 0 && len(events) >= limit {
			break
		}
	}
	return events, nil
}

// Scan backwards so a dashboard refresh usually reads just one block. Carry
// the partial first line into the preceding block, including across long lines.
func readHistoryTail(f *os.File, visit func([]byte) bool) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	const block = 64 << 10
	buf := make([]byte, block)
	var partial []byte
	for end := info.Size(); end > 0; {
		n := min(int64(block), end)
		end -= n
		if _, err := f.ReadAt(buf[:n], end); err != nil {
			return err
		}
		lines := append(buf[:n], partial...)
		for {
			i := bytes.LastIndexByte(lines, '\n')
			if len(lines)-i-1 >= historyLimit {
				return fail("History event exceeds the size limit.")
			}
			if i < 0 && end > 0 {
				partial = append(partial[:0], lines...)
				break
			}
			if visit(lines[i+1:]) || i < 0 {
				return nil
			}
			lines = lines[:i]
		}
	}
	return nil
}

func shortHome(path string) string {
	home, _ := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(path, home+"/"); ok && home != "" {
		return "~/" + rest
	}
	return path
}

// showHistory is devkit history: recent events, oldest first so the newest ends up next to the prompt.
func showHistory(preview string, limit int) error {
	if preview != "" && !previewID.MatchString(preview) {
		return fail("Use an exact preview ID from devkit ls.")
	}
	events, err := readHistory(preview, limit)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		fmt.Fprintln(stdout, "No history yet.")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TIME\tBY\tACTION\tPREVIEW\tDETAIL")
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		action := e.Action
		if !e.OK {
			action += " (failed)"
		}
		target := e.Preview
		if target == "" {
			target = shortHome(e.Worktree)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", e.Time.Local().Format("2006-01-02 15:04"), e.By, action,
			target, strings.ReplaceAll(e.Detail, "\n", " "))
	}
	return w.Flush()
}
