package command

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/core"
	"github.com/Rickedb/git-memory/internal/gm/hook"
	"github.com/Rickedb/git-memory/internal/gm/hook/agent"
)

// The agents keep memories of their own. git-memory finds them where the agents write them, in place and without any
// setting, so `doctor` can list them and `promote` can copy one into the memory repository:
//
//	claude        <claude config>/projects/<this project>/memory   (Claude Code's auto memory for this project)
//	copilot       VS Code Copilot Chat's memory for this workspace
//	copilot-user  VS Code Copilot Chat's user-level memory (follows you across workspaces)
//
// They are only ever read: nothing is written into or moved out of those folders. `agent init` links them, one symlink per
// agent, into the memory root folder's agent/ folder (see linkAgentSources), so they can be browsed beside the project's own
// memories. The links are local to the machine and git-ignored.

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// claudeProjectDir is everything Claude Code keeps for the project at root: its chats (one .jsonl each, and a folder of
// subagent and tool results beside it) and the auto memory folder.
func claudeProjectDir(root string) string { return filepath.Dir(claudeMemoryDir(root)) }

// claudeMemoryDir is where Claude Code keeps its auto memory for the project at root: the project path with every
// non-alphanumeric character turned into a dash, under <config dir>/projects/.
func claudeMemoryDir(root string) string {
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".claude")
	}
	return filepath.Join(cfg, "projects", nonAlnum.ReplaceAllString(root, "-"), "memory")
}

// copilotApps are the VS Code flavours whose user data folder is searched.
var copilotApps = []string{"Code", "Code - Insiders", "VSCodium"}

// findFold finds the child of dir named like name, ignoring case (extension folders differ in capitalisation).
func findFold(dir, name string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// copilotFolders are the folders of VS Code's Copilot Chat that belong to the user and to one workspace.
type copilotFolders struct {
	UserMemory, WorkspaceMemory string // the memory folders (what `promote` reads)
	UserData, WorkspaceData     string // everything Copilot keeps there: memory, chat sessions, ... (what `agent link` links)
}

// copilotDirs finds Copilot Chat's folders: the user-level ones, and the ones of the VS Code workspace that is this
// project (matched through the workspace.json VS Code keeps in each workspaceStorage folder).
func copilotDirs(root string) (found copilotFolders) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return found
	}
	for _, app := range copilotApps {
		userData := filepath.Join(cfg, app, "User")
		if found.UserMemory == "" {
			if d := findFold(filepath.Join(userData, "globalStorage"), "github.copilot-chat"); d != "" {
				if m := findFold(filepath.Join(d, "memory-tool"), "memories"); m != "" {
					found.UserMemory, found.UserData = m, d
				}
			}
		}
		if found.WorkspaceMemory != "" {
			continue
		}
		wsRoot := filepath.Join(userData, "workspaceStorage")
		entries, _ := os.ReadDir(wsRoot)
		for _, e := range entries {
			raw := core.ReadJSON(filepath.Join(wsRoot, e.Name(), "workspace.json"))
			folder, _ := raw["folder"].(string)
			if !sameFolder(folder, root) {
				continue
			}
			if d := findFold(filepath.Join(wsRoot, e.Name()), "github.copilot-chat"); d != "" {
				if m := findFold(filepath.Join(d, "memory-tool"), "memories"); m != "" {
					found.WorkspaceMemory, found.WorkspaceData = m, filepath.Join(wsRoot, e.Name())
					break
				}
			}
		}
	}
	return found
}

// sameFolder compares a workspace.json `folder` (a file:// URI) with a project root.
func sameFolder(uri, root string) bool {
	if !strings.HasPrefix(uri, "file://") {
		return false
	}
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}
	p := filepath.FromSlash(u.Path)
	if len(p) > 2 && p[0] == filepath.Separator && p[2] == ':' { // /c:/Users/x on Windows
		p = p[1:]
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(p), filepath.Clean(root))
	}
	return filepath.Clean(p) == filepath.Clean(root)
}

// kindFromType maps the memory types agents use (Claude: user, feedback, project, reference) onto git-memory's kinds.
// Feedback is guidance on how to work, which is what a decision is here; the rest are facts.
func kindFromType(t string) string {
	switch strings.ToLower(t) {
	case "feedback":
		return "decision"
	case "user", "project", "reference":
		return "fact"
	}
	if core.IsBuiltinKind(strings.ToLower(t)) {
		return strings.ToLower(t)
	}
	return "note"
}

// agentSource is one place an agent keeps its memories.
type agentSource struct {
	Name  string // claude | copilot | copilot-user: also the prefix `promote` accepts (claude:<file>)
	Label string // for people
	Dir   string // "" when not found
}

var agentSourceNames = []string{"claude", "copilot", "copilot-user"}

func isAgentSource(name string) bool { return core.Contains(agentSourceNames, name) }

// agentSources looks for the agents' memory folders. root is the project's working tree; with "" only the folders that
// do not depend on a project (Copilot's user-level one) can be found.
func agentSources(root string) []agentSource {
	claude := ""
	if root != "" {
		claude = claudeMemoryDir(root)
	}
	cp := copilotDirs(root)
	list := []agentSource{
		{"claude", "Claude Code memory", claude},
		{"copilot", "Copilot memory (this workspace)", cp.WorkspaceMemory},
		{"copilot-user", "Copilot memory (user)", cp.UserMemory},
	}
	for i := range list {
		if list[i].Dir != "" && !core.Exists(list[i].Dir) {
			list[i].Dir = ""
		}
	}
	return list
}

// Files lists the markdown memories in the folder, relative to it (Claude's MEMORY.md is its own index, not a memory).
func (s agentSource) Files() []string {
	var out []string
	if s.Dir == "" {
		return nil
	}
	_ = filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			if rel, rerr := filepath.Rel(s.Dir, p); rerr == nil && rel != "MEMORY.md" {
				out = append(out, core.Slash(rel))
			}
		}
		return nil
	})
	return out
}

// agentLinksFolder is the folder of the memory root folder that holds the links to the agents' own memories.
const agentLinksFolder = "agent"

// linkNames are the links that belong to an agent: its name, and Copilot's user-level one with it.
func linkNames(agents []agent.Agent) []string {
	var names []string
	for _, n := range agentSourceNames {
		for _, a := range agents {
			if n == a.Name || (n == "copilot-user" && a.Name == "copilot") {
				names = append(names, n)
				break
			}
		}
	}
	return names
}

// isLink is true for what makeLink makes: a symbolic link, or on Windows a directory junction (Go 1.23 and later report a
// junction as an irregular file whose target Readlink still reads, earlier ones as a symlink).
func isLink(link string, fi os.FileInfo) bool {
	if fi.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if runtime.GOOS == "windows" && fi.Mode()&os.ModeIrregular != 0 {
		_, err := os.Readlink(link)
		return err == nil
	}
	return false
}

// makeLink makes link point at the folder target: a symbolic link, except on Windows, where a symbolic link needs an
// administrator or Developer Mode and a directory junction (cmd's mklink /J) needs neither. A junction is made only
// for a folder that exists, on a local drive: the agents' memory folders are both.
func makeLink(target, link string) error {
	if runtime.GOOS != "windows" {
		return os.Symlink(target, link)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// sameTarget compares a link's target with the folder it should point at (Windows paths differ in case and slashes).
func sameTarget(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// linkAgentSources makes <memory root folder>/agent/<name> a symlink to everything each wired agent keeps for this project
// (claude, copilot, copilot-user), for the ones found: its chats, its memory, the results of its tools. Claude Code's folder
// is made on first use and its path is known, so its link is made at once and starts to work then. A link that points elsewhere is replaced, a link whose agent
// folder is gone (and is not Claude Code's) is removed, and anything at that path that is not a link is left alone.
// remove undoes it: the links of those agents are deleted. It returns what it did, a line each, and whether something
// could not be done: a machine that cannot make symlinks (Windows without developer mode or an elevated shell) gets a
// note saying so, and `agent init` goes on.
func linkAgentSources(mem, rootFolder, projectRoot string, agents []agent.Agent, remove bool) (lines []string, failed bool) {
	dir := filepath.Join(mem, filepath.FromSlash(rootFolder), agentLinksFolder)
	// what is linked is everything an agent keeps for the project, not only its memory: the chats and their results sit
	// beside it (Claude Code: projects/<project>/, with memory/ inside; Copilot: the workspace's storage folder, and the
	// user-level Copilot Chat folder).
	targets := map[string]string{"claude": claudeProjectDir(projectRoot)}
	cp := copilotDirs(projectRoot)
	if cp.WorkspaceData != "" {
		targets["copilot"] = cp.WorkspaceData
	}
	if cp.UserData != "" {
		targets["copilot-user"] = cp.UserData
	}
	shown := func(p string) string { r, _ := filepath.Rel(mem, p); return ".git-memory/" + core.Slash(r) }
	fail := func(msg string) { lines = append(lines, "note: "+msg); failed = true }

	for _, name := range linkNames(agents) {
		link := filepath.Join(dir, name)
		fi, err := os.Lstat(link)
		exists := err == nil
		if exists && !isLink(link, fi) {
			lines = append(lines, "note: kept "+shown(link)+" (it is not a link)")
			continue
		}
		if remove {
			if exists {
				if err := os.Remove(link); err != nil {
					fail("could not remove " + shown(link) + ": " + err.Error())
				} else {
					lines = append(lines, "removed "+shown(link))
				}
			}
			continue
		}
		target, found := targets[name]
		if !found {
			if exists && !core.Exists(link) { // its agent folder is gone: nothing left to point at
				_ = os.Remove(link)
				lines = append(lines, "removed "+shown(link)+" (its folder is gone)")
			}
			continue
		}
		if exists {
			if cur, _ := os.Readlink(link); sameTarget(cur, target) {
				lines = append(lines, shown(link)+" → "+target)
				continue
			}
			_ = os.Remove(link)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fail("could not make " + shown(dir) + ": " + err.Error())
			return lines, failed
		}
		if runtime.GOOS == "windows" && !core.Exists(target) { // a junction needs its folder
			lines = append(lines, "note: not linked "+shown(link)+": "+target+" does not exist yet (run git-memory agent link once the agent has made it)")
			continue
		}
		if err := makeLink(target, link); err != nil {
			fail("could not link " + shown(link) + " → " + target + ": " + err.Error())
			continue
		}
		line := shown(link) + " → " + target
		if !core.Exists(target) {
			line += "   (not there yet: it works once the agent makes it)"
		}
		lines = append(lines, "linked "+line)
	}
	return lines, failed
}

const linkUsage = `usage: git-memory agent link [<claude|copilot|codex|cursor|gemini|all>...] [--remove]

Makes the links in the memory root folder's agent/ folder again, from where the agents keep their data now:
agent/claude (everything Claude Code keeps for this project: its chats, its auto memory in memory/, the results of its
tools), agent/copilot (the VS Code workspace's Copilot Chat folder) and agent/copilot-user (Copilot Chat's user-level one). A missing link is made,
one that points elsewhere is replaced, one whose folder is gone is removed. Run it when an agent's folder appeared or moved
since agent init. Without names it does the agents this project is wired for. --remove deletes the links instead.
The links are local to the machine and never committed. Nothing is written into the agents' folders.`

// AgentLink is `git-memory agent link`: it reconfigures the links `agent init` made. Exit 1 when one could not be made.
func AgentLink(flags core.Flags, names []string) int {
	cwd, _ := os.Getwd()
	base := core.Locate(cwd)
	mem := core.MemoryDirFor(base.Root)
	core.RequireMemoryRepo(mem)

	var agents []agent.Agent
	if len(names) > 0 {
		for _, n := range names {
			if n == "help" {
				out(linkUsage)
				return 0
			}
		}
		agents = chooseAgents(names)
	} else {
		for _, a := range hook.Agents { // the ones this project is wired for: they have their hook file here
			if core.Exists(filepath.Join(base.Root, filepath.FromSlash(a.HookFiles[0]))) {
				agents = append(agents, a)
			}
		}
		if len(agents) == 0 {
			core.Fail("no agent is wired in this project: name one, git-memory agent link %s, or run git-memory agent init first", agentChoices())
		}
	}
	lines, failed := linkAgentSources(mem, core.RootFolder(mem), base.Root, agents, flags.Has("remove"))
	for _, l := range lines {
		out(l)
	}
	if len(lines) == 0 {
		out("nothing to link: the agents have no memory folder here yet")
	}
	if failed {
		return 1
	}
	return 0
}
