package hook

import (
	"regexp"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

// syncOffNotice is what the user is told while automatic sync is off.
const syncOffNotice = "git-memory: automatic sync is off, so the team's memory is not being pulled and yours is not shared. " +
	"Run /memory-sync (or git-memory sync) when you want it, or git-memory agent autosync pull to turn it on."

// gmCommand matches a shell command that runs the git-memory CLI: the launcher (./.git/git-memory/gm, also by
// $CLAUDE_PROJECT_DIR) or git-memory itself, as a command word (at the start, or after ; & | or a subshell), so a path
// that merely contains the name (cp bin/git-memory ..., cd git-memory) is not one. Its arguments are group 1.
var gmCommand = regexp.MustCompile(`(?:^|[;&|(]|\$\()\s*(?:\./|"?\$CLAUDE_PROJECT_DIR/)?(?:[^\s;&|"']*\.git/git-memory/gm|git-memory)"?(?:\s+([^;&|)]*))?`)

// gmMutations are the git-memory (and git) commands that change the memory: they write pages, move them or commit them.
// Reading it (list, grep, show, log, doctor, session...) and changing its settings (agent ...) do not.
var gmMutations = map[string]bool{
	"add": true, "commit": true, "mv": true, "rm": true, "restore": true, "reset": true, "revert": true,
	"cherry-pick": true, "merge": true, "rebase": true, "apply": true, "am": true, "stash": true,
	"promote": true, "demote": true, "kind": true, "supersede": true, "keep": true,
}

// gmSubcommand is the command a git-memory command line runs, past git's own global options (-C <dir>, -c <k=v>, ...).
func gmSubcommand(args []string) (sub string, rest []string) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-C" || a == "-c" || a == "--git-dir" || a == "--work-tree":
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return a, args[i+1:]
		}
	}
	return "", nil
}

// ownsMemoryPath says whether a project-relative file is a page (or other shared file) of the memory repository: under
// .git-memory/, but not the local session pages or the links to the agents' folders.
func ownsMemoryPath(rel string) bool {
	rest, ok := strings.CutPrefix(rel, core.MemoryFolder+"/")
	if !ok {
		return false
	}
	for _, local := range []string{"sessions/", "archive/", "agent/", ".git/"} {
		if strings.HasPrefix(rest, local) || strings.Contains(rest, "/"+local) {
			return false
		}
	}
	return true
}

// turnLeftMemoryUnshared says whether the turn changed the memory and did not share it afterwards. The turn is every
// call the model made since the prompt, whoever made it: the main agent and the subagents it started, which report to
// the same session. A change is a git-memory command that writes (add, commit, promote, kind, rm...) or an edit of a page
// under .git-memory/; a failed one changed nothing. A sync (or turning autosync on) after the last change shares it, or
// has taken it over, so the notice would be wrong.
func turnLeftMemoryUnshared(events []core.Event) bool {
	start := 0
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Ev == "prompt" {
			start = i + 1
			break
		}
	}
	unshared := false
	for _, e := range events[start:] {
		if e.Ev != "tool" || e.Failed {
			continue
		}
		for _, f := range e.Files {
			if ownsMemoryPath(f) {
				unshared = true
			}
		}
		for _, m := range gmCommand.FindAllStringSubmatch(e.Command, -1) {
			args := strings.Fields(m[1])
			sub, rest := gmSubcommand(args)
			switch {
			case sub == "sync" || (sub == "agent" && len(rest) > 0 && rest[0] == "autosync"):
				unshared = false
			case gmMutations[sub]:
				unshared = true
			}
		}
	}
	return unshared
}

// syncAlert is the line shown to the user at the end of a turn in which the memory was changed, while automatic sync is
// off and there is a remote to sync with: that is when something new exists only on this machine and the user should
// know it is not being shared (without a remote there is nothing to alert about, and the turns that only read memory, or
// never touch it, stay quiet). It goes to the user, not to the model, and only for the agents that can show one (see
// agent.Agent.Notice).
func (s *session) syncAlert() any {
	if s.agent.Notice == nil || core.ReadAutoSync(s.p.Data).Mode != "off" || core.RemoteName(s.p.Mem) == "" {
		return nil
	}
	if !turnLeftMemoryUnshared(readEvents(s.file)) {
		return nil
	}
	return s.agent.Notice(syncOffNotice)
}
