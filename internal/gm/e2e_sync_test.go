package gm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

func TestBranchNamesComeFromTheGitUserName(t *testing.T) {
	for name, want := range map[string]string{
		"Henrique Dal Bello": "henrique-dal-bello",
		"Álice O'Neil":       "alice-o-neil",
		"  José  ":           "jose",
		"dev_42":             "dev-42",
		"日本語":                "",
		"Straße":             "strasse",
	} {
		if got := core.NormalizeBranch(name); got != want {
			t.Errorf("NormalizeBranch(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestBranchNamesCarryAShortHashOfTheEmail(t *testing.T) {
	a, b := core.EmailHash("henrique@example.com"), core.EmailHash("  Henrique@Example.com ")
	if a != b || len(a) != 6 {
		t.Errorf("hash should ignore case and spaces and be 6 characters: %q vs %q", a, b)
	}
	if a == core.EmailHash("other@example.com") {
		t.Errorf("different emails must give different hashes")
	}
}

// the user's commits go to a branch of their own, and sync shares it through the default branch
func TestEachPersonCommitsToTheirOwnBranchAndSyncSharesIt(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	const page = "memories/decision/pnpm.md"
	// every test repository commits as t@example.com, so both branches carry the same hash
	hash := core.EmailHash("t@example.com")
	aliceBranch, bobBranch := "alice-o-neil_"+hash, "bob_"+hash
	body := func(rule string) string {
		return "---\nkind: decision\n---\n\n# Use pnpm\n\n" + rule + "\n\nReason: one lockfile.\n"
	}

	a := e.newRepo("alice")
	aliceMem := e.home
	e.git(aliceMem, "config", "user.name", "Álice O'Neil")
	e.gm(a, "remote", "add", "origin", remote)
	out := e.agentInit(a)
	e.has(out, "memory branch: "+aliceBranch)
	e.eq(strings.TrimSpace(e.git(aliceMem, "symbolic-ref", "--short", "HEAD")), aliceBranch, "agent init checks out the user's branch")
	rows, _ := e.doctor(a)
	e.has(rows["Memory repository"], "(branch "+aliceBranch+",")

	// the first sync has nothing to merge: it creates the default branch on the remote
	e.commitPage(a, page, body("Never npm."))
	e.has(e.gm(a, "sync"), "pushed "+aliceBranch+" → origin/main (")
	e.eq(strings.TrimSpace(e.git(remote, "show", "main:"+page)) != "", true, "main on the remote has the page")
	e.has(e.gm(a, "sync"), "nothing to share", "a second sync with nothing new is quiet")

	// alice edits the rule and keeps it local
	e.commitPage(a, page, body("Never npm or yarn."))

	e.withMachine(func() { // bob, on his machine
		b := e.newRepoNoMemory("bob")
		e.gm(b, "clone", "-q", remote)
		e.home = filepath.Join(b, ".git-memory")
		e.git(e.home, "config", "user.name", "Bob")
		e.has(e.agentInit(b), "memory branch: "+bobBranch)
		e.eq(strings.TrimSpace(e.git(e.home, "symbolic-ref", "--short", "HEAD")), bobBranch)
		e.commitPage(b, page, body("Never npm, ever."))
		e.commitPage(b, "memories/fact/port.md", "---\nkind: fact\n---\n\n# Port\n\n8080.\n")
		e.has(e.gm(b, "sync"), "pushed "+bobBranch+" → origin/main (2 commits)")
	})

	// alice meets bob's work: the same line was changed on both sides
	e.home = aliceMem
	_, errOut, code := e.gmRaw(a, "sync")
	e.eq(code, 2, "a conflict is exit 2")
	e.has(errOut, "UU  "+page+"   (both changed it)")
	e.has(errOut, "git-memory sync --continue")
	e.has(e.read(filepath.Join(aliceMem, page)), "|||||||", "the markers carry the common ancestor")
	_, errOut, code = e.gmRaw(a, "sync")
	e.eq(code, 2, "sync with a merge waiting reports it again")
	_, errOut, code = e.gmRaw(a, "sync", "--continue")
	e.eq(code, 2, "--continue refuses while a file still conflicts")
	e.has(errOut, page)

	// resolving it with the markers left in is caught
	e.gm(a, "add", "--", page)
	_, errOut, code = e.gmRaw(a, "sync", "--continue")
	e.eq(code, 2)
	e.has(errOut, "still hold conflict markers")

	e.write(filepath.Join(aliceMem, filepath.FromSlash(page)), body("Never npm or yarn, ever."))
	e.gm(a, "add", "--", page)
	e.has(e.gm(a, "sync", "--continue"), "pushed "+aliceBranch+" → origin/main")
	e.has(e.git(remote, "show", "main:"+page), "Never npm or yarn, ever.")
	e.ok(e.git(remote, "show", "main:memories/fact/port.md") != "", "bob's page reached the remote through alice's merge")
	e.eq(e.status(a), "")
	e.eq(strings.TrimSpace(e.git(aliceMem, "symbolic-ref", "--short", "HEAD")), aliceBranch)
}

func TestSyncAbortPutsTheBranchBack(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	const page = "memories/note/a.md"
	a := e.newRepo("a")
	e.git(e.home, "config", "user.name", "Ann")
	e.gm(a, "remote", "add", "origin", remote)
	e.agentInit(a)
	e.commitPage(a, page, "# A\n\nzero\n")
	e.gm(a, "sync")
	e.commitPage(a, page, "# A\n\nann\n")
	before := strings.TrimSpace(e.git(e.home, "rev-parse", "HEAD"))

	e.withMachine(func() {
		b := e.newRepoNoMemory("b")
		e.gm(b, "clone", "-q", remote)
		e.home = filepath.Join(b, ".git-memory")
		e.git(e.home, "config", "user.name", "Bo")
		e.agentInit(b)
		e.commitPage(b, page, "# A\n\nbo\n")
		e.gm(b, "sync")
	})
	e.home = filepath.Join(a, ".git-memory")
	_, _, code := e.gmRaw(a, "sync")
	e.eq(code, 2)
	e.has(e.gm(a, "sync", "--abort"), "merge abandoned")
	e.eq(strings.TrimSpace(e.git(e.home, "rev-parse", "HEAD")), before)
	_, errOut, code := e.gmRaw(a, "sync", "--abort")
	e.eq(code, 1)
	e.has(errOut, "no merge to abort")
}

func TestSyncRefusesWithoutARemoteOrWithUncommittedPages(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	a := e.newRepo("solo")
	e.agentInit(a)
	_, errOut, code := e.gmRaw(a, "sync")
	e.eq(code, 1)
	e.has(errOut, "has no remote to sync with")

	remote := e.bare()
	e.gm(a, "remote", "add", "origin", remote)
	e.write(filepath.Join(e.home, "memories/note/draft.md"), "# draft\n")
	_, errOut, code = e.gmRaw(a, "sync")
	e.eq(code, 1)
	e.has(errOut, "uncommitted changes")
	e.has(errOut, "memories/note/draft.md")
}

// the agents' own memory folders are linked into the memory root folder's agent/ folder: local, and never committed
func TestAgentMemoryFoldersAreLinkedAndStayOutOfGit(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newRepo("linked")
	projectDir := filepath.Join(e.user, ".claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-"))
	claudeDir := filepath.Join(projectDir, "memory")

	// Claude Code has not made its folder yet: the link waits for it
	out := e.agentInit(dir, "claude")
	link := filepath.Join(e.home, "agent", "claude")
	e.has(out, "linked .git-memory/agent/claude → "+projectDir)
	e.has(out, "not there yet")
	target, err := os.Readlink(link)
	if err != nil || target != projectDir {
		t.Fatalf("agent/claude → %q (%v), want %q", target, err, projectDir)
	}
	rows, _ := e.doctor(dir)
	e.has(rows["Agent links"], "claude → "+projectDir)
	e.has(rows["Agent links"], "has not made its folder yet")

	// once it does, the link shows its pages, and running init again changes nothing
	e.write(filepath.Join(projectDir, "chat.jsonl"), "{\"message\":\"hello\"}\n")
	e.write(filepath.Join(claudeDir, "feedback_tests.md"), "---\ntype: feedback\n---\n\nRun the tests first.\n")
	out = e.agentInit(dir, "claude")
	e.lacks(out, "linked .git-memory")
	e.has(out, ".git-memory/agent/claude → "+projectDir)
	e.has(e.read(filepath.Join(link, "memory", "feedback_tests.md")), "Run the tests first", "the memory is inside the linked folder")
	e.has(e.read(filepath.Join(link, "chat.jsonl")), "hello", "the chats are inside the linked folder")
	rows, _ = e.doctor(dir)
	e.eq(rows["Agent links"], "claude → "+projectDir)

	// git never sees the links, and the memory repository stays clean
	e.eq(strings.TrimSpace(e.gm(dir, "status", "--porcelain")), "")
	e.eq(strings.TrimSpace(e.gm(dir, "ls-files", "agent")), "")

	// naming another agent leaves Claude Code's folder out of it
	other := e.newRepo("other")
	out = e.agentInit(other, "copilot")
	e.lacks(out, ".claude")
	e.ok(!e.exists(filepath.Join(e.home, "agent", "claude")), "a link for an agent that was not named")
}

func TestAgentLinkRepairsAndRemovesTheLinks(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newRepo("relink")
	projectDir := filepath.Join(e.user, ".claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-"))
	claudeDir := filepath.Join(projectDir, "memory")
	e.write(filepath.Join(projectDir, "chat.jsonl"), "{}\n")
	e.write(filepath.Join(claudeDir, "a.md"), "# a\n")
	link := filepath.Join(e.home, "agent", "claude")

	// nothing is wired yet
	_, errOut, code := e.gmRaw(dir, "agent", "link")
	e.eq(code, 1)
	e.has(errOut, "no agent is wired in this project")

	e.agentInit(dir, "claude")
	e.has(e.gm(dir, "agent", "link"), ".git-memory/agent/claude → "+projectDir)

	// a deleted link is made again, a link that points elsewhere is replaced
	e.ok(os.Remove(link) == nil, "removing the link")
	e.has(e.gm(dir, "agent", "link"), "linked .git-memory/agent/claude → "+projectDir)
	e.ok(os.Remove(link) == nil && os.Symlink(e.tmp, link) == nil, "pointing the link elsewhere")
	e.has(e.gm(dir, "agent", "link", "claude"), "linked .git-memory/agent/claude → "+projectDir)
	got, _ := os.Readlink(link)
	e.eq(got, projectDir)

	// --remove deletes the links, and only links
	e.has(e.gm(dir, "agent", "link", "--remove"), "removed .git-memory/agent/claude")
	_, err := os.Lstat(link)
	e.ok(os.IsNotExist(err), "the link is still there")
	e.ok(e.exists(filepath.Join(claudeDir, "a.md")), "the agent's own folder was touched")
	e.has(e.gm(dir, "agent", "link"), "linked .git-memory/agent/claude")

	// a real folder where the link should be is the user's: kept
	e.ok(os.Remove(link) == nil && os.MkdirAll(link, 0o755) == nil, "making a real folder")
	e.has(e.gm(dir, "agent", "link"), "kept .git-memory/agent/claude (it is not a link)")
	e.has(e.gm(dir, "agent", "link", "--remove"), "kept .git-memory/agent/claude (it is not a link)")
	e.ok(e.exists(link), "a real folder was removed")

	// copilot's folders are not found here: nothing to link, and no failure
	e.has(e.gm(dir, "agent", "link", "copilot"), "nothing to link")
}

// what the links show can be listed and promoted like any agent memory; it is copied, never moved, and a chat is refused
func TestPromoteWorksThroughTheAgentLinks(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newRepo("promo")
	projectDir := filepath.Join(e.user, ".claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-"))
	note := filepath.Join(projectDir, "memory", "feedback_tests.md")
	e.write(note, "---\nname: run tests first\ntype: feedback\n---\n\nRun the tests before committing.\n")
	e.write(filepath.Join(projectDir, "chat.jsonl"), "{\"message\":\"hi\"}\n")
	e.agentInit(dir, "claude")
	viaLink := filepath.Join(e.home, "agent", "claude", "memory", "feedback_tests.md")

	e.has(e.gm(dir, "list", "claude"), "claude:feedback_tests.md")

	// by the agent's own name, and by the path through the link: both copy, and the agent's file stays
	e.has(e.gm(dir, "promote", "claude:feedback_tests.md", "--to", "project"), "promoted claude:feedback_tests.md → ")
	e.ok(e.exists(note), "the agent's memory was moved")
	_, errOut, code := e.gmRaw(dir, "promote", viaLink, "--to", "global")
	e.eq(code, 0, errOut)
	e.ok(e.exists(note), "the agent's memory was moved through the link")
	e.ok(e.exists(viaLink), "the link lost its file")

	// a chat is not a memory
	_, errOut, code = e.gmRaw(dir, "promote", filepath.Join(e.home, "agent", "claude", "chat.jsonl"), "--to", "project")
	e.eq(code, 1)
	e.has(errOut, "is not a markdown file")
	e.eq(strings.TrimSpace(e.gm(dir, "ls-files", "agent")), "", "nothing of the agent's was committed")
}

// a session is read back, whole, to be turned into memories; list sessions shows the id to ask for
func TestSessionPrintsTheConversationAndListShowsTheId(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newProject("recap")
	projectDir := filepath.Join(e.user, ".claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-"))
	const sid = "11111111-2222-3333-4444-555555555555"
	const sid2 = "11112222-aaaa-bbbb-cccc-dddddddddddd"

	// a session the hooks saw, and Claude Code's own transcript of it
	e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": sid})
	e.hook(dir, "claude", "UserPromptSubmit", map[string]any{"session_id": sid, "prompt": "Should we use pnpm or npm?"})
	e.hook(dir, "claude", "Stop", map[string]any{"session_id": sid, "last_assistant_message": "Use pnpm: one lockfile."})
	e.hook(dir, "claude", "SessionEnd", map[string]any{"session_id": sid})
	line := func(m map[string]any) string { b, _ := json.Marshal(m); return string(b) + "\n" }
	msg := func(typ string, content any, extra map[string]any) string {
		m := map[string]any{"type": typ, "timestamp": "2026-11-18T10:00:00Z", "message": map[string]any{"role": typ, "content": content}}
		for k, v := range extra {
			m[k] = v
		}
		return line(m)
	}
	transcript := msg("user", "Should we use pnpm or npm? <system-reminder>harness noise</system-reminder>", nil) +
		msg("assistant", []any{map[string]any{"type": "thinking", "thinking": "hmm"}, map[string]any{"type": "text", "text": "Let me look."}, map[string]any{"type": "tool_use", "name": "Bash"}}, nil) +
		msg("user", []any{map[string]any{"type": "tool_result", "content": "TOOL OUTPUT SHOULD NOT SHOW"}}, nil) +
		msg("assistant", []any{map[string]any{"type": "text", "text": "Use pnpm: one lockfile. Set API_KEY=abcdef1234567890 first."}}, nil) +
		msg("assistant", []any{map[string]any{"type": "text", "text": "SUBAGENT CHATTER"}}, map[string]any{"isSidechain": true}) +
		msg("user", "Good, note that npm is banned.", nil)
	e.write(filepath.Join(projectDir, sid+".jsonl"), transcript)

	// list sessions ends each row with the id
	rows := e.gm(dir, "list", "sessions")
	e.has(rows, "claude · "+sid)

	for _, arg := range []string{"", "11111111", strings.ToUpper(sid[:10]), filepath.Join(projectDir, sid+".jsonl")} {
		var out string
		if arg == "" {
			out = e.gm(dir, "session")
		} else {
			out = e.gm(dir, "session", arg)
		}
		e.has(out, "# Session "+sid+" (claude)", "argument "+arg)
		e.has(out, "### User", "argument "+arg)
		e.has(out, "Should we use pnpm or npm?")
		e.has(out, "Let me look.\n\nUse pnpm: one lockfile.", "the replies of one turn are one message")
		e.has(out, "Good, note that npm is banned.")
		e.lacks(out, "TOOL OUTPUT SHOULD NOT SHOW")
		e.lacks(out, "SUBAGENT CHATTER")
		e.lacks(out, "harness noise")
		e.lacks(out, "abcdef1234567890", "secrets are redacted")
		e.has(out, "## Session page")
	}

	// the session page, by file, finds the same session
	page := e.findSession("claude-11111111")
	e.has(e.gm(dir, "session", filepath.Join(e.home, page)), "# Session "+sid)

	// a session with no transcript prints what the hooks recorded
	e.hook(dir, "claude", "SessionStart", map[string]any{"session_id": sid2})
	e.hook(dir, "claude", "UserPromptSubmit", map[string]any{"session_id": sid2, "prompt": "Add a health endpoint"})
	e.hook(dir, "claude", "SessionEnd", map[string]any{"session_id": sid2})
	out := e.gm(dir, "session", "11112222")
	e.has(out, "Add a health endpoint")
	e.lacks(out, "## Conversation")
	e.has(e.gm(dir, "session"), "# Session "+sid2, "no argument is the one most recently active")

	// an id that matches nothing, or too many
	_, errOut, code := e.gmRaw(dir, "session", "ffff")
	e.eq(code, 1)
	e.has(errOut, `no session starts with "ffff"`)
	_, errOut, code = e.gmRaw(dir, "session", "1111")
	e.eq(code, 1)
	e.has(errOut, "matches 2 sessions")

	// a long session is cut in the middle, unless asked for in full
	var long strings.Builder
	for i := 0; i < 40; i++ {
		long.WriteString(msg("user", fmt.Sprintf("question %02d %s", i, strings.Repeat("x", 900)), nil))
		long.WriteString(msg("assistant", []any{map[string]any{"type": "text", "text": fmt.Sprintf("answer %02d %s", i, strings.Repeat("y", 900))}}, nil))
	}
	e.write(filepath.Join(projectDir, sid+".jsonl"), long.String())
	cut := e.gm(dir, "session", sid, "--max-chars", "12000")
	e.has(cut, "question 00")
	e.has(cut, "answer 39")
	e.has(cut, "messages left out to fit the limit")
	e.lacks(cut, "question 20")
	full := e.gm(dir, "session", sid, "--full")
	e.has(full, "question 20")
	e.lacks(full, "left out to fit")
	_, errOut, code = e.gmRaw(dir, "session", sid, "--max-chars", "10")
	e.eq(code, 1)
	e.has(errOut, "--max-chars needs a number")
}

// shareSessions: the session pages are committed with the memories, travel through sync and can be read on another machine
func TestSharedSessionsTravelToOtherMachines(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	remote := e.bare()
	a := e.newRepo("shared")
	aliceMem := e.home
	e.gm(a, "remote", "add", "origin", remote)
	e.agentInit(a)

	// local by default: the page is written but git does not see it
	e.hook(a, "claude", "SessionStart", map[string]any{"session_id": "loc1loc1"})
	e.hook(a, "claude", "UserPromptSubmit", map[string]any{"session_id": "loc1loc1", "prompt": "Local only session"})
	e.hook(a, "claude", "SessionEnd", map[string]any{"session_id": "loc1loc1"})
	e.lacks(e.tracked(a), "sessions/")
	e.has(e.sh(a, binPath, "agent", "sessions"), "sessions: local")

	// switching shares the pages already written and keeps writing the next ones into git
	e.has(e.sh(a, binPath, "agent", "sessions", "share"), "sessions: shared")
	e.has(e.read(filepath.Join(a, core.RootFile)), `"shareSessions": true`)
	e.lacks(e.read(filepath.Join(aliceMem, ".gitignore")), "/sessions/")
	e.has(e.read(filepath.Join(aliceMem, ".gitignore")), "/agent/", "the agent links stay local")
	e.has(e.tracked(a), "claude-loc1loc1")
	e.hook(a, "claude", "SessionStart", map[string]any{"session_id": "sha2sha2"})
	e.hook(a, "claude", "UserPromptSubmit", map[string]any{"session_id": "sha2sha2", "prompt": "Shared session about the retry clock"})
	e.hook(a, "claude", "SessionEnd", map[string]any{"session_id": "sha2sha2"})
	e.has(e.tracked(a), "claude-sha2sha2")
	e.eq(strings.TrimSpace(e.gm(a, "status", "--porcelain")), "", "the memory repository is clean")
	e.has(e.gm(a, "sync"), "pushed")

	// a fresh machine clones the memory and reads the session from it
	e.withMachine(func() {
		b := e.newRepoNoMemory("shared")
		e.gm(b, "clone", "-q", remote)
		e.home = filepath.Join(b, ".git-memory")
		e.write(filepath.Join(b, core.RootFile), e.read(filepath.Join(a, core.RootFile)))
		e.agentInit(b)
		e.has(e.gm(b, "list", "sessions"), "sha2sha2")
		e.has(e.gm(b, "session", "sha2sha2"), "Shared session about the retry clock")
	})

	// and back to local: the rule returns (what was shared stays in git's history)
	e.home = aliceMem
	e.has(e.sh(a, binPath, "agent", "sessions", "local"), "sessions: local")
	e.has(e.read(filepath.Join(aliceMem, ".gitignore")), "/sessions/")
}

// pruning old session pages: a recap comes first (unless --no-recap), the page becomes a digest in archive/
func TestPruningSessionsRecapsFirstAndKeepsADigest(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newRepo("prune")
	e.agentInit(dir)
	mem := e.home
	page := func(day, id, ask string) string {
		return "---\nid: 2025/01/" + day + "\nkind: session\ntier: episodic\nagent: claude\nsession: " + id + "\ntags: []\ncreated: 2025-01-10T10:00:00.000Z\nupdated: 2025-01-10T11:00:00.000Z\n---\n\n# " + ask + "\n\n## Outcome\n\nDid " + ask + ".\n\n## Prompts\n\n1. " + ask + "\n"
	}
	old1 := "sessions/2025/01/2025-01-10-claude-aaaa1111.md"
	old2 := "sessions/2025/01/2025-01-10-claude-bbbb2222.md"
	e.write(filepath.Join(mem, old1), page("2025-01-10-claude-aaaa1111", "aaaa1111-0000", "Pin the retry clock"))
	e.write(filepath.Join(mem, old2), page("2025-01-10-claude-bbbb2222", "bbbb2222-0000", "Rename the config key"))
	e.write(filepath.Join(mem, "sessions/2099/01/2099-01-10-claude-cccc3333.md"), strings.ReplaceAll(page("x", "cccc3333-0000", "Future work"), "2025-01-10T11", "2099-01-10T11"))

	e.has(e.gm(dir, "doctor"), "Old sessions")
	e.has(e.sh(dir, binPath, "agent", "sessions", "prune", "--dry-run"), "2 session pages must be recapped first")

	// no recap, no pruning: nothing is touched and the exit code says so
	_, errOut, code := e.gmRaw(dir, "agent", "sessions", "prune")
	e.eq(code, 2, errOut)
	e.ok(e.exists(filepath.Join(mem, old1)), "an unrecapped page is left alone")

	// a recap wrote a digest for one of them: only that page is pruned
	e.has(e.gm(dir, "agent", "sessions", "archive", "aaaa1111", "--summary", "Pinned the clock; the retry test is deterministic now. Not worth a memory."), "digest written: archive/2025/01/")
	e.has(e.read(filepath.Join(mem, "archive/2025/01/2025-01-10-claude-aaaa1111.md")), "recapped: true")
	out, _, code := e.gmRaw(dir, "agent", "sessions", "prune")
	e.eq(code, 2, "bbbb2222 still needs its recap")
	e.has(out, "(recapped)")
	e.ok(!e.exists(filepath.Join(mem, old1)), "the recapped page is pruned")
	e.ok(e.exists(filepath.Join(mem, old2)), "the other waits")
	e.ok(e.exists(filepath.Join(mem, "sessions/2099/01/2099-01-10-claude-cccc3333.md")), "a recent page is never pruned")

	// the pruned session can still be read, from its digest
	e.has(e.gm(dir, "session", "aaaa1111"), "Pinned the clock")
	e.has(e.gm(dir, "list", "sessions"), "pruned, digests only")

	// --no-recap prunes the rest, the digest made from the page itself
	e.has(e.gm(dir, "agent", "sessions", "prune", "--no-recap"), "no recap: the digest is made from the page")
	d := e.read(filepath.Join(mem, "archive/2025/01/2025-01-10-claude-bbbb2222.md"))
	e.has(d, "recapped: false")
	e.has(d, "Did Rename the config key.")
	e.ok(!e.exists(filepath.Join(mem, old2)), "the page is gone")
	e.has(e.gm(dir, "agent", "sessions", "prune"), "nothing to prune")
}

// when the sessions are shared, pruning is committed: the digest is tracked and the page's removal too
func TestPruningSharedSessionsIsCommitted(t *testing.T) {
	e := newEnv(t)
	e.skipOnWindows()
	dir := e.newRepo("prune-shared")
	e.agentInit(dir)
	e.sh(dir, binPath, "agent", "sessions", "share")
	mem := e.home
	const old = "sessions/2025/01/2025-01-10-claude-dddd4444.md"
	e.write(filepath.Join(mem, old), "---\nkind: session\nagent: claude\nsession: dddd4444-0000\ncreated: 2025-01-10T10:00:00.000Z\nupdated: 2025-01-10T11:00:00.000Z\n---\n\n# Old\n\n## Outcome\n\nDone.\n")
	e.gm(dir, "add", "--", "sessions")
	e.gm(dir, "commit", "-qm", "an old session")
	e.has(e.gm(dir, "agent", "sessions", "prune", "--no-recap"), "1 session page pruned")
	e.has(e.tracked(dir), "archive/2025/01/2025-01-10-claude-dddd4444.md")
	e.lacks(e.tracked(dir), "sessions/2025/01/2025-01-10-claude-dddd4444.md", "the page is no longer tracked")
	e.eq(strings.TrimSpace(e.gm(dir, "status", "--porcelain")), "", "the prune is committed")
	e.has(e.gm(dir, "log", "--format=%s", "-n", "1"), "memory: prune 1 session page")
}
