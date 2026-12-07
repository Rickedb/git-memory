package hook

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

func day(p *core.Page) string { return core.RuneSlice(p.Meta.Updated(), 10) }

// scopeTag marks the memories that apply to every project.
func scopeTag(p *core.Page) string {
	if p.Scope == "global" {
		return " {global}"
	}
	return ""
}

// kindNamesOf is the names of kinds.
func kindNamesOf(ks []core.Kind) []string {
	names := make([]string, len(ks))
	for i, k := range ks {
		names[i] = k.Name
	}
	return names
}

func filterPages(pages []*core.Page, keep func(*core.Page) bool) []*core.Page {
	var out []*core.Page
	for _, p := range pages {
		if keep(p) {
			out = append(out, p)
		}
	}
	return out
}

func firstN(pages []*core.Page, n int) []*core.Page {
	if len(pages) > n {
		return pages[:n]
	}
	return pages
}

// BriefingInfo is how a briefing came out: what the project was told and what did not fit.
type BriefingInfo struct {
	// MaxChars is the limit the briefing was built under.
	MaxChars int
	// Chars is its length, the warning included.
	Chars int
	// Rules are the pages loaded in full (from the "always" folders), as the memory repository spells them.
	Rules []string
	// RulesChars is the length of the rules' section.
	RulesChars int
	// Unlisted counts the pages left out of the list because it did not fit, by kind.
	Unlisted map[string]int
	// RulesTooBig is set when the rules alone are longer than MaxChars.
	RulesTooBig bool
	// NoFolder are the "always" entries that no folder of the project has.
	NoFolder []string
}

// Cut reports whether something did not fit.
func (i BriefingInfo) Cut() bool { return len(i.Unlisted) > 0 || i.RulesTooBig }

// Briefing builds the briefing a session would start with, for the commands that report on it.
func Briefing(p *core.Project) (string, BriefingInfo) {
	cfg := core.DefaultConfig()
	cfg.Briefing.MaxChars = p.Briefing.MaxChars
	return buildBriefing(core.ListProjectPages(p), cfg, p, launcherCLI())
}

func kb(n int) string { return fmt.Sprintf("%.1f KB", float64(n)/1024) }

// buildBriefing is the context injected when a session starts, built from the active pages of every scope. It is written
// as plain facts. First the rules: the pages of the folders the project listed under "always", in full. Then what can be
// read: each kind of memory with what it is for and how many pages it has, and a line (title and path) for every page,
// so the agent can ask for the ones it needs. The lines are the only part that is ever cut, whole lines from the end, and
// the agent is then told that it was cut and what to ask the user.
func buildBriefing(allPages []*core.Page, cfg core.Config, p *core.Project, cli string) (string, BriefingInfo) {
	info := BriefingInfo{MaxChars: cfg.Briefing.MaxChars, Unlisted: map[string]int{}}
	pages := filterPages(allPages, core.IsActive)
	if len(pages) == 0 {
		return "", info
	}
	always := p.Briefing.Always
	for _, e := range always {
		found := false
		for _, pg := range allPages {
			if core.AlwaysFolder(pg, []string{e}) != "" {
				found = true
				break
			}
		}
		if !found && !core.Exists(filepath.Join(p.Dir(), "memories", filepath.FromSlash(e))) {
			info.NoFolder = append(info.NoFolder, e)
		}
	}

	var rules []*core.Page
	byKind := map[string][]*core.Page{}
	var sessions []*core.Page
	for _, pg := range pages {
		switch {
		case pg.Kind == "session":
			sessions = append(sessions, pg)
		case core.AlwaysFolder(pg, always) != "":
			rules = append(rules, pg)
			byKind[pg.Kind] = append(byKind[pg.Kind], pg)
		default:
			byKind[pg.Kind] = append(byKind[pg.Kind], pg)
		}
	}
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].Repo < rules[j].Repo })

	// what is never cut: the title, the rules, and where the agent is working
	fixed := []string{"# Project memory (git-memory)"}
	if len(rules) > 0 {
		var refs []string
		for _, r := range rules {
			refs = append(refs, core.PageRef(r))
			info.Rules = append(info.Rules, core.PageRef(r))
		}
		var body []string
		for _, r := range rules {
			body = append(body, fmt.Sprintf("### %s%s\n%s", r.Title, scopeTag(r), core.WithoutTitle(r.Body)))
		}
		bodies := strings.Join(body, "\n\n")
		noun := "pages"
		if len(rules) == 1 {
			noun = "page"
		}
		section := fmt.Sprintf("## Rules, loaded in full (the \"always\" folders of %s: %s)\n%d %s, %s, already read, so do not read them again: %s\nThese are the project's own rules. Follow them.\n\n", core.RootFile, strings.Join(always, ", "), len(rules), noun, kb(len(bodies)), strings.Join(refs, ", ")) + bodies
		info.RulesChars = len(section)
		fixed = append(fixed, section)
	}
	if p.Scope != "" {
		fixed = append(fixed, fmt.Sprintf("You are working in the scope \"%s\": only its memories, the project's own and the global ones are read (the project's other scopes are in the repository and left out), and new memories go to %s. Stay in it: look beyond it only when the user asks in that request (\"all scopes\", or naming another scope), then search %s (every scope), or that scope's folder %s. To write into another scope for one request, run %s agent scope <name>, do the work, and put it back with %s agent scope %s.", p.Scope, p.ScopeRel(), strings.Join([]string{p.Rel("memories"), p.Rel("scopes")}, " "), p.Rel("scopes/<name>"), cli, cli, p.Scope))
	}

	// what can be read: one line per kind, then the pages
	var mapLines []string
	kinds := p.Kinds()
	var custom []string
	for _, k := range kinds {
		n := len(byKind[k.Name])
		if n == 0 && !k.Custom {
			continue
		}
		desc := strings.TrimRight(k.Description, ".")
		if desc == "" {
			desc = "(no description)"
		}
		line := fmt.Sprintf("- %s (%d): %s", k.Name, n, desc)
		if full := countRules(rules, k.Name); full > 0 {
			line += fmt.Sprintf(" [%d of them in full above]", full)
		}
		mapLines = append(mapLines, line)
		if k.Custom {
			custom = append(custom, "#"+k.Name)
		}
	}
	if len(sessions) > 0 {
		mapLines = append(mapLines, fmt.Sprintf("- sessions (%d): what past agent sessions did (local files; the \"## Outcome\" section says what each did)", len(sessions)))
	}
	mapText := "## What you can read\n" + strings.Join(mapLines, "\n")
	if len(custom) > 0 {
		mapText += "\nA line starting with " + strings.Join(custom, ", ") + " in a prompt saves a memory of that kind."
	}
	mapText += fmt.Sprintf("\nRead a page with %[1]s show HEAD:<path>; search with %[1]s grep -n -i \"<terms>\" -- %[2]s; %[1]s list <kind> lists a kind. Read a decision before editing the area it covers. A page can be found by its title below; the sessions are plain files under %[3]s/.", cli, strings.Join(p.ReadPaths(), " "), core.MemoryFolder)

	type line struct{ kind, text string }
	var lines []line
	seen := map[string]bool{}
	for _, k := range kinds {
		seen[k.Name] = true
	}
	order := append([]string(nil), kindNamesOf(kinds)...)
	var extra []string
	for k := range byKind {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)
	for _, k := range order {
		list := filterPages(byKind[k], func(pg *core.Page) bool { return core.AlwaysFolder(pg, always) == "" })
		core.SortPagesNewest(list)
		for _, pg := range list {
			lines = append(lines, line{k, fmt.Sprintf("- [%s]%s %s (%s)", pg.Kind, scopeTag(pg), pg.Title, core.PageRef(pg))})
		}
	}
	core.SortPagesNewest(sessions)
	for _, pg := range firstN(sessions, cfg.Briefing.RecentSessions) {
		outcome, _, _ := strings.Cut(core.SectionOf(pg.Body, "Outcome"), "\n")
		agent := pg.Meta.Str("agent")
		if agent == "" {
			agent = "?"
		}
		text := fmt.Sprintf("- [session] %s (%s): %s", day(pg), agent, pg.Title)
		if outcome != "" {
			text += " → " + core.OneLine(outcome, 200)
		}
		lines = append(lines, line{"session", text + " (" + core.PageRef(pg) + ")"})
	}

	head := strings.Join(fixed, "\n\n") + "\n\n" + mapText
	const warnReserve = 700
	budget := cfg.Briefing.MaxChars - len(head) - warnReserve
	if len(rules) > 0 && len(head)+warnReserve > cfg.Briefing.MaxChars {
		info.RulesTooBig = true
	}
	var listed []string
	used := 0
	for i, l := range lines {
		if used+len(l.text)+1 > budget {
			for _, rest := range lines[i:] {
				info.Unlisted[rest.kind]++
			}
			break
		}
		listed = append(listed, l.text)
		used += len(l.text) + 1
	}
	out := head
	if len(listed) > 0 {
		out += "\n\n## Pages (title and where to read it)\n" + strings.Join(listed, "\n")
	}
	if warning := briefingWarning(info, cli); warning != "" {
		out += "\n\n" + warning
	}
	info.Chars = len(out)
	return out, info
}

func countRules(rules []*core.Page, kind string) int {
	n := 0
	for _, r := range rules {
		if r.Kind == kind {
			n++
		}
	}
	return n
}

// briefingWarning tells the agent that the briefing did not fit, and what to ask the user.
func briefingWarning(info BriefingInfo, cli string) string {
	if !info.Cut() {
		return ""
	}
	var kinds []string
	total := 0
	for k, n := range info.Unlisted {
		kinds = append(kinds, fmt.Sprintf("%s %d", k, n))
		total += n
	}
	sort.Strings(kinds)
	var w string
	if info.RulesTooBig {
		w = fmt.Sprintf("⚠ The rules alone (%s) are longer than the briefing's limit (%d characters), so no page list was added. They were loaded in full anyway: nothing was cut from them.", kb(info.RulesChars), info.MaxChars)
	} else {
		w = fmt.Sprintf("⚠ The briefing was cut at its limit of %d characters: %d pages are not listed (%s). They are still in the memory: %s list <kind> shows them.", info.MaxChars, total, strings.Join(kinds, ", "), cli)
	}
	return w + " Tell the user, and ask them to review the \"briefing\" settings in " + core.RootFile + " (the \"always\" folders, \"maxChars\"), shorten the long pages with /memory-refine, or have you write a shorter brief by hand."
}

// buildRecall finds the memories relevant to a single prompt (used where the agent supports prompt-time injection).
func buildRecall(pages []*core.Page, cfg core.Config, prompt string) string {
	r := cfg.Recall
	if !r.Enabled || len([]rune(strings.TrimSpace(prompt))) < r.MinPromptChars {
		return ""
	}
	var hits []searchHit
	for _, h := range search(prompt, searchOptions{Limit: r.Limit * 3, Pages: pages}) {
		if h.Matched >= min(2, h.Terms) && (h.Kind != "session" || h.Matched >= 3) {
			hits = append(hits, h)
		}
	}
	if len(hits) > r.Limit {
		hits = hits[:r.Limit]
	}
	if len(hits) == 0 {
		return ""
	}
	var lines []string
	for _, h := range hits {
		about := h.Description // what the page says it is for, else the line of it that matched
		if about == "" {
			about = h.Snippet
		}
		lines = append(lines, fmt.Sprintf("- [%s]%s %s (%s): %s", h.Kind, map[bool]string{true: " {global}"}[h.Scope == "global"], h.Title, h.Ref, about))
	}
	return core.Truncate("Possibly related project memory (git-memory):\n"+strings.Join(lines, "\n"), r.MaxChars)
}
