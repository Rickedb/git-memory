// Package gm is the git-memory command line: routing to git, the help, and dispatching its own commands. The commands
// are in package command, the agent hooks in package hook, and the memory repository and pages in package core.
package gm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/command"
	"github.com/Rickedb/git-memory/internal/gm/core"
	"github.com/Rickedb/git-memory/internal/gm/hook"
)

// Version is the version of git-memory: 0.0.1 until the first release. A release build can set it:
// go build -ldflags "-X github.com/Rickedb/git-memory/internal/gm.Version=v1.2.3" (a leading "v", as in a git tag, is not shown).
var Version = "0.0.1"

func displayVersion() string { return strings.TrimPrefix(Version, "v") }

const helpText = `git-memory: git, pointed at your memory repository

  git-memory <git command> [args...]
      runs  git <git command> [args...]  inside the memory repository: the .git-memory folder of the folder you are
      in (the project's root, where agent init was run). Nothing is searched for: be in the folder that has it.
      Anything git understands works, and nothing is renamed:
        git-memory add . && git-memory commit -m "note about retries"
        git-memory log --oneline          git-memory grep -n -i "retry"
        git-memory remote add origin <url> && git-memory push
      Without one, git-memory says so and changes nothing: only init, clone and agent init create it.

  git-memory init            git init, here: creates the .git-memory folder in the current folder (kept out of the
                             project's git status). Also the way to use a .git-memory that already has files in it.
  git-memory clone <url>     use an existing memory repository: clones it into .git-memory in the current folder

git-memory keeps eleven words for itself, all unknown to git:

  git-memory doctor [--report]
                             the version, and the health of the memory repository and of the project you are in:
                             where everything is, the agents' own memories it finds (Claude Code, Copilot), whether
                             the hooks are wired, recent activity, errors.
                             Exits 1 when something is broken (--report: always 0).
  git-memory list [repo|claude|copilot]...
                             every memory there is for this project, grouped by where it lives: the memory
                             repository (this project's and the global ones), Claude Code's own memory and Copilot's.
                             Each row ends with the name promote takes.
  git-memory promote <source>... --to project|scope|global
                             copy or move memories into this project's folder or the global one. A <source> is a page
                             of the memory repository (moved), or an agent's own memory (claude:<file>, copilot:<file>,
                             copilot-user:<file>) or any markdown file (copied; the original stays where it is).
  git-memory demote <page>... [--to project|scope]
                             the opposite: narrow a global memory to this project (moves it from global/ to the
                             project's folder).
  git-memory sync [--no-push] | --continue | --abort
                             share your memory with the team: fetches the remote, merges the default branch (main)
                             into your branch (named after your git user name and a short hash of your email, the one your commits go to) and
                             pushes it to main. A conflict stops the merge: resolve the files, git-memory add
                             them, git-memory sync --continue. (The /memory-sync command settles them for you.)
  git-memory session [<id>|<file>] [--full] [--max-chars <n>]
                             print what was said in one agent session (the current one, one by id, or a transcript or
                             session page by file): prompts and replies in order, then files and commands. Tool output
                             is left out, secrets redacted. It feeds /memory-recap. list sessions shows the ids.
  git-memory kind [<name> <description>]
                             add a kind of memory next to decision, procedure, fact and note: a name and one line
                             saying what belongs in it (git-memory kind preference How the team wants things done).
                             The description is what agents read to file a new memory under the right kind, and
                             #<name> at the start of a prompt line saves one of it. Alone, lists the kinds.
  git-memory supersede <page> [--reason <text>] [--by <page>]
                             retire a memory that is no longer true (status: superseded, with the day and the reason).
                             It leaves briefings and recall, and is removed after keepDays (30) unless kept.
  git-memory keep <page>     bring a superseded page back and mark it kept: the automatic check leaves it alone.
  git-memory verify          the upkeep: removes the pages superseded for more than keepDays and lists the ones due to
                             be checked against the code (/memory-verify does the checking in your session; the
                             hooks do it in the background with Claude Code, at most every 7 days: --auto).
  git-memory agent init <claude|copilot|codex|cursor|gemini|all>... [--root <folder>] [--scope <name>|--no-scope] [--no-commands] [--no-instructions]
                             wire the project in the current directory for the agents you name (all = every
                             agent; naming none is an error): creates its .git-memory (if missing), and for each agent its hooks (session
                             capture, briefing, recall), slash commands and instructions file. --root names
                             the folder of the memory repository that holds the memories (written to the
                             project's .git-memory.json, which you commit with the project; default: the
                             repository's top). --scope chooses the scope
                             (a part of the project, e.g. a module) this checkout reads and writes: the others
                             stay in the repository, unread (local to the checkout, never committed).
                             Adds nothing to the project's tracked files but .git-memory.json: it gets the settings it lacks, with their defaults (and the root when --root is given).
  git-memory agent scope [<name>|--clear]
                             choose the scope (a part of the project, e.g. a module) this checkout works in, or
                             show it. Only its memories, the project's and the global ones are read; the others
                             stay in the repository, unread. A prompt can read beyond it ("across all scopes").
  git-memory agent link [<agent>...] [--remove]
                             make the agent/ links to the agents' own memory folders again (agent init made them):
                             a new link where an agent's folder appeared, a changed one replaced, a dead one removed.
                             Without names, the agents this project is wired for. --remove deletes them.
  git-memory agent autosync [off|pull|push] [--minutes <n>] [--resolve|--no-resolve]
                             let the agents' hooks sync the memory in the background: pull (fetch, merge the team's work
                             in) or push (and share yours), at most every n minutes (15). A conflict is taken back and
                             reported in the next briefing; --resolve starts a headless Claude Code to settle it.
                             Local to this checkout; pull is the default, off
                             shows a reminder at the end of a turn that changed the memory.
  git-memory agent verify [on|off] [--keep-days <n>] [--every-days <n>]
                             turn the automatic upkeep on or off for the project (.git-memory.json, committed with it)
                             and set how long a superseded page stays (30 days) and how often pages are checked (7).
  git-memory agent sessions [share|local]
                             keep the session pages out of git (local, the default) or commit them with the memories
                             (share) so git-memory sync carries them to every machine that has the memory, where
                             list sessions shows them and session <id> reads them. The choice is the project's
                             (.git-memory.json, committed with it): everyone who reads the remote can read the pages.
  git-memory agent sessions prune [--older-than <days>] [--no-recap] [--dry-run]
                             housekeeping: replace session pages older than sessions.keepDays (90) by a short digest in
                             archive/. A recap always comes first (/memory-prune does it: what lasts becomes memories,
                             the rest goes in the digest); a page not recapped is left and listed (exit 2) unless you
                             pass --no-recap, which makes the digest from the page itself.
  git-memory agent sessions archive <id> --summary <text>
                             write the digest of one recapped session (what /memory-prune uses)
  git-memory agent hook <agent> <event>    the hook entry point (reads the event payload on stdin)
  git-memory agent version

Layout inside the memory repository:  {memories,core,sessions,scopes/<scope>/memories}/   global/{memories}/
  (at its top, or inside the folder named by "root" in the project's .git-memory.json)
There is nothing to configure: the .git-memory folder you are in is the setting, as .git is for git.
`

func out(a ...any) { fmt.Println(a...) }

// ---- routing ----------------------------------------------------------------------------------------------------

// ownWords are the words git-memory keeps for itself. Git has no such commands (a test checks them against
// `git help -a`), so nothing a user types for git is ever intercepted.
const agentWord = "agent"

var ownWords = []string{agentWord, "doctor", "list", "promote", "demote", "sync", "session", "kind", "supersede", "keep", "verify"}

// optionsWithValue are git's global options whose value is the next argument.
var optionsWithValue = map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true}

// subcommandOf finds the git subcommand in args: the first argument that is not a global option or an option's value.
func subcommandOf(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			return a
		}
		if optionsWithValue[a] {
			i++
		}
	}
	return ""
}

// route runs `git <args>` inside the memory repository and returns git's exit code.
func route(args []string) int {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		fmt.Fprintln(os.Stderr, "git-memory: git was not found on PATH")
		return 127
	}
	cwd, _ := os.Getwd()
	mem := core.MemoryDirFor(cwd)
	sub := subcommandOf(args)
	switch sub {
	case "":
		// only options (git --version, git --help, ...): no repository involved
		return execGit(gitPath, args)
	case "help", "version":
		return execGit(gitPath, args)
	case "clone":
		// clone INTO a .git-memory folder here: it must be missing or empty, and the destination is not the user's to give
		here := filepath.Join(cwd, core.MemoryFolder)
		if core.IsMemoryRepo(here) || !core.DirIsEmpty(here) {
			fmt.Fprintf(os.Stderr, "git-memory: %s already exists and is not empty; move it aside first, or work with it directly (git-memory log, git-memory pull)\n", here)
			return 1
		}
		excludeFromProject(cwd)
		return execGit(gitPath, append(append([]string{}, args...), here))
	case "init":
		// init means here, as for git: a .git-memory folder in the current folder
		mem = filepath.Join(cwd, core.MemoryFolder)
		mkdirAllQuiet(mem)
		core.IgnoreSessions(mem)
		excludeFromProject(cwd)
		if !hasInitialBranch(args) {
			args = append(append([]string{}, args...), "-b", "main") // and no hint about git's default branch name
		}
	default:
		if err := core.Catch(func() { core.RequireMemoryRepo(mem) }); err != nil {
			fmt.Fprintf(os.Stderr, "git-memory: %v\n", err)
			return 1
		}
	}
	return execGit(gitPath, append([]string{"-C", mem}, args...))
}

func mkdirAllQuiet(p string) { _ = os.MkdirAll(p, 0o755) }

func hasInitialBranch(args []string) bool {
	for _, a := range args {
		if a == "-b" || strings.HasPrefix(a, "--initial-branch") || strings.HasPrefix(a, "-b") && len(a) > 2 {
			return true
		}
	}
	return false
}

// excludeFromProject keeps a .git-memory folder made inside a project out of that project's `git status`, without
// touching its .gitignore (.git/info/exclude). Nothing happens outside a git project.
func excludeFromProject(dir string) {
	_ = core.Catch(func() {
		loc := core.Locate(dir)
		if rel, err := filepath.Rel(loc.Root, filepath.Join(dir, core.MemoryFolder)); err == nil && !strings.HasPrefix(rel, "..") {
			core.ExcludeLocally(loc, "/"+core.Slash(rel)+"/")
		}
	})
}

// ---- the agent commands -----------------------------------------------------------------------------------------

func runAgent(args []string) int {
	if len(args) == 0 {
		out(helpText)
		return 0
	}
	flags, pos := core.ParseArgs(args[1:])
	switch args[0] {
	case "init":
		command.AgentInit(flags, pos)
	case "scope":
		command.AgentScope(flags, pos)
	case "link":
		return command.AgentLink(flags, pos)
	case "autosync":
		command.AgentAutosync(flags, pos)
	case "verify":
		command.AgentVerify(flags, pos)
	case "sessions":
		command.AgentSessions(flags, pos)
	case "hook":
		var agent, event string
		if len(pos) > 0 {
			agent = pos[0]
		}
		if len(pos) > 1 {
			event = pos[1]
		}
		hook.Run(agent, event)
	case "version":
		out("git-memory " + displayVersion())
	default:
		core.Fail(`unknown command "%s %s" (try: %s init | scope | link | autosync | verify | sessions | hook | version)`, agentWord, args[0], agentWord)
	}
	return 0
}

// Main runs the CLI and returns the process exit code.
func Main(args []string) (code int) {
	defer func() {
		if r := recover(); r != nil {
			if f, ok := r.(core.Failure); ok {
				fmt.Fprintf(os.Stderr, "git-memory: %s\n", f.Msg)
			} else {
				fmt.Fprintf(os.Stderr, "git-memory: internal error: %v\n", r)
			}
			code = 1
		}
	}()
	switch {
	case len(args) == 0:
		out(helpText)
		return 0
	case args[0] == agentWord:
		return runAgent(args[1:])
	case args[0] == "doctor":
		flags, _ := core.ParseArgs(args[1:])
		return command.Doctor(flags, displayVersion())
	case args[0] == "list":
		flags, pos := core.ParseArgs(args[1:])
		return command.List(flags, pos)
	case args[0] == "promote":
		flags, pos := core.ParseArgs(args[1:])
		return command.Promote(flags, pos)
	case args[0] == "demote":
		flags, pos := core.ParseArgs(args[1:])
		return command.Demote(flags, pos)
	case args[0] == "session":
		flags, pos := core.ParseArgs(args[1:])
		return command.Session(flags, pos)
	case args[0] == "kind":
		flags, pos := core.ParseArgs(args[1:])
		return command.Kind(flags, pos)
	case args[0] == "supersede":
		flags, pos := core.ParseArgs(args[1:])
		return command.Supersede(flags, pos)
	case args[0] == "keep":
		flags, pos := core.ParseArgs(args[1:])
		return command.Keep(flags, pos)
	case args[0] == "verify":
		flags, pos := core.ParseArgs(args[1:])
		return command.Verify(flags, pos)
	case args[0] == "sync":
		flags, pos := core.ParseArgs(args[1:])
		return command.Sync(flags, pos)
	case args[0] == "hook" && len(args) > 2 && (args[1] == "claude" || args[1] == "copilot"):
		// The hook entry point of earlier development builds (hook files written by an older `init`). `git hook` only knows `run`,
		// so these two agent names cannot be a git command; keeping them stops old projects' hooks from failing.
		hook.Run(args[1], args[2])
		return 0
	}
	return route(args)
}
