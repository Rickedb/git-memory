package hook

import (
	"regexp"
	"sort"
	"strings"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

type candidate struct {
	Kind  string
	Title string
	Text  string
}

var kindOf = map[string]string{"remember": "note", "decision": "decision", "fact": "fact", "procedure": "procedure"}

var (
	trigSigil = regexp.MustCompile(`(?i)^#(remember|decision|fact|procedure)\b[\s:–—-]*(.+)$`)
	trigColon = regexp.MustCompile(`(?i)^(remember|decision)\s*:\s*(.+)$`)
	trigThat  = regexp.MustCompile(`(?i)^(?:please\s+)?remember\s+that\s+(.+)$`)
)

// customSigil matches `#<kind> text` for the kinds a project added (names, longest first, so #run-book is not read as #run).
// Only the sigil form counts for them: `<kind>: text` is too likely to be ordinary prose.
func customSigil(names []string) *regexp.Regexp {
	if len(names) == 0 {
		return nil
	}
	sorted := append([]string(nil), names...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	quoted := make([]string, len(sorted))
	for i, n := range sorted {
		quoted[i] = regexp.QuoteMeta(n)
	}
	return regexp.MustCompile(`(?i)^#(` + strings.Join(quoted, "|") + `)(?:\s*[:–—]\s*|\s+)(.+)$`)
}

// triggersIn finds the memories the user asks for in their own prompt, one per line. Only unambiguous markers count, so
// ordinary prose ("Note: the build is red", a pasted email) is never stored:
//
//	remember that we deploy on Tuesdays       remember: we deploy on Tuesdays      #remember …
//	decision: use pnpm, never npm             #decision …
//	#fact the API listens on 8080             #procedure …       #<a kind the project added> …
//
// (`remember to run the tests` is an instruction for the current task, not a memory.) The `/memory-remember`-style forms are
// deliberately not markers: they are real slash commands (see slash.go), handled by the agent.
func triggersIn(prompt string, custom []string) []candidate {
	var out []candidate
	extra := customSigil(custom)
	for _, raw := range strings.Split(prompt, "\n") {
		line := strings.TrimSpace(raw)
		var kind, text string
		if m := trigSigil.FindStringSubmatch(line); m != nil {
			kind, text = kindOf[strings.ToLower(m[1])], m[2]
		} else if m := trigColon.FindStringSubmatch(line); m != nil {
			kind, text = kindOf[strings.ToLower(m[1])], m[2]
		} else if m := trigThat.FindStringSubmatch(line); m != nil {
			kind, text = "note", m[1]
		} else if extra != nil {
			if m := extra.FindStringSubmatch(line); m != nil {
				kind, text = strings.ToLower(m[1]), m[2]
			}
		}
		if kind != "" && text != "" && len([]rune(strings.TrimSpace(text))) >= 8 {
			out = append(out, candidate{Kind: kind, Title: core.OneLine(text, 60), Text: strings.TrimSpace(text)})
		}
	}
	return out
}
