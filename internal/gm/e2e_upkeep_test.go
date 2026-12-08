package gm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// supersededPage is a decision retired on a given day (the page is written by hand, as an older version or a person did).
func supersededPage(title, since string) string {
	return "---\nkind: decision\ntier: semantic\ntags: []\ncreated: " + since + "\nupdated: " + since +
		"\nstatus: superseded\nsuperseded_at: " + since + "\n---\n\n# " + title + "\n\nNo longer true.\n"
}

// fakeClaude puts a claude first on the PATH that records how it was started, and returns the file it writes.
func (e *env) fakeClaude() string {
	bin := e.mkdir("fakeclaude")
	log := filepath.Join(e.tmp, "verify-args.txt")
	e.write(filepath.Join(bin, "claude"), "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+log+"'\nprintf '%s' \"$GIT_MEMORY_UNATTENDED\" > '"+log+".env'\n")
	e.ok(os.Chmod(filepath.Join(bin, "claude"), 0o755) == nil, "chmod")
	e.extra = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	return log
}

// A page is superseded by a person or by the automatic check; the check's work is said once, on the next prompt, and a
// person can undo it, after which the check leaves that page alone.
func TestSupersedeAndKeep(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newProject("supersede")
	rows, _ := e.doctor(dir)
	proj := projectPrefix(rows["Project folder"])
	npm, pnpm := proj+"memories/decision/use-npm.md", proj+"memories/decision/use-pnpm.md"
	e.commitPage(dir, npm, scopePage("Use npm", "Install with npm."))
	e.commitPage(dir, pnpm, scopePage("Use pnpm", "Install with pnpm."))

	// by a person: dated, with its reason and its replacement, committed, and gone from the briefing
	e.has(e.gm(dir, "supersede", "use-npm", "--reason", "pnpm replaced it", "--by", "use-pnpm"), "superseded "+npm)
	text := e.read(filepath.Join(e.home, npm))
	for _, want := range []string{"status: superseded", "superseded_at: " + time.Now().UTC().Format("2006-01-02"), "superseded_reason: pnpm replaced it", "superseded_by: " + pnpm, "# Use npm"} {
		e.has(text, want)
	}
	e.lacks(text, "superseded_auto")
	e.eq(strings.TrimSpace(e.gm(dir, "status", "--porcelain")), "", "the retirement is committed")
	e.lacks(toJSON(e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": "s1s1s1s1"})), "Use npm", "a superseded page was briefed")
	e.has(e.gm(dir, "supersede", "use-npm"), "already superseded")

	// keep brings it back for good: active, marked, nothing of the retirement left
	e.has(e.gm(dir, "keep", "use-npm"), "kept "+npm)
	text = e.read(filepath.Join(e.home, npm))
	e.has(text, "status: active")
	e.has(text, "kept: "+time.Now().UTC().Format("2006-01-02"))
	e.lacks(text, "superseded")
	e.eq(strings.TrimSpace(e.gm(dir, "status", "--porcelain")), "")

	// the automatic check may not supersede what a person kept
	_, errOut, code := e.gmRaw(dir, "supersede", "use-npm", "--auto")
	e.eq(code, 1)
	e.has(errOut, "kept by a person")

	// what it does supersede is said on the next prompt, once, with the way to undo it
	e.gm(dir, "supersede", "use-pnpm", "--auto", "--reason", "the code moved to bun")
	e.has(e.read(filepath.Join(e.home, pnpm)), "superseded_auto: true")
	ctx := ctxOf(e.hook(dir, "claude", "UserPromptSubmit", map[string]any{"session_id": "s2s2s2s2", "prompt": "which package manager do we use here?"}))
	e.has(ctx, "Memory upkeep")
	e.has(ctx, `Superseded after checking it: "Use pnpm"`)
	e.has(ctx, "the code moved to bun")
	e.has(ctx, "keep "+pnpm, "the way to undo it")
	e.has(ctx, "agent verify off", "the way to turn it off")
	ctx = ctxOf(e.hook(dir, "claude", "UserPromptSubmit", map[string]any{"session_id": "s2s2s2s2", "prompt": "and what about the linter we use?"}))
	e.lacks(ctx, "Memory upkeep", "it is said once")

	// a page that is not a memory is refused
	_, errOut, code = e.gmRaw(dir, "supersede", "no-such-page")
	e.eq(code, 1)
	e.has(errOut, "no page in the memory repository matches")
}

// Pages superseded for longer than the project keeps them are removed, and the next briefing says so; the settings are
// the project's, can raise the days or turn it off.
func TestSupersededPagesAreRemovedAfterTheKeepDays(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newProject("purge")
	rows, _ := e.doctor(dir)
	proj := projectPrefix(rows["Project folder"])
	old := proj + "memories/decision/use-svn.md"
	fresh := proj + "memories/decision/use-cvs.md"
	today := time.Now().UTC().Format("2006-01-02")
	add := func() {
		e.commitPage(dir, old, supersededPage("Use svn", "2020-01-01"))
		e.commitPage(dir, fresh, supersededPage("Use cvs", today))
	}
	add()
	start := func(id string) string {
		return ctxOf(e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": id}))
	}

	// the settings: on, 30 days, every 7 by default; the project's file holds them
	e.has(e.gm(dir, "agent", "verify"), "upkeep: on; superseded pages are removed after 30 days; pages are checked every 7 days")
	e.has(e.gm(dir, "agent", "verify", "--keep-days", "3650"), "removed after 3650 days")
	e.eq(at(e.readConfig(filepath.Join(dir, ".git-memory.yml")), "verify", "keepDays"), float64(3650))
	_, errOut, code := e.gmRaw(dir, "agent", "verify", "--keep-days", "-1")
	e.eq(code, 1)
	e.has(errOut, "--keep-days needs")

	// long enough not to remove it yet
	e.lacks(start("p1p1p1p1"), "Removed")
	e.ok(e.exists(filepath.Join(e.home, old)), "removed too early")

	// off: nothing is removed whatever the days
	e.gm(dir, "agent", "verify", "off", "--keep-days", "30")
	e.lacks(start("p2p2p2p2"), "Removed")
	e.ok(e.exists(filepath.Join(e.home, old)), "removed while the upkeep is off")
	e.has(e.gm(dir, "agent", "verify"), "upkeep: off")

	// 0 means never
	e.gm(dir, "agent", "verify", "on", "--keep-days", "0")
	e.lacks(start("p3p3p3p3"), "Removed")
	e.ok(e.exists(filepath.Join(e.home, old)), "removed with keepDays 0")

	// on, 30 days: the old one goes (committed, and still in history), the recent one stays; the briefing says so, once
	e.gm(dir, "agent", "verify", "--keep-days", "30")
	ctx := start("p4p4p4p4")
	e.has(ctx, "Memory upkeep")
	e.has(ctx, `Removed, superseded for over 30 days: "Use svn"`)
	e.lacks(ctx, `"Use cvs"`)
	e.ok(!e.exists(filepath.Join(e.home, old)), "the old page is still there")
	e.ok(e.exists(filepath.Join(e.home, fresh)), "the recent page was removed")
	e.eq(strings.TrimSpace(e.gm(dir, "status", "--porcelain")), "", "the removal is committed")
	e.has(e.gm(dir, "log", "--oneline", "-n", "1"), "remove 1 page superseded for over 30 days")
	e.has(e.gm(dir, "show", "HEAD~1:"+old), "# Use svn")
	e.lacks(start("p5p5p5p5"), "Removed", "it is said once")

	// the manual command does the same, and tells
	e.commitPage(dir, old, supersededPage("Use svn", "2020-01-01"))
	e.has(e.gm(dir, "verify"), "removed "+old)
}

// The check of what is still true: the pages due are listed, handed to a headless Claude Code once every few days, never
// the ones a person kept, pinned ones, notes or global ones.
func TestVerifyStartsAHeadlessCheckOfThePagesDue(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	log := e.fakeClaude()
	dir := e.newProject("verify")
	rows, _ := e.doctor(dir)
	proj := projectPrefix(rows["Project folder"])
	// a session is a log, not a memory
	e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": "v0v0v0v0"})
	e.hook(dir, "claude", "UserPromptSubmit", map[string]any{"session_id": "v0v0v0v0", "prompt": "a prompt that makes a session page"})
	e.hook(dir, "claude", "SessionEnd", map[string]any{"session_id": "v0v0v0v0"})
	e.ok(strings.Contains(e.gm(dir, "list", "sessions"), "a prompt that makes"), "the session page exists")

	decision := proj + "memories/decision/use-pnpm.md"
	e.commitPage(dir, decision, scopePage("Use pnpm", "Install with pnpm."))
	e.commitPage(dir, proj+"memories/note/scratch.md", "---\nkind: note\ntier: semantic\ntags: []\n---\n\n# Scratch\n\nA thought.\n")
	e.commitPage(dir, proj+"memories/decision/kept.md", "---\nkind: decision\ntier: semantic\ntags: []\nkept: 2026-01-01\n---\n\n# Kept rule\n\nStays.\n")
	e.commitPage(dir, "global/memories/decision/everywhere.md", scopePage("Global rule", "Everywhere."))

	// listed, not started
	out := e.gm(dir, "verify")
	e.has(out, decision)
	for _, not := range []string{"scratch", "pinned", "kept.md", "everywhere", "sessions/"} {
		e.lacks(out, not, "is not checked")
	}
	e.ok(!e.exists(log), "an agent was started without --auto")

	// --auto starts it with the CLI and the code readable, the pages named, its own hooks off
	e.gm(dir, "verify", "--auto")
	waitFor(t, "the agent to be started", func() bool { return e.exists(log) && e.exists(log+".env") })
	args := e.read(log)
	e.has(args, "-p\n")
	e.has(args, "/memory-verify")
	e.has(args, decision)
	e.has(args, "supersede <path> --auto")
	e.has(args, "in any doubt leave it as it is")
	e.has(args, "--allowedTools\nBash(./.git/git-memory/gm *),Read,Grep,Glob")
	e.eq(e.read(log+".env"), "1", "the agent runs with its own hooks off")
	e.lacks(args, "Edit", "the checker only reads and runs the CLI")

	// those pages were handed over: they are not due again for a while
	e.has(e.gm(dir, "verify"), "no page is due to be checked")
	e.ok(os.Remove(log) == nil && os.Remove(log+".env") == nil, "removing the log")
	e.gm(dir, "verify", "--auto")
	time.Sleep(300 * time.Millisecond)
	e.ok(!e.exists(log), "a second check was started for the same pages")
}

// The hooks start the check by themselves at the start of a session, at most every few days, and not when the project
// turned the upkeep off.
func TestSessionStartStartsTheCheckOnceAndNotWhenOff(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	log := e.fakeClaude()
	dir := e.newProject("kick")
	rows, _ := e.doctor(dir)
	proj := projectPrefix(rows["Project folder"])
	e.commitPage(dir, proj+"memories/decision/use-pnpm.md", scopePage("Use pnpm", "Install with pnpm."))

	e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": "k1k1k1k1"})
	waitFor(t, "the agent to be started by the session", func() bool { return e.exists(log) && e.exists(log+".env") })
	e.has(e.read(log), "memories/decision/use-pnpm.md")
	e.ok(os.Remove(log) == nil && os.Remove(log+".env") == nil, "removing the log")

	// another session, the same day: no second check
	e.commitPage(dir, proj+"memories/decision/use-yarn.md", scopePage("Use yarn", "Install with yarn."))
	e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": "k2k2k2k2"})
	time.Sleep(300 * time.Millisecond)
	e.ok(!e.exists(log), "a second check was started in the same week")

	// off: not even for a fresh checkout
	other := e.newProject("kick-off")
	rows, _ = e.doctor(other)
	e.commitPage(other, projectPrefix(rows["Project folder"])+"memories/decision/use-pnpm.md", scopePage("Use pnpm", "Install with pnpm."))
	e.gm(other, "agent", "verify", "off")
	e.hook(other, "claude", "SessionStart", map[string]any{"session_id": "k3k3k3k3"})
	time.Sleep(300 * time.Millisecond)
	e.ok(!e.exists(log), "a check was started while the upkeep is off")
}
