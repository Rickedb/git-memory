package command

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

// resolverQuietMinutes is how long after starting an agent to settle conflicts no other one is started.
const resolverQuietMinutes = 30

// syncAuto is `git-memory sync --auto`: the run the agents' hooks start, detached, when automatic sync is on (see
// `git-memory agent autosync`). Nobody is there to ask, so it only does what is safe: it fetches, merges and pushes
// when that goes through; when the merge conflicts it takes the merge back (the branch is as it was), remembers which
// files conflicted for the next briefing to say, and, when asked to, starts an agent to settle them. Anything that
// goes wrong is written to the error log, never to the agent. It always exits 0.
func syncAuto() int {
	cwd, _ := os.Getwd()
	var data string
	if err := core.Catch(func() {
		base := core.Locate(cwd)
		data = base.Data
		mem := core.MemoryDirFor(base.Root)
		cfg := core.ReadAutoSync(base.Data)
		remote := ""
		if core.IsMemoryRepo(mem) {
			remote = core.RemoteName(mem)
		}
		if cfg.Mode == "off" || remote == "" || core.MergeInProgress(mem) { // or a person is settling a merge
			return
		}
		if st, _ := core.GitTry(mem, "status", "--porcelain", "--untracked-files=all"); st != "" { // pages not committed: not ours to commit
			return
		}
		nonInteractive(mem)
		code := syncFresh(mem, remote, cfg.Mode == "pull")
		if code == 0 {
			core.ClearSyncState(base.Data)
			return
		}
		if code != 2 {
			return
		}
		files := core.Conflicts(mem)
		var names []string
		for _, f := range files {
			names = append(names, f.Path)
		}
		core.Git(mem, "merge", "--abort")
		state := core.SyncState{At: core.Iso(time.Now()), Upstream: remote + "/" + core.DefaultBranch(mem), Files: names}
		if prev, ok := core.ReadSyncState(base.Data); ok && recent(prev.Resolver, resolverQuietMinutes) {
			state.Resolver = prev.Resolver // an agent is already on it
		} else if cfg.Resolve {
			state.Resolver = startResolver(base, mem, cfg, names)
		}
		core.WriteSyncState(base.Data, state)
	}); err != nil && data != "" {
		core.LogError(data, fmt.Errorf("auto sync: %v", err))
	}
	return 0
}

// recent is true for an ISO time (or a note that starts with one) less than minutes ago.
func recent(stamp string, minutes int) bool {
	if len(stamp) < 20 {
		return false
	}
	t, err := time.Parse(time.RFC3339, stamp[:strings.IndexAny(stamp+" ", " ")])
	return err == nil && time.Since(t) < time.Duration(minutes)*time.Minute
}

// nonInteractive keeps git from waiting for a person that is not there: no credential prompt, no ssh question, and a
// connection that gives up.
func nonInteractive(mem string) {
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	os.Setenv("GIT_HTTP_LOW_SPEED_LIMIT", "1000")
	os.Setenv("GIT_HTTP_LOW_SPEED_TIME", "30")
	if os.Getenv("GIT_SSH_COMMAND") == "" {
		if v, ok := core.GitTry(mem, "config", "core.sshCommand"); !ok || v == "" {
			os.Setenv("GIT_SSH_COMMAND", "ssh -o BatchMode=yes -o ConnectTimeout=15")
		}
	}
}

// startResolver starts Claude Code, headless, to settle the conflicts with the memory-sync skill. It returns what to
// write in the state: when it started, or why it did not. The agent runs with GIT_MEMORY_UNATTENDED, so its own hooks do
// nothing (no session page, no sync of its own), may only run the project's CLI and edit files, and has nobody to ask:
// where it is in doubt it gives the merge up and leaves it for a person.
func startResolver(base core.BaseLoc, mem string, cfg core.AutoSync, files []string) string {
	claude, err := exec.LookPath("claude")
	if err != nil {
		return "not started: claude was not found on PATH"
	}
	cli := "./" + core.Slash(mustRel(base.Root, filepath.Join(base.Data, core.WrapperName())))
	noPush := ""
	if cfg.Mode == "pull" {
		noPush = " This checkout only pulls: use `sync --no-push` and `sync --continue --no-push`; never push."
	}
	prompt := "A git-memory sync stopped on conflicts in: " + strings.Join(files, ", ") + ". Run the /memory-sync skill (its instructions are in " +
		".claude/skills/memory-sync/SKILL.md: read that file if the command is not available), unattended. Nobody is here to answer questions: " +
		"settle only the conflicts whose resolution is clear, and if you are in any doubt about a file run `" + cli + " sync --abort` and stop, " +
		"changing nothing else." + noPush
	tools := "Bash(" + cli + " *),Read,Edit,Write"
	if err := core.SpawnDetached(base.Root, []string{"GIT_MEMORY_UNATTENDED=1"}, claude, "-p", prompt, "--permission-mode", "acceptEdits", "--allowedTools", tools); err != nil {
		return "not started: " + err.Error()
	}
	return core.Iso(time.Now()) + " started"
}
