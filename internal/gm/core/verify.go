package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Upkeep is the housekeeping git-memory does by itself on the memory: checking that what it remembers is still true,
// retiring (superseding) what is not, and removing what has been retired for long enough. The settings are the
// project's, in "verify" of its .git-memory.json, so the whole team shares them:
//
//	{"verify": {"enabled": true, "keepDays": 30, "everyDays": 7}}
//
// enabled turns the automatic checking and removal off; keepDays is how long a superseded page stays before it is
// removed (0: never removed); everyDays is how often the pages are checked again.

// VerifyConfig is the upkeep settings.
type VerifyConfig struct {
	Enabled   bool
	KeepDays  int
	EveryDays int
}

// Defaults of VerifyConfig.
const (
	DefaultKeepDays  = 30
	DefaultEveryDays = 7
	// MaxVerifyPages is how many pages one automatic check looks at: the ones checked longest ago.
	MaxVerifyPages = 15
)

// verifyFile is the "verify" object of RootFile; a missing key keeps the default.
type verifyFile struct {
	Enabled   *bool `json:"enabled"`
	KeepDays  *int  `json:"keepDays"`
	EveryDays *int  `json:"everyDays"`
}

// ReadVerifyConfig is what the project's RootFile says about the upkeep.
func ReadVerifyConfig(mem string) VerifyConfig {
	cfg := VerifyConfig{Enabled: true, KeepDays: DefaultKeepDays, EveryDays: DefaultEveryDays}
	v := readFileConfig(mem).Verify
	if v == nil {
		return cfg
	}
	if v.Enabled != nil {
		cfg.Enabled = *v.Enabled
	}
	if v.KeepDays != nil && *v.KeepDays >= 0 {
		cfg.KeepDays = *v.KeepDays
	}
	if v.EveryDays != nil && *v.EveryDays >= 1 {
		cfg.EveryDays = *v.EveryDays
	}
	return cfg
}

// SetVerifyConfig writes the upkeep settings into the project's RootFile (keeping anything else in it). It does not
// commit: the file is the project's.
func SetVerifyConfig(mem string, cfg VerifyConfig) {
	file := rootFilePath(mem)
	obj := ReadJSON(file)
	obj["verify"] = map[string]any{"enabled": cfg.Enabled, "keepDays": cfg.KeepDays, "everyDays": cfg.EveryDays}
	WriteJSON(file, obj)
}

// ---- superseding and removing ------------------------------------------------------------------------------------

func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// Today is the date a page is stamped with.
func Today(now time.Time) string { return now.UTC().Format("2006-01-02") }

// SupersededSince is when a page was retired: its superseded_at, else (a page retired by hand before there was one) its
// last update. It reports false when neither is a date.
func SupersededSince(p *Page) (time.Time, bool) {
	if t, ok := parseDay(p.Meta.Str("superseded_at")); ok {
		return t, true
	}
	return parseDay(p.Meta.Updated())
}

// Expired are the superseded pages that have been so for more than keepDays (none when keepDays is 0).
func Expired(pages []*Page, keepDays int, now time.Time) []*Page {
	var out []*Page
	if keepDays <= 0 {
		return out
	}
	for _, pg := range pages {
		if pg.Status != "superseded" {
			continue
		}
		if t, ok := SupersededSince(pg); ok && now.Sub(t) > time.Duration(keepDays)*24*time.Hour {
			out = append(out, pg)
		}
	}
	return out
}

// Delete removes a key from the frontmatter.
func (m *Meta) Delete(k string) *Meta {
	if _, ok := m.vals[k]; !ok {
		return m
	}
	delete(m.vals, k)
	for i, key := range m.keys {
		if key == k {
			m.keys = append(m.keys[:i], m.keys[i+1:]...)
			break
		}
	}
	return m
}

// allPages are every page of the project's memory folder, of every scope, and the global ones.
func (p *Project) allPages() []*Page {
	return ListProjectPagesIn(p, func(string) bool { return true })
}

// PurgeSuperseded removes the pages that have been superseded for more than the settings allow, and commits the removal
// (they stay in the repository's history). It records each one for the next briefing to say. The caller holds the memory
// repository's lock.
func (p *Project) PurgeSuperseded(cfg VerifyConfig, now time.Time) []*Page {
	if !cfg.Enabled {
		return nil
	}
	gone := Expired(p.allPages(), cfg.KeepDays, now)
	if len(gone) == 0 {
		return nil
	}
	var paths []string
	for _, pg := range gone {
		if os.Remove(filepath.Join(p.Mem, filepath.FromSlash(pg.Repo))) == nil {
			paths = append(paths, pg.Repo)
		}
	}
	CommitPaths(p.Mem, "memory: remove "+plural(len(paths), "page", "pages")+" superseded for over "+strconv.Itoa(cfg.KeepDays)+" days", paths...)
	for _, pg := range gone {
		RecordUpkeep(p.Data, Upkeep{Action: "removed", Path: pg.Repo, Title: pg.Title, Reason: pg.Meta.Str("superseded_reason"), At: Iso(now)})
	}
	return gone
}

// ---- what to check ------------------------------------------------------------------------------------------------

// isSession is a session page: a local log of what an agent did, not a memory, so there is nothing to check in it.
func isSession(pg *Page) bool {
	return pg.Kind == "session" || strings.HasPrefix(pg.Path, "sessions/") || strings.Contains(pg.Path, "/sessions/")
}

// verifyState is what the checks have looked at, local to this checkout: path → when it was last checked (unix seconds).
type verifyState struct {
	Checked map[string]int64 `json:"checked"`
}

const (
	verifyStateFile = "verify-state.json"
	verifyStamp     = "verify.stamp"
)

func readVerifyState(data string) verifyState {
	st := verifyState{Checked: map[string]int64{}}
	if b, err := os.ReadFile(filepath.Join(data, verifyStateFile)); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Checked == nil {
		st.Checked = map[string]int64{}
	}
	return st
}

// PagesToVerify are the active pages this project's own checks have not looked at for everyDays, the ones checked longest
// ago first, at most MaxVerifyPages. Session pages, pinned pages, global ones, notes and the pages a person chose to keep (kept:) are
// left out: the check judges against this project's code and a person's decision stands.
func (p *Project) PagesToVerify(cfg VerifyConfig, now time.Time) []*Page {
	st := readVerifyState(p.Data)
	cutoff := now.Unix() - int64(cfg.EveryDays)*86400
	var due []*Page
	for _, pg := range ListProjectPages(p) {
		if pg.Status != "active" || pg.Scope == "global" || isSession(pg) || pg.Kind == "note" || pg.Meta.Str("kept") != "" {
			continue
		}
		if st.Checked[pg.Repo] <= cutoff {
			due = append(due, pg)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return st.Checked[due[i].Repo] < st.Checked[due[j].Repo] })
	if len(due) > MaxVerifyPages {
		due = due[:MaxVerifyPages]
	}
	return due
}

// MarkVerified records that these pages were handed to a check now.
func MarkVerified(data string, repoPaths []string, now time.Time) {
	st := readVerifyState(data)
	for _, rp := range repoPaths {
		st.Checked[rp] = now.Unix()
	}
	WriteJSON(filepath.Join(data, verifyStateFile), st)
}

// VerifyDue is true when no automatic check was started in the last everyDays.
func VerifyDue(data string, everyDays int) bool {
	text, ok := ReadFileTry(filepath.Join(data, verifyStamp))
	if !ok {
		return true
	}
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	return err != nil || time.Now().Unix()-n >= int64(everyDays)*86400
}

// VerifyClaim marks an automatic check as started now, so that the hooks of the next sessions do not start another.
func VerifyClaim(data string) {
	MkdirAll(data)
	WriteFile(filepath.Join(data, verifyStamp), strconv.FormatInt(time.Now().Unix(), 10))
}

// ---- what was done, for the next prompt to say --------------------------------------------------------------------

// Upkeep is one thing the upkeep did: a page superseded after checking it, or removed after being superseded long enough.
type Upkeep struct {
	Action string `json:"action"` // superseded | removed
	Path   string `json:"path"`
	Title  string `json:"title"`
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"` // the page that replaces it
	At     string `json:"at"`
}

const upkeepFolder = "upkeep"

var upkeepSeq int

// RecordUpkeep leaves a note for the next prompt of this checkout. One file each, so that processes writing at the same
// time never overwrite each other.
func RecordUpkeep(data string, u Upkeep) {
	dir := filepath.Join(data, upkeepFolder)
	MkdirAll(dir)
	upkeepSeq++
	WriteJSON(filepath.Join(dir, fmt.Sprintf("%d-%d-%d.json", time.Now().UnixNano(), os.Getpid(), upkeepSeq)), u)
}

// TakeUpkeep returns what was done since the last time and forgets it: it is said once.
func TakeUpkeep(data string) []Upkeep {
	dir := filepath.Join(data, upkeepFolder)
	entries, _ := os.ReadDir(dir)
	var out []Upkeep
	for _, e := range entries {
		f := filepath.Join(dir, e.Name())
		var u Upkeep
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &u) == nil && u.Path != "" {
			out = append(out, u)
		}
		_ = os.Remove(f)
	}
	return out
}
