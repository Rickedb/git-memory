package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Automatic sync is a personal choice, like the scope: it decides when memory leaves this machine, so it lives under
// .git, in this checkout's own data folder, and is never committed. The hooks only start `git-memory sync --auto`
// (detached, so the agent never waits for the network); the rest is in command.Sync.

// AutoSync is what this checkout does about syncing by itself.
type AutoSync struct {
	Mode    string `json:"mode"`    // pull (fetch and merge the team's work in; the default) | push (and share yours) | off
	Minutes int    `json:"minutes"` // at most one sync this often
	Resolve bool   `json:"resolve"` // when a merge conflicts, start an agent to settle it
}

// DefaultAutoSyncMinutes is how often an automatic sync may run when nothing says otherwise.
const DefaultAutoSyncMinutes = 15

const (
	autoSyncFile = "autosync.json"
	autoStamp    = "autosync.stamp"
	autoState    = "sync-conflicts.json"
)

// ReadAutoSync is the choice made on this checkout: pull until one is made. Pulling only brings the team's work in; nothing
// leaves the machine unless the user chooses push.
func ReadAutoSync(data string) AutoSync {
	o := ReadJSON(filepath.Join(data, autoSyncFile))
	a := AutoSync{Mode: "pull", Minutes: DefaultAutoSyncMinutes}
	if m, _ := o["mode"].(string); m == "off" || m == "pull" || m == "push" {
		a.Mode = m
	}
	if n, ok := o["minutes"].(float64); ok && n >= 1 {
		a.Minutes = int(n)
	}
	a.Resolve, _ = o["resolve"].(bool)
	return a
}

// WriteAutoSync records the choice.
func WriteAutoSync(data string, a AutoSync) {
	WriteJSON(filepath.Join(data, autoSyncFile), map[string]any{"mode": a.Mode, "minutes": a.Minutes, "resolve": a.Resolve})
}

// AutoSyncDue is true when no automatic sync was started in the last `minutes`.
func AutoSyncDue(data string, minutes int) bool {
	text, ok := ReadFileTry(filepath.Join(data, autoStamp))
	if !ok {
		return true
	}
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	return err != nil || time.Now().Unix()-n >= int64(minutes)*60
}

// AutoSyncClaim marks an automatic sync as started now, so that the hooks of the next minutes do not start another.
func AutoSyncClaim(data string) {
	MkdirAll(data)
	WriteFile(filepath.Join(data, autoStamp), strconv.FormatInt(time.Now().Unix(), 10))
}

// SyncState is what an automatic sync that stopped on conflicts leaves behind, for the next briefing to say.
type SyncState struct {
	At       string   `json:"at"`
	Upstream string   `json:"upstream"`
	Files    []string `json:"files"`
	Resolver string   `json:"resolver,omitempty"` // when an agent was started to settle them
}

// ReadSyncState is the conflicts the last automatic sync stopped on; ok is false when there are none.
func ReadSyncState(data string) (s SyncState, ok bool) {
	o := ReadJSON(filepath.Join(data, autoState))
	if len(o) == 0 {
		return s, false
	}
	s.At, _ = o["at"].(string)
	s.Upstream, _ = o["upstream"].(string)
	s.Resolver, _ = o["resolver"].(string)
	if l, _ := o["files"].([]any); l != nil {
		for _, f := range l {
			if t, _ := f.(string); t != "" {
				s.Files = append(s.Files, t)
			}
		}
	}
	return s, len(s.Files) > 0
}

func WriteSyncState(data string, s SyncState) { WriteJSON(filepath.Join(data, autoState), s) }

// ClearSyncState forgets the conflicts: they were settled (or the sync went through).
func ClearSyncState(data string) { _ = os.Remove(filepath.Join(data, autoState)) }

// LogError appends a line to the checkout's error log (what `doctor` reports as hook errors).
func LogError(data string, err error) {
	_ = CatchAll(func() {
		MkdirAll(data)
		f, ferr := os.OpenFile(filepath.Join(data, "errors.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		Check(ferr)
		defer f.Close()
		_, werr := f.WriteString(Iso(time.Now()) + " " + err.Error() + "\n")
		Check(werr)
	})
}

// SpawnDetached starts a program that outlives this one and has no terminal, input or output: the hooks use it so
// that an agent never waits for the network. dir is where it runs and env is added to this process's own.
func SpawnDetached(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
