package command

import (
	"os"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

const kindUsage = `usage: git-memory kind <name> <description>
       git-memory kind                     (lists the kinds, like: git-memory list kinds)

Adds a kind of memory to this project, or changes the description of one it added. A kind is a name (lowercase letters,
digits and dashes) and what belongs in it, in one line of at most 200 characters:

  git-memory kind preference How the team wants things done: style, tone, tools to use or avoid

The description is what tells an agent which kind a new memory is: it is in every briefing, and /memory-remember,
/memory-remember and /memory-recap choose by it. A line that starts with #<name> in a prompt saves a memory of that kind.
The kind is a file, kinds/<name>.md in the memory root folder, committed to the memory repository; to retire one, git rm it
(the memories filed under it stay where they are). The built-in kinds (decision, procedure, fact, note) cannot be replaced.`

// Kind adds a kind of memory (a name and a description), or lists the kinds when it gets no arguments.
func Kind(flags core.Flags, pos []string) int {
	if flags.Has("help") || flags.Has("h") {
		out(kindUsage)
		return 0
	}
	cwd, _ := os.Getwd()
	p := core.OpenProject(cwd)
	if len(pos) == 0 {
		listKinds(p)
		return 0
	}
	if len(pos) < 2 {
		core.Fail("a kind is a name and a description, and the description is missing\n%s", kindUsage)
	}
	rel, isNew := p.AddKind(pos[0], strings.Join(pos[1:], " "))
	name := core.NormalizeKind(pos[0])
	if isNew {
		out("added the kind " + name + " → " + rel)
	} else {
		out("updated the kind " + name + " → " + rel)
	}
	out("a line starting with #" + name + " in a prompt now saves a memory of that kind")
	return 0
}

// listKinds prints the kinds of the project, each with what belongs in it.
func listKinds(p *core.Project) {
	out("kinds of memory for this project (git-memory kind <name> <description> adds one):")
	for _, k := range p.Kinds() {
		tag := ""
		if k.Custom {
			tag = " (added by the project: " + p.Rel(core.KindsFolder+"/"+k.Name+".md") + ")"
		}
		desc := k.Description
		if desc == "" {
			desc = "(no description: add one with git-memory kind " + k.Name + " <description>)"
		}
		out("  " + k.Name + tag + "\n      " + desc)
	}
}
