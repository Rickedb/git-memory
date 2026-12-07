package gm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// a project with a memory repository wired to a bare remote, on the branch of a user called name
func (e *env) syncedProject(name, user, remote string) string {
	e.t.Helper()
	dir := e.newRepo(name)
	e.git(e.home, "config", "user.name", user)
	e.gm(dir, "remote", "add", "origin", remote)
	e.agentInit(dir, "claude")
	return dir
}

func TestAutosyncPullsByDefaultAndIsLocalToTheCheckout(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newRepo("auto1")
	e.agentInit(dir, "claude")

	e.has(e.gm(dir, "agent", "autosync"), "autosync: pull every 15 min", "pull is the default")
	rows, _ := e.doctor(dir)
	e.has(rows["Auto sync"], "pull every 15 min")

	out := e.gm(dir, "agent", "autosync", "push", "--minutes", "5", "--resolve")
	e.has(out, "autosync: push every 5 min")
	e.has(out, "start a headless Claude Code")
	e.has(out, "no remote yet", "a setting with nothing to sync with says so")
	e.has(e.gm(dir, "agent", "autosync"), "push every 5 min", "the choice is remembered")
	e.has(e.gm(dir, "agent", "autosync", "pull", "--no-resolve"), "pull every 5 min")
	e.has(e.gm(dir, "agent", "autosync", "pull"), "conflicts are left for /memory-sync")
	e.ok(e.exists(filepath.Join(dir, ".git", "git-memory", "autosync.json")), "the choice is under .git")
	e.eq(strings.TrimSpace(e.gm(dir, "status", "--porcelain")), "", "nothing of it reaches the memory repository")
	e.has(e.gm(dir, "agent", "autosync", "off"), "autosync: off")
	rows, out2 := e.doctor(dir)
	e.has(rows["Auto sync"], "off: the team's memory is not pulled")
	e.has(out2, "! Auto sync")

	for _, args := range [][]string{{"sometimes"}, {"push", "--minutes", "0"}, {"push", "--resolve", "--no-resolve"}, {"push", "pull"}} {
		_, errOut, code := e.gmRaw(dir, append([]string{"agent", "autosync"}, args...)...)
		e.eq(code, 1, strings.Join(args, " "))
		e.ok(errOut != "", "no message for "+strings.Join(args, " "))
	}
}

func TestSyncAutoPushesOnlyWhenAskedAndSkipsWhatItCannotSettle(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	a := e.syncedProject("auto2", "Ann", remote)
	const page = "memories/note/a.md"

	// off: nothing happens, whatever is asked
	e.gm(a, "agent", "autosync", "off")
	e.commitPage(a, page, "# A\n\none\n")
	e.gm(a, "sync", "--auto")
	_, _, code := e.run(remote, "git", "rev-parse", "--verify", "-q", "main")
	e.ok(code != 0, "off still pushed")

	// pull: merges, never pushes
	e.gm(a, "agent", "autosync", "pull")
	e.gm(a, "sync", "--auto")
	_, _, code = e.run(remote, "git", "rev-parse", "--verify", "-q", "main")
	e.ok(code != 0, "pull pushed")

	// push: shares the branch
	e.gm(a, "agent", "autosync", "push")
	e.gm(a, "sync", "--auto")
	e.has(e.git(remote, "show", "main:"+page), "one")

	// pages not committed are not ours to commit: nothing happens, no error
	e.commitPage(a, page, "# A\n\ntwo\n")
	e.write(filepath.Join(e.home, "memories/note/draft.md"), "# draft\n")
	_, errOut, code := e.gmRaw(a, "sync", "--auto")
	e.eq(code, 0, errOut)
	e.has(e.git(remote, "show", "main:"+page), "one", "pushed with a dirty tree")
	e.ok(os.Remove(filepath.Join(e.home, "memories/note/draft.md")) == nil, "removing the draft")
	e.gm(a, "sync", "--auto")
	e.has(e.git(remote, "show", "main:"+page), "two")

	// no remote, a broken one: exit 0 and the error goes to the log, not to the agent
	e.gm(a, "remote", "set-url", "origin", filepath.Join(e.tmp, "nowhere"))
	e.commitPage(a, page, "# A\n\nthree\n")
	out, errOut, code := e.gmRaw(a, "sync", "--auto")
	e.eq(code, 0)
	e.eq(strings.TrimSpace(out+errOut), "", "an automatic sync is silent")
	e.has(e.read(filepath.Join(a, ".git", "git-memory", "errors.log")), "auto sync")
}

// a conflict is taken back, remembered for the briefing, and settled later by sync; an agent is started when asked, once
func TestSyncAutoTakesConflictsBackAndTellsTheNextSession(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	const page = "memories/decision/pnpm.md"
	body := func(rule string) string { return "---\nkind: decision\n---\n\n# Use pnpm\n\n" + rule + "\n" }
	a := e.syncedProject("auto3", "Ann", remote)
	aliceMem := e.home
	e.commitPage(a, page, body("Never npm."))
	e.gm(a, "sync")
	e.commitPage(a, page, body("Never npm or yarn."))
	e.withMachine(func() {
		b := e.newRepoNoMemory("bob3")
		e.gm(b, "clone", "-q", remote)
		e.home = filepath.Join(b, ".git-memory")
		e.git(e.home, "config", "user.name", "Bo")
		e.agentInit(b, "claude")
		e.commitPage(b, page, body("Never npm, ever."))
		e.gm(b, "sync")
	})
	e.home = aliceMem
	before := strings.TrimSpace(e.git(aliceMem, "rev-parse", "HEAD"))

	// a fake claude records how it was started
	bin := e.mkdir("fakebin")
	argLog := filepath.Join(e.tmp, "claude-args.txt")
	e.write(filepath.Join(bin, "claude"), "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argLog+"'\nprintf '%s' \"$GIT_MEMORY_UNATTENDED\" > '"+argLog+".env'\n")
	e.ok(os.Chmod(filepath.Join(bin, "claude"), 0o755) == nil, "chmod")
	e.extra = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}

	e.gm(a, "agent", "autosync", "pull")
	e.write(filepath.Join(a, ".git", "git-memory", "verify.stamp"), strconv.FormatInt(time.Now().Unix(), 10)) // about the sync: no upkeep check starts the fake agent too
	_, errOut, code := e.gmRaw(a, "sync", "--auto")
	e.eq(code, 0, errOut)
	e.ok(!e.exists(filepath.Join(aliceMem, ".git", "MERGE_HEAD")), "the merge was left half way")
	e.eq(strings.TrimSpace(e.git(aliceMem, "rev-parse", "HEAD")), before, "the branch moved")
	e.eq(e.status(a), "")
	rows, out := e.doctor(a)
	e.has(rows["Sync conflicts"], page)
	e.has(out, "! Sync conflicts")
	e.ok(!e.exists(argLog), "an agent was started without being asked")

	// the next session is told, in its briefing
	res := e.hook(a, "claude", "SessionStart", map[string]any{"session_id": "aaaaaaaa-1111-2222-3333-444444444444"})
	e.has(toJSON(res), "stopped on conflicts in "+page)
	e.has(toJSON(res), "/memory-sync")

	// asked to, an agent is started, headless, with only the CLI and file edits, and not twice
	e.gm(a, "agent", "autosync", "pull", "--resolve")
	e.gm(a, "sync", "--auto")
	waitFor(t, "the agent to be started", func() bool { return e.exists(argLog) && e.exists(argLog+".env") })
	args := e.read(argLog)
	e.has(args, "-p\n")
	e.has(args, "/memory-sync")
	e.has(args, "unattended")
	e.has(args, "never push", "pull mode says so")
	e.has(args, "--allowedTools\nBash(./.git/git-memory/gm *),Read,Edit,Write")
	e.has(args, page)
	e.eq(e.read(argLog+".env"), "1", "the agent runs with its own hooks off")
	state := e.doctorOut(a)
	e.has(state, "agent was started")
	e.ok(os.Remove(argLog) == nil, "removing the log")
	e.gm(a, "sync", "--auto")
	time.Sleep(300 * time.Millisecond)
	e.ok(!e.exists(argLog), "a second agent was started while the first is on it")

	// a person settles it with sync, and the notice goes
	_, _, code = e.gmRaw(a, "sync")
	e.eq(code, 2)
	e.write(filepath.Join(aliceMem, filepath.FromSlash(page)), body("Never npm or yarn, ever."))
	e.gm(a, "add", "--", page)
	e.has(e.gm(a, "sync", "--continue"), "pushed")
	rows, _ = e.doctor(a)
	_, still := rows["Sync conflicts"]
	e.ok(!still, "the notice stayed after the sync went through")
	e.lacks(toJSON(e.hook(a, "claude", "SessionStart", map[string]any{"session_id": "bbbbbbbb-1111-2222-3333-444444444444"})), "stopped on conflicts")
}

func TestHooksStartTheSyncInTheBackgroundAndAgentsOfOurOwnStayOut(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	a := e.syncedProject("auto4", "Ann", remote)
	const page = "memories/note/hook.md"
	e.commitPage(a, page, "# Hook\n\nfrom a hook\n")
	data := filepath.Join(a, ".git", "git-memory")

	// off: a session start starts nothing
	e.gm(a, "agent", "autosync", "off")
	e.hook(a, "claude", "SessionStart", map[string]any{"session_id": "cccccccc-1111-2222-3333-444444444444"})
	e.ok(!e.exists(filepath.Join(data, "autosync.stamp")), "off still claimed a sync")

	// on: the start of a session pushes in the background, and the hooks of the next minutes do not start another
	e.gm(a, "agent", "autosync", "push", "--minutes", "60")
	e.hook(a, "claude", "SessionStart", map[string]any{"session_id": "dddddddd-1111-2222-3333-444444444444"})
	waitFor(t, "the background push", func() bool {
		_, _, code := e.run(remote, "git", "cat-file", "-e", "main:"+page)
		return code == 0
	})
	e.ok(e.exists(filepath.Join(data, "autosync.stamp")), "no stamp")
	e.write(filepath.Join(data, "autosync.stamp"), "9999999999") // a sync "started" in the far future
	e.hook(a, "claude", "Stop", map[string]any{"session_id": "dddddddd-1111-2222-3333-444444444444"})
	e.eq(e.read(filepath.Join(data, "autosync.stamp")), "9999999999", "a hook started a second sync inside the interval")

	// the agent we start ourselves has no session page, no briefing and no sync
	e.extra = []string{"GIT_MEMORY_UNATTENDED=1"}
	before := e.read(filepath.Join(data, "autosync.stamp"))
	e.write(filepath.Join(data, "autosync.stamp"), "1")
	out := e.hookRaw(a, "claude", "SessionStart", map[string]any{"session_id": "eeeeeeee-1111-2222-3333-444444444444"})
	e.eq(strings.TrimSpace(out), "", "an unattended agent was briefed")
	e.ok(!e.exists(filepath.Join(data, "spool", "claude-eeeeeeee-1111-2222-3333-444444444444.jsonl")), "an unattended agent was recorded")
	e.eq(e.read(filepath.Join(data, "autosync.stamp")), "1", "an unattended agent started a sync")
	_ = before
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// doctorOut is doctor's whole report (rows as text).
func (e *env) doctorOut(dir string) string { _, out := e.doctor(dir); return out }

// while autosync is off the user is told, at the end of a turn, that memory was changed and not shared: any change in the
// tree of calls of the turn (a git-memory command that writes, an edit of a page), and nothing that only reads
func TestAlertAtTheEndOfTheTurnWhenTheMemoryWasChangedAndNotShared(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	a := e.syncedProject("auto5", "Ann", remote)
	const sid = "ffffffff-1111-2222-3333-444444444444"
	e.hook(a, "claude", "SessionStart", map[string]any{"session_id": sid})
	bash := func(c string) map[string]any {
		return map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": c}, "tool_result": map[string]any{}}
	}
	edit := func(file string) map[string]any {
		return map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": file}, "tool_result": map[string]any{}}
	}
	// a turn: the prompt, the calls (the main agent's and a subagent's alike), the end of the turn
	turn := func(dir string, calls ...map[string]any) string {
		e.hook(dir, "claude", "UserPromptSubmit", map[string]any{"session_id": sid, "prompt": "do something worth a page"})
		for i, c := range calls {
			c["session_id"] = sid
			if i%2 == 1 {
				c["agent_id"] = "subagent-1" // reported by a subagent of the turn
			}
			e.hook(dir, "claude", "PostToolUse", c)
		}
		return e.hookRaw(dir, "claude", "Stop", map[string]any{"session_id": sid, "last_assistant_message": "done"})
	}
	quiet := func(out, why string) { e.eq(strings.TrimSpace(out), "", why) }
	page := filepath.Join(a, ".git-memory", "memories", "note", "x.md")

	// pull (the default): never an alert, whatever changed
	quiet(turn(a, bash("./.git/git-memory/gm commit -m x")), "an alert while autosync is on")

	e.gm(a, "agent", "autosync", "off")
	// off, and nothing changed: reading, other tools, commands that only mention the name, other files
	quiet(turn(a), "an alert in a turn with no calls")
	for _, c := range []string{"./.git/git-memory/gm list sessions", "git-memory doctor --report", "git-memory grep -n x", "git-memory show HEAD:x", "git-memory log --oneline",
		"git-memory session", "git-memory agent init all", "go test ./...", "cp bin/git-memory ~/.local/bin/git-memory", "cd git-memory && ls", "grep -rn git-memory README.md", "ls .git-memory"} {
		quiet(turn(a, bash(c)), "a command that changes nothing: "+c)
	}
	quiet(turn(a, edit(filepath.Join(a, "main.go"))), "an edit outside the memory")
	quiet(turn(a, edit(filepath.Join(a, ".git-memory", "sessions", "2026", "s.md"))), "an edit of a local session page")
	quiet(turn(a, edit(filepath.Join(a, ".git-memory", "agent", "claude", "x.md"))), "an edit through an agent link")

	// off, and the memory was changed anywhere in the turn: the turn ends with the alert, shown to the user and not the model
	for _, c := range []string{"./.git/git-memory/gm add -A -- memories", `git-memory commit -m "memory: x"`, "git-memory promote claude:a.md --to project",
		"git-memory kind runbook 'how to'", "git-memory rm memories/note/x.md", `"$CLAUDE_PROJECT_DIR/.git/git-memory/gm" commit -m y`,
		"cd x && git-memory add . && git-memory commit -m z", "git-memory -C . commit -m w"} {
		out := turn(a, bash("ls"), bash(c)) // the second call is the subagent's
		e.has(out, `"systemMessage"`, c)
		e.has(out, "automatic sync is off", c)
		e.has(out, "git-memory agent autosync pull", c)
	}
	e.has(turn(a, edit(page)), "automatic sync is off", "an edit of a page")
	// it is per turn, a failed change changed nothing, and sharing afterwards (or before the change? no: after) clears it
	quiet(turn(a), "the next turn, with nothing changed")
	e.hook(a, "claude", "UserPromptSubmit", map[string]any{"session_id": sid, "prompt": "p"})
	e.hook(a, "claude", "PostToolUseFailure", map[string]any{"session_id": sid, "tool_name": "Bash", "tool_input": map[string]any{"command": "git-memory commit -m failed"}, "tool_result": map[string]any{"is_error": true}})
	quiet(e.hookRaw(a, "claude", "Stop", map[string]any{"session_id": sid, "last_assistant_message": "done"}), "a failed commit")
	quiet(turn(a, bash("git-memory commit -m x"), bash("./.git/git-memory/gm sync")), "alerted after the turn synced")
	quiet(turn(a, bash("git-memory commit -m x"), bash("git-memory agent autosync pull")), "alerted after the turn turned autosync on")
	e.has(turn(a, bash("git-memory sync"), bash("git-memory commit -m x")), "automatic sync is off", "a change after the sync is still unshared")

	// no remote: nothing to sync with, nothing to alert about
	b := e.newRepo("auto5b")
	e.agentInit(b, "claude")
	e.gm(b, "agent", "autosync", "off")
	quiet(turn(b, bash("git-memory commit -m x")), "an alert with no remote")
}
