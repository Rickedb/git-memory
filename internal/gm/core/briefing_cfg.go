package core

import (
	"path"
	"strings"
)

// The briefing is what the agent is told when a session starts. Two settings of the project's RootFile shape it, so the
// whole team shares them:
//
//	{"briefing": {"always": ["rule"], "maxChars": 4000}}
//
// always lists folders of memories/ (a kind is one: "rule" is memories/rule/) whose pages are loaded in full, as rules;
// every other page is listed in brief (its title and where to read it). maxChars is how long the briefing may be before
// the list of pages is cut and the agent is told so.

// DefaultBriefingMaxChars is the briefing's length when the project sets none.
const DefaultBriefingMaxChars = 6000

// briefingFile is the "briefing" object of RootFile; a missing key keeps the default.
type briefingFile struct {
	Always   []string `json:"always"`
	MaxChars *int     `json:"maxChars"`
}

// BriefingSettings is what the project's RootFile says about the briefing.
type BriefingSettings struct {
	// Always are folders of memories/, normalized (no "memories/" prefix, no slashes at the ends).
	Always []string
	// MaxChars is the briefing's length limit.
	MaxChars int
}

// NormalizeAlways tidies the folders a project listed: relative to memories/ ("rule", or "memories/rule" as a
// forgiving spelling), slash-separated, each once. Anything that is not a folder inside memories/ is left out.
func NormalizeAlways(in []string) []string {
	var out []string
	for _, v := range in {
		s := strings.Trim(strings.ReplaceAll(strings.TrimSpace(v), "\\", "/"), "/")
		s = strings.TrimPrefix(s, "memories/")
		if s == "" || s == "memories" {
			continue
		}
		c := path.Clean(s)
		if c == "." || c == ".." || strings.HasPrefix(c, "../") || strings.HasPrefix(c, "/") || (len(c) > 1 && c[1] == ':') {
			continue
		}
		if !Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// ReadBriefingSettings is what the project's RootFile says about the briefing.
func ReadBriefingSettings(mem string) BriefingSettings {
	s := BriefingSettings{MaxChars: DefaultBriefingMaxChars}
	b := readFileConfig(mem).Briefing
	if b == nil {
		return s
	}
	s.Always = NormalizeAlways(b.Always)
	if b.MaxChars != nil && *b.MaxChars >= 500 {
		s.MaxChars = *b.MaxChars
	}
	return s
}

// AlwaysFolder is the folder of memories/ a page lives in, as the "always" list spells it, for the pages whose folder
// matches one of the entries; "" otherwise. A scope's pages count as the project's own: scopes/<s>/memories/rule/ matches
// "rule" like memories/rule/ does, and so does the global folder's.
func AlwaysFolder(pg *Page, always []string) string {
	rel := pg.Path
	if s := ScopeOf(rel); s != "" {
		rel = strings.TrimPrefix(rel, "scopes/"+s+"/")
	}
	rel, ok := strings.CutPrefix(rel, "memories/")
	if !ok {
		return ""
	}
	for _, e := range always {
		if strings.HasPrefix(rel, e+"/") {
			return e
		}
	}
	return ""
}
