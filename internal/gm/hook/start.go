package hook

import (
	"os"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/core"
	"github.com/Rickedb/git-memory/internal/gm/hook/agent"
)

// launcherCLI is how the project's own files (briefing, slash commands) name the CLI: the launcher `agent init` writes.
func launcherCLI() string { return "./.git/git-memory/" + core.WrapperName() }

func currentGit(root string) (branch, head string) {
	branch, _ = core.GitTry(root, "rev-parse", "--abbrev-ref", "HEAD")
	head, _ = core.GitTry(root, "rev-parse", "--short", "HEAD")
	return
}

// start opens the session in the spool, finalizes the pages of sessions that ended without a goodbye, and briefs the
// agent from what the project remembers.
func (s *session) start() any {
	branch, head := currentGit(s.p.Root)
	s.record(core.Event{Ev: "start", Source: pickStr(s.payload, "source"), Branch: branch, Head: head})
	if initial := core.StripHarnessContext(pickStr(s.payload, "initial_prompt", "initialPrompt")); initial != "" {
		s.record(core.Event{Ev: "prompt", Text: core.Clean(initial, s.cfg.Capture.MaxPromptChars)})
	}
	core.RequireMemoryRepo(s.p.Mem)
	core.WithLock(s.p.Mem, func() {
		core.EnsureSessionsIgnored(s.p.Mem)
		if flushStale(s.p, s.file) > 0 {
			if paths := s.p.OwnPaths(); len(paths) > 0 {
				core.CommitPaths(s.p.Mem, "memory: finalize earlier sessions", paths...)
			}
		}
		s.p.AutoCommit()
		purgeSuperseded(s.p)
	})
	purgeOld(s.p.Spool, 14)
	autoSyncKick(s.p)
	verifyKick(s.p)
	cfg := s.cfg
	cfg.Briefing.MaxChars = s.p.Briefing.MaxChars
	briefing, _ := buildBriefing(core.ListProjectPages(s.p), cfg, s.p, launcherCLI())
	if notice := syncConflictNotice(s.p); notice != "" {
		briefing = strings.TrimSpace(notice + "\n\n" + briefing)
	}
	if notice := upkeepNotice(s.p); notice != "" {
		briefing = strings.TrimSpace(notice + "\n\n" + briefing)
	}
	return s.agent.Context(agent.Start, briefing)
}

// autoSyncKick starts `git-memory sync --auto` in the background when this checkout asked for automatic sync and none
// was started in the last few minutes. It never waits for it and never fails the hook.
func autoSyncKick(p *core.Project) {
	_ = core.CatchAll(func() {
		cfg := core.ReadAutoSync(p.Data)
		if cfg.Mode == "off" || !core.AutoSyncDue(p.Data, cfg.Minutes) || core.RemoteName(p.Mem) == "" {
			return
		}
		exe, err := os.Executable()
		if err != nil {
			return
		}
		core.AutoSyncClaim(p.Data) // before it starts: the hooks of the next minutes will not start another
		_ = core.SpawnDetached(p.Root, nil, exe, "sync", "--auto")
	})
}

// syncConflictNotice is the line for the briefing when the last automatic sync stopped on conflicts.
func syncConflictNotice(p *core.Project) string {
	st, ok := core.ReadSyncState(p.Data)
	if !ok {
		return ""
	}
	files := strings.Join(st.Files, ", ")
	msg := "Team memory: the last automatic sync with " + st.Upstream + " stopped on conflicts in " + files + ". Nothing was lost and the branch is as it was before. "
	if strings.HasSuffix(st.Resolver, "started") {
		return msg + "An agent was started to settle them; if they are still listed, run /memory-sync."
	}
	return msg + "Run /memory-sync to settle them."
}
