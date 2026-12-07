package command

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Rickedb/git-memory/internal/gm/core"
	"github.com/Rickedb/git-memory/internal/gm/hook"
)

const sessionUsage = `usage: git-memory session [<session id>|<file>] [--full] [--max-chars <n>]

Prints what was said in one agent session, as markdown, for an agent (or you) to turn into memories: your prompts and the
agent's replies in order, then what it touched. Tool output is left out, secrets are redacted, long messages are cut.
  git-memory session                    the session most recently active in this project (the one you are in)
  git-memory session f5d79b62           a session by its id, or the start of it (git-memory list sessions shows the ids)
  git-memory session path/to/chat.jsonl a Claude Code transcript, or a session page (.md), by file
When Claude Code's own transcript of the session is there, the conversation is read from it, in full. Otherwise the
session page (or what the hooks recorded) is printed: the prompts, the final answers, the files and commands.
  --max-chars <n>   keep the output under n characters (default 60000): the middle of a long session is left out
  --full            no cutting at all`

// sessionTarget is one session and where its record is.
type sessionTarget struct {
	ID, Agent  string
	Page       string // the session page, "" when there is none
	Spool      string // what the hooks recorded
	Transcript string // Claude Code's own transcript
}

// Session is `git-memory session`: it prints a session's conversation.
func Session(flags core.Flags, pos []string) int {
	if len(pos) > 1 {
		core.Fail("%s", sessionUsage)
	}
	cwd, _ := os.Getwd()
	var p *core.Project
	if err := core.Catch(func() { p = core.OpenProject(cwd) }); err != nil {
		core.Fail("session runs inside a project (a git repository): %v", err)
	}
	core.RequireMemoryRepo(p.Mem)
	budget := 60000
	if flags.Has("max-chars") {
		n, err := strconv.Atoi(flags.Str("max-chars"))
		if err != nil || n < 2000 {
			core.Fail("--max-chars needs a number of at least 2000")
		}
		budget = n
	}
	if flags.Has("full") {
		budget = 0
	}
	arg := ""
	if len(pos) == 1 {
		arg = pos[0]
	}
	t := resolveSession(p, arg)
	out(renderSession(p, t, budget))
	return 0
}

// sessionIDFromName splits a spool or transcript file name: <agent>-<id> (a spool) or <id> (a transcript).
var uuidLike = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// knownSessions lists every session this checkout has a record of, newest first.
func knownSessions(p *core.Project) []sessionTarget {
	byID := map[string]*sessionTarget{}
	add := func(id, agent string) *sessionTarget {
		if t, ok := byID[id]; ok {
			if t.Agent == "" {
				t.Agent = agent
			}
			return t
		}
		t := &sessionTarget{ID: id, Agent: agent}
		byID[id] = t
		return t
	}
	for _, pg := range core.ListPagesIn(p.Dir(), "", "sessions") {
		if id := pg.Meta.Str("session"); id != "" {
			add(id, pg.Meta.Str("agent")).Page = filepath.Join(p.Dir(), filepath.FromSlash(pg.Path))
		}
	}
	for _, pg := range core.ListPagesIn(p.Dir(), "", core.ArchiveFolder) { // pruned sessions: only their digest is left
		if id := pg.Meta.Str("session"); id != "" {
			if t := add(id, pg.Meta.Str("agent")); t.Page == "" {
				t.Page = filepath.Join(p.Dir(), filepath.FromSlash(pg.Path))
			}
		}
	}
	for _, f := range hook.ListSpools(p.Spool) {
		agent, id, _ := strings.Cut(strings.TrimSuffix(filepath.Base(f), ".jsonl"), "-")
		add(id, agent).Spool = f
	}
	entries, _ := os.ReadDir(claudeProjectDir(p.Root))
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok && uuidLike.MatchString(id) {
			add(id, "claude").Transcript = filepath.Join(claudeProjectDir(p.Root), e.Name())
		}
	}
	var list []sessionTarget
	for _, t := range byID {
		if t.Agent == "claude" && t.Transcript == "" {
			if f := filepath.Join(claudeProjectDir(p.Root), t.ID+".jsonl"); core.Exists(f) {
				t.Transcript = f
			}
		}
		list = append(list, *t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mtime().After(list[j].mtime()) })
	return list
}

// mtime is when the session was last written to, by any of its records.
func (t sessionTarget) mtime() time.Time {
	var latest time.Time
	for _, f := range []string{t.Spool, t.Transcript, t.Page} {
		if f == "" {
			continue
		}
		if st, err := os.Stat(f); err == nil && st.ModTime().After(latest) {
			latest = st.ModTime()
		}
	}
	return latest
}

// resolveSession finds the session an argument names: nothing is the one most recently active here, a file is read
// for its id, anything else is an id or the start of one.
func resolveSession(p *core.Project, arg string) sessionTarget {
	all := knownSessions(p)
	if arg == "" {
		for _, t := range all {
			if t.Spool != "" || t.Transcript != "" { // the one the hooks or the agent are writing to now
				return t
			}
		}
		if len(all) == 0 {
			core.Fail("no session recorded for this project yet (git-memory list sessions)")
		}
		return all[0]
	}
	if st, err := os.Stat(arg); err == nil && !st.IsDir() {
		abs, _ := filepath.Abs(arg)
		base := filepath.Base(abs)
		switch {
		case strings.HasSuffix(base, ".jsonl"):
			id := strings.TrimSuffix(base, ".jsonl")
			if _, rest, ok := strings.Cut(id, "-"); ok && !uuidLike.MatchString(id) {
				id = rest // a spool file: <agent>-<id>
			}
			for _, t := range all {
				if t.ID == id {
					if t.Transcript == "" && uuidLike.MatchString(id) {
						t.Transcript = abs
					}
					return t
				}
			}
			return sessionTarget{ID: id, Agent: "claude", Transcript: abs}
		case strings.HasSuffix(base, ".md"):
			pg := core.ParsePage(readFileOr(abs), base, "")
			if id := pg.Meta.Str("session"); id != "" {
				for _, t := range all {
					if t.ID == id {
						t.Page = abs
						return t
					}
				}
				return sessionTarget{ID: id, Agent: pg.Meta.Str("agent"), Page: abs}
			}
			core.Fail("%s is not a session page (it has no session id)", arg)
		}
		core.Fail("%s is neither a session page (.md) nor a transcript (.jsonl)", arg)
	}
	needle := strings.ToLower(arg)
	var hits []sessionTarget
	for _, t := range all {
		if strings.HasPrefix(strings.ToLower(t.ID), needle) {
			hits = append(hits, t)
		}
	}
	switch {
	case len(hits) == 0:
		core.Fail("no session starts with %q (git-memory list sessions shows the ids)", arg)
	case len(hits) > 1:
		var ids []string
		for _, h := range hits {
			ids = append(ids, h.ID)
		}
		core.Fail("%q matches %d sessions, say more of the id: %s", arg, len(hits), strings.Join(ids, ", "))
	}
	return hits[0]
}

// turn is one message of the conversation.
type turn struct {
	Who  string // user | assistant
	At   string
	Text string
}

var assistantContinues = "assistant"

// readTranscript reads Claude Code's transcript: what the user and the assistant said, in order. The assistant's reply is
// written as several lines (one per block); consecutive ones are one turn. Tool calls and their results, thinking,
// subagent chatter and the context the harness adds around a prompt are left out.
func readTranscript(file string, cut int) ([]turn, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var turns []turn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20) // a line can hold a whole tool result
	for sc.Scan() {
		var o struct {
			Type        string `json:"type"`
			Timestamp   string `json:"timestamp"`
			IsSidechain bool   `json:"isSidechain"`
			Message     struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &o) != nil || o.IsSidechain || (o.Type != "user" && o.Type != "assistant") {
			continue
		}
		text := transcriptText(o.Message.Content)
		if o.Type == "user" {
			text = core.StripHarnessContext(text)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if cut > 0 {
			text = core.Clean(text, cut)
		} else {
			text = core.Clean(text, 1<<30)
		}
		if o.Type == "assistant" && len(turns) > 0 && turns[len(turns)-1].Who == assistantContinues {
			turns[len(turns)-1].Text += "\n\n" + text
			continue
		}
		turns = append(turns, turn{Who: o.Type, At: o.Timestamp, Text: text})
	}
	return turns, sc.Err()
}

// transcriptText is the text of a message's content: a string, or the text blocks of a list.
func transcriptText(c any) string {
	if s, ok := c.(string); ok {
		return s
	}
	list, _ := c.([]any)
	var parts []string
	for _, x := range list {
		if m, ok := x.(map[string]any); ok && m["type"] == "text" {
			if t, _ := m["text"].(string); strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// renderSession is the markdown printed for a session.
func renderSession(p *core.Project, t sessionTarget, budget int) string {
	var b strings.Builder
	agent := t.Agent
	if agent == "" {
		agent = "agent"
	}
	fmt.Fprintf(&b, "# Session %s (%s)\n\n", t.ID, agent)
	var sources []string
	for _, s := range []struct{ what, file string }{{"transcript", t.Transcript}, {"session page", t.Page}, {"hook record", t.Spool}} {
		if s.file != "" {
			sources = append(sources, s.what+" `"+s.file+"`")
		}
	}
	if len(sources) == 0 {
		core.Fail("nothing is recorded for session %s", t.ID)
	}
	b.WriteString("Sources: " + strings.Join(sources, ", ") + "\n\n")

	perMessage := 2500
	if budget == 0 {
		perMessage = 0
	}
	if t.Transcript != "" {
		turns, err := readTranscript(t.Transcript, perMessage)
		core.Check(err)
		if len(turns) > 0 {
			b.WriteString("## Conversation\n\nWhat was said, in order. Tool calls and their output are left out; secrets are redacted.\n\n")
			b.WriteString(renderTurns(turns, budget-b.Len()-4000))
		}
	}
	// the hooks' view: the page is the readable summary (outcome, prompts, files, commands)
	switch {
	case t.Page != "":
		pg := core.ParsePage(readFileOr(t.Page), filepath.Base(t.Page), "")
		fmt.Fprintf(&b, "## Session page\n\n%s\n", core.Clean(core.WithoutTitle(pg.Body), 1<<30))
	case t.Spool != "":
		if _, text, ok := hook.CompileSpool(t.Spool); ok {
			pg := core.ParsePage(text, "x.md", "")
			fmt.Fprintf(&b, "## Session page (as the hooks recorded it)\n\n%s\n", core.Clean(core.WithoutTitle(pg.Body), 1<<30))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderTurns prints the turns, and when they do not fit the budget keeps the start and the end: what was asked first and
// where the session ended up matter most.
func renderTurns(turns []turn, budget int) string {
	show := func(t turn) string {
		who := "User"
		if t.Who == "assistant" {
			who = "Assistant"
		}
		at := ""
		if ts, err := time.Parse(time.RFC3339, t.At); err == nil {
			at = " · " + ts.UTC().Format("2006-01-02 15:04")
		}
		return "### " + who + at + "\n\n" + t.Text + "\n\n"
	}
	size := 0
	for _, t := range turns {
		size += len(show(t))
	}
	if budget <= 0 || size <= budget {
		var b strings.Builder
		for _, t := range turns {
			b.WriteString(show(t))
		}
		return b.String()
	}
	head, tail := 0, len(turns)
	used := 0
	for head < tail && used+len(show(turns[head])) <= budget*3/10 {
		used += len(show(turns[head]))
		head++
	}
	tailUsed := 0
	for tail > head && tailUsed+len(show(turns[tail-1])) <= budget*7/10 {
		tailUsed += len(show(turns[tail-1]))
		tail--
	}
	var b strings.Builder
	for _, t := range turns[:head] {
		b.WriteString(show(t))
	}
	fmt.Fprintf(&b, "_… %d of %d messages left out to fit the limit (git-memory session <id> --max-chars <n>, or --full)_\n\n", tail-head, len(turns))
	for _, t := range turns[tail:] {
		b.WriteString(show(t))
	}
	return b.String()
}
