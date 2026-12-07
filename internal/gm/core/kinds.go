package core

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Kind is a category of memory: the folder under memories/ a page is in, and its `kind:` field. Every kind has a
// description, which is what tells an agent (and a person) what belongs in it.
type Kind struct {
	Name        string
	Description string
	// Custom kinds are the ones a project added with `git-memory kind`; the built-in ones are in the binary.
	Custom bool
}

// builtinKinds are the kinds every project has, in the order they are listed.
var builtinKinds = []Kind{
	{Name: "decision", Description: "A choice that was made, with the reason for it and what was rejected."},
	{Name: "procedure", Description: "How to do something in this project: a command, an order of steps, a workaround."},
	{Name: "fact", Description: "Something that is true about the project: a setting, a limit, how a part works."},
	{Name: "note", Description: "Anything that fits none of the other kinds."},
}

// KindsFolder holds the custom kinds, one markdown file each (<name>.md, with a `description:` in its frontmatter), in the
// memory root folder. One file per kind means two people adding different kinds never conflict when they sync.
const KindsFolder = "kinds"

// maxKindDescription keeps a description short: it goes into every briefing.
const maxKindDescription = 200

var kindName = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

// reservedKinds are words a kind cannot be called: they already mean something to the hooks and the layout.
var reservedKinds = []string{"session", "sessions", "remember", "core", "memories", "global", "scopes", "kinds", "agent"}

// BuiltinKinds returns the kinds every project has.
func BuiltinKinds() []Kind { return append([]Kind(nil), builtinKinds...) }

// NormalizeKind checks the name of a new kind: lowercase words joined by dashes (it is a folder name and a `#name` marker).
func NormalizeKind(v string) string {
	s := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "#")))
	if !kindName.MatchString(s) || len(s) > 30 {
		Fail("a kind is a name of lowercase letters, digits and dashes, like preference or runbook, at most 30 long (not %q)", v)
	}
	for _, b := range builtinKinds {
		if b.Name == s {
			Fail("%q is one of the built-in kinds (%s); pick another name", s, KindNames(builtinKinds))
		}
	}
	if Contains(reservedKinds, s) {
		Fail("%q cannot be a kind: it already means something in the memory repository", s)
	}
	return s
}

// NormalizeKindDescription checks and tidies a description: one line saying what belongs in the kind.
func NormalizeKindDescription(v string) string {
	s := strings.Join(strings.Fields(v), " ")
	if s == "" {
		Fail("a kind needs a description: what belongs in it, so the agent can tell")
	}
	if n := len([]rune(s)); n > maxKindDescription {
		Fail("the description is %d characters; keep it to %d or fewer, it is shown in every briefing", n, maxKindDescription)
	}
	return s
}

// KindNames is the names of kinds, joined for a message.
func KindNames(ks []Kind) string {
	var names []string
	for _, k := range ks {
		names = append(names, k.Name)
	}
	return strings.Join(names, ", ")
}

// KindsRel is the kinds folder relative to the repository root.
func (p *Project) KindsRel() string { return p.Rel(KindsFolder) }

// CustomKinds reads the kinds this project added, sorted by name. A file that cannot be read, or whose name is not a valid
// kind, is skipped: it must never stop a hook.
func (p *Project) CustomKinds() []Kind {
	entries, err := os.ReadDir(filepath.Join(p.Dir(), KindsFolder))
	if err != nil {
		return nil
	}
	var out []Kind
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if e.IsDir() || !ok || !kindName.MatchString(name) || IsBuiltinKind(name) || Contains(reservedKinds, name) {
			continue
		}
		text, ok := ReadFileTry(filepath.Join(p.Dir(), KindsFolder, e.Name()))
		if !ok {
			continue
		}
		desc := strings.Join(strings.Fields(ParsePage(text, e.Name(), "").Meta.Str("description")), " ")
		out = append(out, Kind{Name: name, Description: desc, Custom: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// IsBuiltinKind reports whether name is one of the kinds every project has.
func IsBuiltinKind(name string) bool {
	for _, b := range builtinKinds {
		if b.Name == name {
			return true
		}
	}
	return false
}

// Kinds is every kind this project has: the built-in ones, then the ones it added.
func (p *Project) Kinds() []Kind { return append(BuiltinKinds(), p.CustomKinds()...) }

// IsKind reports whether k is a kind of this project.
func (p *Project) IsKind(k string) bool {
	if IsBuiltinKind(k) {
		return true
	}
	for _, c := range p.CustomKinds() {
		if c.Name == k {
			return true
		}
	}
	return false
}

// AddKind creates the kind (or replaces the description of one the project already added) and commits its file. It
// returns the path of the file in the repository and whether the kind is new.
func (p *Project) AddKind(name, description string) (string, bool) {
	name, description = NormalizeKind(name), NormalizeKindDescription(description)
	rel := p.Rel(KindsFolder + "/" + name + ".md")
	RequireMemoryRepo(p.Mem)
	isNew := true
	WithLock(p.Mem, func() {
		dest := filepath.Join(p.Mem, filepath.FromSlash(rel))
		now := nowISO()
		created, verb := now, "add"
		if old, ok := ReadFileTry(dest); ok {
			isNew, verb = false, "update"
			if c := ParsePage(old, rel, "").Meta.Str("created"); c != "" {
				created = c
			}
		}
		meta := NewMeta().Set("description", description).Set("created", created).Set("updated", now)
		MkdirAll(filepath.Dir(dest))
		WriteFile(dest, SerializePage(meta, "# "+name+"\n\n"+description))
		CommitPaths(p.Mem, "memory: "+verb+" kind "+name, rel)
	})
	return rel, isNew
}
