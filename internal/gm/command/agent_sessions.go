package command

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

const sessionsUsage = `usage: git-memory agent sessions [share|local] [--keep-days <n>]
       git-memory agent sessions prune [--older-than <days>] [--no-recap] [--dry-run]
       git-memory agent sessions archive <session id> --summary <text>

Chooses whether the session pages (what each agent session was asked, answered and touched) stay on this machine or travel
with the memory:
  local  the default. sessions/ is kept out of git: the pages are a local record of this checkout.
  share  sessions/ is committed with the memories, so git-memory sync carries it to the remote and every machine (yours or
         a teammate's) that has the memory can list it (git-memory list sessions) and read it (git-memory session <id>),
         for instance to carry on in another place or to /memory-recap it there.
The choice is the project's, in "shareSessions" of .git-memory.json (commit it with the project), so it applies to
everyone who works on the memory: a page holds the prompts and replies of a session (secrets are redacted, <private>
text is left out), and everyone who can read the remote can read them. Pages already shared stay in git's history if you
go back to local. Without arguments it shows what is set.

Housekeeping: a session page older than keepDays (90 by default, "sessions.keepDays" of .git-memory.json; 0 never) can be
pruned. Pruning replaces the page by a digest in archive/ (the same date folders and name): a few lines kept until you
remove them (git-memory rm archive/...). The archive follows the sessions: local unless they are shared.
  prune     recaps first, always: a page is only pruned once its session was recapped (its digest exists, written by
            /memory-prune after turning what lasts into memories). The ones not recapped are listed and left, exit 2.
            --no-recap prunes them anyway, with a digest made from the page itself (its outcome and first prompts).
            --older-than <days> prunes by that age instead of keepDays; --dry-run only shows what would happen.
  archive   writes the digest of one session from the summary a recap gave (what the session was about and what came
            of it, including what was not worth a memory). /memory-prune uses it; the page stays until prune.`

// AgentSessions is `git-memory agent sessions`: it shows or sets whether session pages are shared through git.
func AgentSessions(flags core.Flags, pos []string) {
	if flags.Has("help") {
		core.Fail("%s", sessionsUsage)
	}
	if len(pos) > 0 {
		switch pos[0] {
		case "prune":
			if len(pos) > 1 {
				core.Fail("%s", sessionsUsage)
			}
			sessionsPrune(flags)
			return
		case "archive":
			if len(pos) != 2 {
				core.Fail("%s", sessionsUsage)
			}
			sessionsArchive(flags, pos[1])
			return
		}
	}
	if len(pos) > 1 {
		core.Fail("%s", sessionsUsage)
	}
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	core.RequireMemoryRepo(p.Mem)
	changed := false
	if flags.Has("keep-days") {
		n, err := strconv.Atoi(flags.Str("keep-days"))
		if err != nil || n < 0 || n > 3650 {
			core.Fail("--keep-days needs a whole number from 0 to 3650")
		}
		core.SetSessionKeepDays(p.Mem, n)
		changed = true
	}
	if len(pos) == 1 {
		switch pos[0] {
		case "share":
			core.SetShareSessions(p.Mem, true)
		case "local":
			core.SetShareSessions(p.Mem, false)
		default:
			core.Fail("%s", sessionsUsage)
		}
		changed = true
	}
	share := core.ShareSessionsSetting(p.Mem)
	if changed {
		// the .gitignore follows the setting, and the pages written so far are committed when they are to be shared
		p = core.OpenProject(cwd)
		core.WithLock(p.Mem, func() {
			core.EnsureSessionsIgnored(p.Mem)
			if share {
				if paths := p.OwnPaths(); len(paths) > 0 {
					core.CommitPaths(p.Mem, "memory: share session pages", paths...)
				}
			}
		})
	}
	if share {
		out("sessions: shared (the pages in sessions/ are committed with the memories; git-memory sync carries them to the remote)")
	} else {
		out("sessions: local (the pages in sessions/ stay on this machine, out of git)")
	}
	if days := core.SessionKeepDays(p.Mem); days > 0 {
		out(fmt.Sprintf("session pages older than %d days can be pruned (/memory-prune, or git-memory agent sessions prune)", days))
	} else {
		out("session pages are never pruned by age (--keep-days sets it)")
	}
	if changed {
		out("written to " + core.RootFile + " in the project: commit it so the team shares the choice")
	}
}

// commitSessions commits what pruning or archiving changed, when the project shares its sessions; otherwise git ignores
// the sessions and the archive and there is nothing to commit.
func commitSessions(p *core.Project, message string) {
	if !p.ShareSessions {
		return
	}
	var paths []string
	for _, f := range []string{"sessions", core.ArchiveFolder} {
		if core.Exists(filepath.Join(p.Dir(), f)) {
			paths = append(paths, p.Rel(f))
		}
	}
	core.CommitPaths(p.Mem, message, paths...)
}

func openSessionsProject() *core.Project {
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	core.RequireMemoryRepo(p.Mem)
	return p
}

// sessionsArchive is `agent sessions archive <id> --summary <text>`: the digest of a recapped session.
func sessionsArchive(flags core.Flags, id string) {
	summary := strings.TrimSpace(flags.Str("summary"))
	if summary == "" {
		core.Fail("archive needs --summary <text>: what the session was about and what came of it (a recap writes it)")
	}
	p := openSessionsProject()
	si, ok := p.FindSession(id)
	if !ok {
		core.Fail("no single session page matches %q (git-memory list sessions shows the ids)", id)
	}
	core.WithLock(p.Mem, func() {
		rel := p.WriteDigest(si, core.Clean(summary, 4000), time.Now())
		commitSessions(p, "memory: digest of session "+core.RuneSlice(si.ID, 8))
		out("digest written: " + rel)
	})
}

// sessionsPrune is `agent sessions prune`: it replaces the old session pages by their digests, once they were recapped.
func sessionsPrune(flags core.Flags) {
	p := openSessionsProject()
	days := core.SessionKeepDays(p.Mem)
	if flags.Has("older-than") {
		n, err := strconv.Atoi(flags.Str("older-than"))
		if err != nil || n < 1 || n > 36500 {
			core.Fail("--older-than needs a whole number of days from 1 to 36500")
		}
		days = n
	}
	if days == 0 {
		core.Fail("sessions.keepDays is 0 (never prune): name an age with --older-than <days>")
	}
	noRecap, dry := flags.Has("no-recap"), flags.Has("dry-run")
	now := time.Now()
	due := p.SessionsOlderThan(days, now)
	if len(due) == 0 {
		out(fmt.Sprintf("nothing to prune: no session page is older than %d days", days))
		return
	}
	var ready, waiting []core.SessionInfo
	for _, si := range due {
		if si.Digest != "" || noRecap {
			ready = append(ready, si)
		} else {
			waiting = append(waiting, si)
		}
	}
	line := func(si core.SessionInfo) string {
		return "  " + si.When.Format("2006-01-02") + "  " + si.Agent + "  " + core.RuneSlice(si.ID, 8) + "  " + si.Page.Title
	}
	apply := func() {
		for _, si := range ready {
			if si.Digest == "" { // --no-recap: the digest is made from the page
				p.WriteDigest(si, "", now)
			}
			p.RemoveSessionPage(si)
		}
		if len(ready) > 0 {
			commitSessions(p, fmt.Sprintf("memory: prune %s", plural(len(ready), "session page", "session pages")))
		}
	}
	verb := "pruned"
	if dry {
		verb = "would be pruned"
	} else {
		core.WithLock(p.Mem, apply)
	}
	if len(ready) > 0 {
		out(fmt.Sprintf("%s %s (digests are in %s/):", plural(len(ready), "session page", "session pages"), verb, core.ArchiveFolder))
		for _, si := range ready {
			note := ""
			switch {
			case si.Digest != "" && si.Recaped:
				note = "  (recapped)"
			case si.Digest == "":
				note = "  (no recap: the digest is made from the page)"
			}
			out(line(si) + note)
		}
	}
	if len(waiting) > 0 {
		out(fmt.Sprintf("%s must be recapped first (nothing is lost this way: what lasts becomes memories, the rest goes in the digest):", plural(len(waiting), "session page", "session pages")))
		for _, si := range waiting {
			out(line(si))
		}
		out("run /memory-prune in your agent to recap them and prune, or prune them as they are with --no-recap")
		if !dry {
			os.Exit(2)
		}
	}
}
