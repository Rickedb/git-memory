package core

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Session pages pile up, so the project can prune them: a page older than keepDays is replaced by a digest in the archive/
// folder (the same date folders and file name), a short page kept until someone removes it. Pruning always recaps first
// (/memory-prune: the lasting facts become memories, what is not worth a memory is said in the digest) unless the user
// asks for none, in which case the digest is made from the page itself. The setting is the project's, in .git-memory.json:
//
//	{"sessions": {"keepDays": 90}}
//
// The archive follows the sessions: it is kept out of git too unless the project shares its sessions.

// ArchiveFolder is the folder of the project's folder that holds the digests of pruned sessions.
const ArchiveFolder = "archive"

// DefaultSessionKeepDays is how old a session page is before it can be pruned, when the project sets none.
const DefaultSessionKeepDays = 90

// sessionsFile is the "sessions" object of RootFile.
type sessionsFile struct {
	KeepDays *int `json:"keepDays"`
}

// SessionKeepDays is "sessions.keepDays" of the project's RootFile; 0 means session pages are never pruned by age.
func SessionKeepDays(mem string) int {
	s := readFileConfig(mem).Sessions
	if s == nil || s.KeepDays == nil || *s.KeepDays < 0 {
		return DefaultSessionKeepDays
	}
	return *s.KeepDays
}

// SetSessionKeepDays writes "sessions.keepDays" into the project's RootFile (keeping anything else in it).
func SetSessionKeepDays(mem string, days int) {
	file := rootFilePath(mem)
	obj := ReadJSON(file)
	sec, _ := obj["sessions"].(map[string]any)
	if sec == nil {
		sec = map[string]any{}
	}
	sec["keepDays"] = days
	obj["sessions"] = sec
	WriteJSON(file, obj)
}

// ArchiveRel is where the digest of a session page goes: sessions/2026/12/x.md becomes archive/2026/12/x.md.
func ArchiveRel(sessionRel string) string {
	return ArchiveFolder + "/" + strings.TrimPrefix(Slash(sessionRel), "sessions/")
}

// SessionInfo is one session page of the project and what is known about its age and its digest.
type SessionInfo struct {
	Page    *Page
	File    string // the page, absolute
	ID      string // the agent's session id
	Agent   string
	When    time.Time
	Digest  string // the digest's file, absolute, when one exists
	Recaped bool   // the digest was written after a recap
}

// Sessions lists the project's session pages with their digests, oldest first.
func (p *Project) Sessions() []SessionInfo {
	var out []SessionInfo
	for _, pg := range ListPagesIn(p.Dir(), "", "sessions") {
		si := SessionInfo{Page: pg, File: filepath.Join(p.Dir(), filepath.FromSlash(pg.Path)), ID: pg.Meta.Str("session"), Agent: pg.Meta.Str("agent")}
		si.When = sessionTime(pg)
		if d := filepath.Join(p.Dir(), filepath.FromSlash(ArchiveRel(pg.Path))); Exists(d) {
			si.Digest = d
			if text, ok := ReadFileTry(d); ok {
				si.Recaped = ParsePage(text, "x.md", "").Meta.Str("recapped") == "true"
			}
		}
		out = append(out, si)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].When.Before(out[j].When) })
	return out
}

// sessionTime is when a session was last active: its page's "updated", else the day in its file name.
func sessionTime(pg *Page) time.Time {
	if ms := PageTime(pg); ms > 0 {
		return time.UnixMilli(ms)
	}
	if b := filepath.Base(pg.Path); len(b) >= 10 {
		if t, err := time.Parse("2006-01-02", b[:10]); err == nil {
			return t
		}
	}
	return time.Time{}
}

// SessionsOlderThan are the session pages whose last activity is more than days days before now.
func (p *Project) SessionsOlderThan(days int, now time.Time) []SessionInfo {
	var out []SessionInfo
	cut := now.AddDate(0, 0, -days)
	for _, si := range p.Sessions() {
		if si.When.Before(cut) {
			out = append(out, si)
		}
	}
	return out
}

// FindSession finds a session page by its id, or the start of it (at least 4 characters).
func (p *Project) FindSession(id string) (SessionInfo, bool) {
	if len(id) < 4 {
		return SessionInfo{}, false
	}
	var found []SessionInfo
	for _, si := range p.Sessions() {
		if strings.HasPrefix(si.ID, id) || strings.Contains(filepath.Base(si.Page.Path), id) {
			found = append(found, si)
		}
	}
	if len(found) != 1 {
		return SessionInfo{}, false
	}
	return found[0], true
}

// digestSource is what a digest keeps of a session when nobody wrote a summary: its outcome, and the start of its prompts.
func digestSource(pg *Page) string {
	var b strings.Builder
	if o := SectionOf(pg.Body, "Outcome"); o != "" {
		b.WriteString(Clean(o, 700) + "\n")
	}
	if pr := SectionOf(pg.Body, "Prompts"); pr != "" {
		b.WriteString("\nWhat was asked, first lines:\n")
		n := 0
		for _, l := range strings.Split(pr, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				b.WriteString("- " + OneLine(strings.TrimLeft(l, "0123456789. "), 160) + "\n")
				if n++; n == 3 {
					break
				}
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// WriteDigest writes the digest of a session page into the archive and returns its path relative to the repository's
// top. summary is what a recap wrote (recapped), or empty for a digest made from the page itself. It never deletes the page.
func (p *Project) WriteDigest(si SessionInfo, summary string, now time.Time) string {
	meta := si.Page.Meta.Clone()
	meta.Set("tier", "archive")
	meta.Set("archived", now.UTC().Format("2006-01-02"))
	recapped := strings.TrimSpace(summary) != ""
	if recapped {
		meta.Set("recapped", "true")
	} else {
		meta.Set("recapped", "false")
		summary = digestSource(si.Page)
	}
	body := "# " + si.Page.Title + "\n\nDigest of a session page that was pruned on " + now.UTC().Format("2006-01-02") +
		"; the page is in git's history when the sessions were shared.\n\n## Summary\n\n" + strings.TrimSpace(summary)
	rel := ArchiveRel(si.Page.Path)
	dest := filepath.Join(p.Dir(), filepath.FromSlash(rel))
	MkdirAll(filepath.Dir(dest))
	WriteFile(dest, SerializePage(meta, body))
	return p.Rel(rel)
}

// Prune removes the page of a session whose digest is written, and reports whether it was there.
func (p *Project) RemoveSessionPage(si SessionInfo) bool {
	return os.Remove(si.File) == nil
}
