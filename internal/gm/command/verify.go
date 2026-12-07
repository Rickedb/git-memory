package command

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

const supersedeUsage = `usage: git-memory supersede <page> [--reason <text>] [--by <page>] [--auto]

Retires a memory that is no longer true: its frontmatter gets status: superseded, the day (superseded_at), the reason and,
when one replaces it, the page that does (superseded_by). It stays in git and leaves briefings and recall; once it has
been superseded for more than the project's keepDays (30 by default) it is removed (git-memory agent verify). To bring it
back: git-memory keep <page>.

--auto marks it as done by the automatic check: the next prompt says so, and a page a person chose to keep is refused.`

// Supersede retires a page and commits it.
func Supersede(flags core.Flags, pos []string) int {
	if len(pos) != 1 || flags.Has("help") {
		core.Fail("%s", supersedeUsage)
	}
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	core.RequireMemoryRepo(p.Mem)
	core.WithLock(p.Mem, func() {
		rel := resolveMemory(p, pos[0])
		pg, file := readMemory(p, rel)
		if pg.Status == "superseded" {
			out(rel + " is already superseded")
			return
		}
		if flags.Has("auto") && pg.Meta.Str("kept") != "" {
			core.Fail("%s was kept by a person on %s: it is not superseded automatically (git-memory supersede %s, without --auto, does it)", rel, pg.Meta.Str("kept"), rel)
		}
		now := time.Now()
		pg.Meta.Set("status", "superseded").Set("superseded_at", core.Today(now))
		reason := core.OneLine(flags.Str("reason"), 300)
		if reason != "" {
			pg.Meta.Set("superseded_reason", reason)
		}
		by := ""
		if flags.Has("by") {
			by = resolveMemory(p, flags.Str("by"))
			pg.Meta.Set("superseded_by", by)
		}
		if flags.Has("auto") {
			pg.Meta.Set("superseded_auto", "true")
		}
		core.WriteFile(file, core.SerializePage(pg.Meta, pg.Body))
		core.CommitPaths(p.Mem, "memory: supersede "+pg.Title, rel)
		if flags.Has("auto") {
			core.RecordUpkeep(p.Data, core.Upkeep{Action: "superseded", Path: rel, Title: pg.Title, Reason: reason, By: by, At: core.Iso(now)})
		}
		out("superseded " + rel)
	})
	return 0
}

const keepUsage = `usage: git-memory keep <page>

Keeps a memory: a superseded page becomes active again (the superseded_* lines are removed), and the page is marked kept:
<today>, which tells the automatic check to leave it alone: it is never superseded automatically, and it is not removed.
It is the answer to a page that was superseded by mistake, or that you still want.`

// Keep brings a page back and protects it from the automatic check.
func Keep(flags core.Flags, pos []string) int {
	if len(pos) != 1 || flags.Has("help") {
		core.Fail("%s", keepUsage)
	}
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	core.RequireMemoryRepo(p.Mem)
	core.WithLock(p.Mem, func() {
		rel := resolveMemory(p, pos[0])
		pg, file := readMemory(p, rel)
		for _, k := range []string{"superseded_at", "superseded_reason", "superseded_by", "superseded_auto"} {
			pg.Meta.Delete(k)
		}
		pg.Meta.Set("status", "active").Set("kept", core.Today(time.Now()))
		core.WriteFile(file, core.SerializePage(pg.Meta, pg.Body))
		core.CommitPaths(p.Mem, "memory: keep "+pg.Title, rel)
		out("kept " + rel)
	})
	return 0
}

// resolveMemory finds a page of the memory repository by its path or part of it, only the ones that are memories.
func resolveMemory(p *core.Project, arg string) string {
	src := resolveSource(p, arg, func(path string) bool { _, ok := folderOf(p, path); return ok })
	if src.repoPath == "" {
		core.Fail("%s is not a page of the memory repository", arg)
	}
	if _, ok := folderOf(p, src.repoPath); !ok {
		core.Fail("%s is not a memory page", src.repoPath)
	}
	return src.repoPath
}

func readMemory(p *core.Project, rel string) (*core.Page, string) {
	file := filepath.Join(p.Mem, filepath.FromSlash(rel))
	text, ok := core.ReadFileTry(file)
	if !ok {
		core.Fail("cannot read %s", rel)
	}
	pg := core.ParsePage(text, rel, "")
	pg.Repo = rel
	return pg, file
}

const verifyUsage = `usage: git-memory verify [--auto]

The upkeep of the memory, which the agents' hooks also do by themselves (settings: git-memory agent verify):
  - removes the pages that have been superseded for more than keepDays (30 by default); they stay in git's history;
  - lists the active pages that have not been checked for everyDays (7 by default): decisions, procedures, facts and the
    kinds the project added, not notes, pinned pages, global ones or pages a person chose to keep.
Checking a page against the code and the other memories takes an agent: /memory-verify does it in your session. With --auto
(what the hooks start, in the background) it starts Claude Code, headless, for the pages that are due; it supersedes only
what the code or a newer memory clearly contradicts (git-memory supersede --auto) and the next prompt says what it did.
That uses your Claude Code account (tokens), once every everyDays days at most. Without Claude Code on PATH nothing is checked.`

// Verify is the upkeep: removal of old superseded pages, and the list (or, with --auto, the headless check) of the pages
// due to be checked.
func Verify(flags core.Flags, pos []string) int {
	if len(pos) > 0 || flags.Has("help") {
		core.Fail("%s", verifyUsage)
	}
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	core.RequireMemoryRepo(p.Mem)
	cfg := core.ReadVerifyConfig(p.Mem)
	now := time.Now()
	if !cfg.Enabled && flags.Has("auto") {
		return 0
	}
	if !cfg.Enabled {
		out("automatic upkeep is off for this project (git-memory agent verify on turns it on); listing what a check would look at:")
	} else {
		core.WithLock(p.Mem, func() {
			for _, pg := range p.PurgeSuperseded(cfg, now) {
				out("removed " + pg.Repo + " (superseded for over " + strconv.Itoa(cfg.KeepDays) + " days; it stays in git's history)")
			}
		})
	}
	due := p.PagesToVerify(cfg, now)
	if flags.Has("auto") {
		return verifyAuto(p, due)
	}
	if len(due) == 0 {
		out("no page is due to be checked")
		return 0
	}
	out("pages to check (not checked for " + strconv.Itoa(cfg.EveryDays) + " days):")
	for _, pg := range due {
		out("  " + pg.Repo + "   [" + pg.Kind + "] " + pg.Title)
	}
	return 0
}

// verifyAuto starts the headless check for the pages that are due (see core.StartVerifier). Anything that goes wrong is
// written to the error log, never to the agent.
func verifyAuto(p *core.Project, due []*core.Page) int {
	if err := core.Catch(func() { core.StartVerifier(p, due, time.Now()) }); err != nil {
		core.LogError(p.Data, fmt.Errorf("verify: %v", err))
	}
	return 0
}

const verifySettingUsage = `usage: git-memory agent verify [on|off] [--keep-days <n>] [--every-days <n>]

Shows or sets how the memory looks after itself. The settings are the project's, in "verify" of .git-memory.json (commit it
with the project), so the whole team shares them:
  on|off          the automatic upkeep: removing pages that were superseded long ago and, with Claude Code installed,
                  checking pages against the code in the background and superseding the ones that are no longer true.
                  Whatever it does, the next prompt says so, and "git-memory keep <page>" undoes a page. On by default.
  --keep-days n   how long a superseded page stays before it is removed (30 by default; 0 never removes).
  --every-days n  how often the pages are checked again (7 by default).`

// AgentVerify shows or sets the upkeep settings.
func AgentVerify(flags core.Flags, pos []string) {
	if len(pos) > 1 || flags.Has("help") {
		core.Fail("%s", verifySettingUsage)
	}
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	core.RequireMemoryRepo(p.Mem)
	cfg := core.ReadVerifyConfig(p.Mem)
	changed := false
	if len(pos) == 1 {
		switch pos[0] {
		case "on":
			cfg.Enabled = true
		case "off":
			cfg.Enabled = false
		default:
			core.Fail("%s", verifySettingUsage)
		}
		changed = true
	}
	if flags.Has("keep-days") {
		n, err := strconv.Atoi(flags.Str("keep-days"))
		if err != nil || n < 0 || n > 3650 {
			core.Fail("--keep-days needs a whole number from 0 to 3650")
		}
		cfg.KeepDays, changed = n, true
	}
	if flags.Has("every-days") {
		n, err := strconv.Atoi(flags.Str("every-days"))
		if err != nil || n < 1 || n > 365 {
			core.Fail("--every-days needs a whole number from 1 to 365")
		}
		cfg.EveryDays, changed = n, true
	}
	if changed {
		core.SetVerifyConfig(p.Mem, cfg)
	}
	state := "off"
	if cfg.Enabled {
		state = "on"
	}
	keep := "never removed"
	if cfg.KeepDays > 0 {
		keep = "removed after " + strconv.Itoa(cfg.KeepDays) + " days"
	}
	out("upkeep: " + state + "; superseded pages are " + keep + "; pages are checked every " + strconv.Itoa(cfg.EveryDays) + " days")
	if changed {
		out("written to " + core.RootFile + " in the project: commit it so the team shares it")
	}
}
