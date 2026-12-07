package command

import (
	"fmt"
	"os"
	"strconv"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

const autosyncUsage = `usage: git-memory agent autosync [off|pull|push] [--minutes <n>] [--resolve|--no-resolve]

Makes the agents' hooks sync the memory by themselves, in the background, so the agent never waits for the network:
  pull   the default. At the start of a session and after each turn (at most every --minutes, 15 by default) fetch the
         remote and merge the team's work into your branch. Nothing leaves your machine.
  push   the same, and push your branch to the default branch too: what you saved reaches the team.
  off    nothing is synced by itself; git-memory sync does it when you ask. While it is off, a turn that changed the
         memory (a git-memory command that writes, an edit of a page; session pages do not count) ends with a reminder
         that it is not shared (Claude Code), when there is a remote to sync with.
When a merge conflicts, the sync takes it back (your branch is as it was), and the next briefing tells the agent which
files conflicted so it can offer /memory-sync. With --resolve it also starts Claude Code, headless, to settle them with
the memory-sync skill: it settles only what is clear and, where it is in doubt, gives the merge up for a person. That
uses your Claude Code account (tokens), so it is off until you ask. A checkout with no remote syncs nothing.
Without arguments it shows what is set. The choice is local to this checkout (under .git, never committed): it decides
when memory leaves this machine, which is yours to decide.`

// AgentAutosync is `git-memory agent autosync`: it shows or sets what this checkout syncs by itself.
func AgentAutosync(flags core.Flags, pos []string) {
	if len(pos) > 1 {
		core.Fail("%s", autosyncUsage)
	}
	cwd, _ := os.Getwd()
	base := core.Locate(cwd)
	cur := core.ReadAutoSync(base.Data)
	changed := false
	if len(pos) == 1 {
		if pos[0] != "off" && pos[0] != "pull" && pos[0] != "push" {
			core.Fail("%s", autosyncUsage)
		}
		cur.Mode, changed = pos[0], true
	}
	if flags.Has("minutes") {
		n, err := strconv.Atoi(flags.Str("minutes"))
		if err != nil || n < 1 || n > 1440 {
			core.Fail("--minutes needs a whole number from 1 to 1440")
		}
		cur.Minutes, changed = n, true
	}
	if flags.Has("resolve") && flags.Has("no-resolve") {
		core.Fail("--resolve and --no-resolve together: choose one")
	}
	if flags.Has("resolve") {
		cur.Resolve, changed = true, true
	}
	if flags.Has("no-resolve") {
		cur.Resolve, changed = false, true
	}
	if changed {
		core.WriteAutoSync(base.Data, cur)
	}
	out(describeAutosync(cur))
	if changed && cur.Mode != "off" {
		if mem := core.MemoryDirFor(base.Root); !core.IsMemoryRepo(mem) || core.RemoteName(mem) == "" {
			out("note: the memory repository has no remote yet, so nothing is synced until you add one: git-memory remote add origin <url>")
		}
	}
	if st, ok := core.ReadSyncState(base.Data); ok {
		out(fmt.Sprintf("the last automatic sync stopped on conflicts in %d file(s): /memory-sync settles them", len(st.Files)))
	}
}

// describeAutosync is one line saying what a setting does.
func describeAutosync(a core.AutoSync) string {
	switch a.Mode {
	case "pull":
		return fmt.Sprintf("autosync: pull every %d min (fetch and merge the team's work; nothing is pushed)%s", a.Minutes, resolveNote(a))
	case "push":
		return fmt.Sprintf("autosync: push every %d min (fetch, merge, and push your branch to the default branch)%s", a.Minutes, resolveNote(a))
	}
	return "autosync: off (git-memory sync shares memory when you ask; a turn that changes the memory ends with a reminder)"
}

func resolveNote(a core.AutoSync) string {
	if a.Resolve {
		return "; conflicts start a headless Claude Code to settle them"
	}
	return "; conflicts are left for /memory-sync"
}
