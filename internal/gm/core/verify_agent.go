package core

import (
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// StartVerifier starts Claude Code, headless, to check the pages that are due. Nobody is there to answer: the agent runs
// with GIT_MEMORY_UNATTENDED (its own hooks do nothing), may read the code and run the project's CLI, and supersedes only
// what is clearly no longer true. It reports whether one was started; without Claude Code on PATH nothing is.
func StartVerifier(p *Project, due []*Page, now time.Time) bool {
	if len(due) == 0 {
		return false
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		return false
	}
	cli := "./" + Slash(relOr(p.Root, filepath.Join(p.Data, WrapperName())))
	var list, paths []string
	for _, pg := range due {
		list = append(list, "- "+pg.Repo+" ("+pg.Kind+"): "+pg.Title)
		paths = append(paths, pg.Repo)
	}
	prompt := "git-memory is checking that what it remembers is still true. Run the /memory-verify skill (its instructions are in " +
		".claude/skills/memory-verify/SKILL.md: read that file if the command is not available), unattended, for exactly these pages " +
		"(read each with `" + cli + " show HEAD:<path>`):\n" + strings.Join(list, "\n") + "\n" +
		"Nobody is here to answer questions. Supersede a page (`" + cli + " supersede <path> --auto --reason \"<one line: what contradicts it>\"`, " +
		"`--by <path>` when a newer page replaces it) only when the code or a newer memory clearly shows it is no longer true; " +
		"if you are in any doubt leave it as it is. Never delete or edit a page, and change nothing else."
	tools := "Bash(" + cli + " *),Read,Grep,Glob"
	MarkVerified(p.Data, paths, now) // before it starts: the next check looks at other pages
	VerifyClaim(p.Data)
	return SpawnDetached(p.Root, []string{"GIT_MEMORY_UNATTENDED=1"}, claude, "-p", prompt, "--allowedTools", tools) == nil
}

func relOr(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return r
	}
	return p
}
