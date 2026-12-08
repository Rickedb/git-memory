package core

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The project's settings file (RootFile, .git-memory.yml) is YAML, read and written here without a library: git-memory has
// no dependencies, and the file only ever holds a few settings. What it understands is a small, ordinary part of YAML:
//
//	# comments, on a line of their own or after a value
//	root: docs/memory            # plain, 'single' or "double quoted" text, numbers, true and false
//	sessions:                    # a setting group: its settings are indented below it
//	  keepDays: 90
//	briefing:
//	  always: [rule, procedure]  # a list of text, in [brackets] ...
//	  other:                     # ... or one item per line
//	    - rule
//
// Anything else (anchors, multi-line text, lists of groups) is refused with the line that holds it. Writing never rewrites
// the file: a setting is changed (or added) in place, so the comments and the order the project chose stay as they are.

// configDoc is one setting of the file, in the order it is written, with what it does (the comment written above it).
type configDoc struct {
	path string // "verify.keepDays"
	def  any    // its default; nil for a group, and for root, which has none
	doc  string
}

var configSpec = []configDoc{
	{"root", nil, "the folder of the memory repository that holds the memories (memories/, scopes/, sessions/, global/); its top when left out"},
	{"autoCommit", false, "the hooks commit every change under the memory root folder, not only the pages they write themselves"},
	{"shareSessions", false, "commit the session pages with the memories, so sync carries them to every machine (git-memory agent sessions share|local)"},
	{"sessions", nil, "housekeeping for session pages (git-memory agent sessions prune, /memory-prune)"},
	{"sessions.keepDays", DefaultSessionKeepDays, "a session page older than this many days can be pruned into a digest in archive/; 0 never"},
	{"verify", nil, "the upkeep: checking pages against the code and removing the ones that were superseded (git-memory agent verify)"},
	{"verify.enabled", true, "turn the automatic checking and removal on or off"},
	{"verify.keepDays", DefaultKeepDays, "how long a superseded page stays before it is removed; 0 never removes it"},
	{"verify.everyDays", DefaultEveryDays, "how often the pages are checked again"},
	{"briefing", nil, "what the agent is told when a session starts"},
	{"briefing.always", []string{}, "folders of memories/ (a kind is one: rule is memories/rule/) whose pages are loaded in full, as rules; every other page is only listed"},
	{"briefing.maxChars", DefaultBriefingMaxChars, "how long the briefing may be before its list of pages is cut"},
}

const configHeader = "# git-memory settings for this project. Commit this file: the whole team shares it.\n# A setting that is left out keeps its default.\n"

func configDocFor(path string) string {
	for _, d := range configSpec {
		if d.path == path {
			return d.doc
		}
	}
	return ""
}

// ---- reading -------------------------------------------------------------------------------------------------------

type yamlLine struct {
	n      int // line number in the file, from 1
	indent int
	text   string // without the indent and the comment
}

// ParseConfig reads the settings file into plain values: groups are Obj, lists are []any, numbers are float64.
func ParseConfig(text string) (Obj, error) {
	var items []yamlLine
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		body := yamlStripComment(raw)
		if strings.TrimSpace(body) == "" {
			continue
		}
		indent := len(body) - len(strings.TrimLeft(body, " "))
		if strings.HasPrefix(strings.TrimLeft(body, " "), "\t") || strings.Contains(body[:indent], "\t") {
			return nil, fmt.Errorf("line %d is indented with a tab: use spaces", i+1)
		}
		items = append(items, yamlLine{n: i + 1, indent: indent, text: strings.TrimSpace(body)})
	}
	if len(items) == 0 {
		return Obj{}, nil
	}
	if items[0].indent != 0 {
		return nil, fmt.Errorf("line %d: the first setting must not be indented", items[0].n)
	}
	obj, next, err := yamlParseMap(items, 0, 0)
	if err != nil {
		return nil, err
	}
	if next < len(items) {
		return nil, fmt.Errorf("line %d is not where a setting can be", items[next].n)
	}
	return obj, nil
}

// yamlStripComment cuts the comment off a line: a # at the start or after a space, outside quotes.
func yamlStripComment(s string) string {
	var quote rune
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			if i == 0 || s[i-1] == ' ' || s[i-1] == '[' || s[i-1] == ',' || s[i-1] == ':' {
				quote = r
			}
		case r == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return strings.TrimRight(s[:i], " \t")
		}
	}
	return strings.TrimRight(s, " \t")
}

var yamlKeyLine = regexp.MustCompile(`^("[^"]+"|'[^']+'|[^\s:#"'\[\]{},-][^:]*?|-[^\s:][^:]*?)\s*:(\s+(.*))?$`)

func yamlParseMap(items []yamlLine, i, indent int) (Obj, int, error) {
	out := Obj{}
	for i < len(items) {
		it := items[i]
		if it.indent < indent {
			break
		}
		if it.indent > indent {
			return nil, i, fmt.Errorf("line %d is indented more than the setting above it", it.n)
		}
		if strings.HasPrefix(it.text, "- ") || it.text == "-" {
			return nil, i, fmt.Errorf("line %d: a list item with no setting before it", it.n)
		}
		m := yamlKeyLine.FindStringSubmatch(it.text)
		if m == nil {
			return nil, i, fmt.Errorf("line %d is not a \"setting: value\" line: %s", it.n, it.text)
		}
		key := yamlUnquote(m[1])
		rest := strings.TrimSpace(m[3])
		if _, dup := out[key]; dup {
			return nil, i, fmt.Errorf("line %d: %q is there twice", it.n, key)
		}
		i++
		if rest != "" {
			v, err := yamlScalarOrFlow(rest, it.n)
			if err != nil {
				return nil, i, err
			}
			out[key] = v
			continue
		}
		// nothing after the colon: a group, a list, or an empty value
		switch {
		case i < len(items) && items[i].indent > indent:
			if strings.HasPrefix(items[i].text, "- ") || items[i].text == "-" {
				list, next, err := yamlParseList(items, i, items[i].indent)
				if err != nil {
					return nil, i, err
				}
				out[key], i = list, next
			} else {
				sub, next, err := yamlParseMap(items, i, items[i].indent)
				if err != nil {
					return nil, i, err
				}
				out[key], i = sub, next
			}
		case i < len(items) && items[i].indent == indent && strings.HasPrefix(items[i].text, "- "):
			list, next, err := yamlParseList(items, i, indent) // a list written at the same indent as its setting
			if err != nil {
				return nil, i, err
			}
			out[key], i = list, next
		default:
			out[key] = nil
		}
	}
	return out, i, nil
}

func yamlParseList(items []yamlLine, i, indent int) ([]any, int, error) {
	list := []any{}
	for i < len(items) && items[i].indent == indent && (strings.HasPrefix(items[i].text, "- ") || items[i].text == "-") {
		body := strings.TrimSpace(strings.TrimPrefix(items[i].text, "-"))
		if body == "" || yamlKeyLine.MatchString(body) && !strings.HasPrefix(body, "\"") && !strings.HasPrefix(body, "'") {
			return nil, i, fmt.Errorf("line %d: a list of groups is not supported here, only a list of text", items[i].n)
		}
		v, err := yamlScalarOrFlow(body, items[i].n)
		if err != nil {
			return nil, i, err
		}
		list = append(list, v)
		i++
	}
	return list, i, nil
}

func yamlScalarOrFlow(s string, line int) (any, error) {
	switch {
	case strings.HasPrefix(s, "["):
		if !strings.HasSuffix(s, "]") {
			return nil, fmt.Errorf("line %d: a [list] must close on the same line", line)
		}
		list := []any{}
		for _, part := range yamlSplitFlow(s[1 : len(s)-1]) {
			if part == "" {
				continue
			}
			v, err := yamlScalarOrFlow(part, line)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		return list, nil
	case s == "{}":
		return Obj{}, nil
	case strings.HasPrefix(s, "{"):
		return nil, fmt.Errorf("line %d: write a group of settings as indented lines below its name", line)
	case strings.HasPrefix(s, "&") || strings.HasPrefix(s, "*") || strings.HasPrefix(s, "|") || strings.HasPrefix(s, ">") || strings.HasPrefix(s, "!"):
		return nil, fmt.Errorf("line %d: anchors, tags and multi-line text are not supported", line)
	}
	return yamlScalar(s), nil
}

// yamlSplitFlow splits the inside of a [list] at the commas that are not in quotes.
func yamlSplitFlow(s string) []string {
	var parts []string
	var cur strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			cur.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
			cur.WriteRune(r)
		case r == ',':
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(parts, strings.TrimSpace(cur.String()))
}

func yamlUnquote(s string) string {
	if len(s) >= 2 {
		if s[0] == '"' && s[len(s)-1] == '"' {
			if u, err := strconv.Unquote(s); err == nil {
				return u
			}
			return s[1 : len(s)-1]
		}
		if s[0] == '\'' && s[len(s)-1] == '\'' {
			return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		}
	}
	return s
}

func yamlScalar(s string) any {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return yamlUnquote(s)
	}
	switch strings.ToLower(s) {
	case "true":
		return true
	case "false":
		return false
	case "null", "~":
		return nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && yamlNumberLike.MatchString(s) {
		return n
	}
	return s
}

var yamlNumberLike = regexp.MustCompile(`^[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?$`)

// ---- writing -------------------------------------------------------------------------------------------------------

var yamlPlain = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./-]*$`)

func yamlFormat(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		lower := strings.ToLower(x)
		if yamlPlain.MatchString(x) && lower != "true" && lower != "false" && lower != "null" && !yamlNumberLike.MatchString(x) {
			return x
		}
		return strconv.Quote(x)
	case []string:
		parts := make([]string, len(x))
		for i, s := range x {
			parts[i] = yamlFormat(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(x))
		for i, s := range x {
			parts[i] = yamlFormat(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return strconv.Quote(fmt.Sprint(v))
}

func yamlIndentOf(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

func yamlSignificant(l string) bool {
	t := strings.TrimSpace(l)
	return t != "" && !strings.HasPrefix(t, "#")
}

// yamlFindKey is the line in [lo, hi) that holds the setting at this indent.
func yamlFindKey(lines []string, lo, hi, indent int, key string) int {
	for j := lo; j < hi; j++ {
		if !yamlSignificant(lines[j]) || yamlIndentOf(lines[j]) != indent {
			continue
		}
		t := strings.TrimSpace(lines[j])
		for _, k := range []string{key, `"` + key + `"`, "'" + key + "'"} {
			if t == k+":" || strings.HasPrefix(t, k+": ") || strings.HasPrefix(t, k+":\t") {
				return j
			}
		}
	}
	return -1
}

// yamlBlockEnd is one past the last line that belongs to the setting on line idx: what is indented below it, or the list
// items written at its own indent. Comments and blank lines after the last such line are not part of it.
func yamlBlockEnd(lines []string, idx, hi int) int {
	base := yamlIndentOf(lines[idx])
	last := idx
	for j := idx + 1; j < hi; j++ {
		if !yamlSignificant(lines[j]) {
			continue
		}
		ind := yamlIndentOf(lines[j])
		if ind > base || ind == base && strings.HasPrefix(strings.TrimSpace(lines[j]), "- ") {
			last = j
			continue
		}
		break
	}
	return last + 1
}

// yamlLastSignificant is where a new setting goes in [lo, hi): after the last real line of the range.
func yamlLastSignificant(lines []string, lo, hi int) int {
	pos := lo
	for j := lo; j < hi; j++ {
		if yamlSignificant(lines[j]) {
			pos = j + 1
		}
	}
	return pos
}

func yamlSplice(lines []string, from, to int, with []string) []string {
	out := append([]string{}, lines[:from]...)
	out = append(out, with...)
	return append(out, lines[to:]...)
}

// yamlSetValue sets the setting at path to v in the text of the file, changing only that setting (or adding it, with
// the comment that says what it does, at the end of the group it belongs to). Everything else stays as it is.
func yamlSetValue(text string, path []string, v any) string {
	var lines []string
	if strings.TrimSpace(text) != "" {
		lines = strings.Split(strings.TrimRight(text, "\n"), "\n")
	}
	lo, hi, indent := 0, len(lines), 0
	for d, key := range path {
		idx := yamlFindKey(lines, lo, hi, indent, key)
		if idx < 0 {
			pos := yamlLastSignificant(lines, lo, hi)
			var add []string
			if indent == 0 && len(lines) > 0 {
				add = append(add, "")
			}
			for i := d; i < len(path); i++ {
				pad := strings.Repeat(" ", indent+2*(i-d))
				if doc := configDocFor(strings.Join(path[:i+1], ".")); doc != "" {
					add = append(add, pad+"# "+doc)
				}
				if i == len(path)-1 {
					add = append(add, pad+yamlFormat(path[i])+": "+yamlFormat(v))
				} else {
					add = append(add, pad+yamlFormat(path[i])+":")
				}
			}
			return strings.Join(yamlSplice(lines, pos, pos, add), "\n") + "\n"
		}
		end := yamlBlockEnd(lines, idx, hi)
		colon := strings.Index(lines[idx], ":")
		head := lines[idx][:colon+1]
		rest := lines[idx][colon+1:]
		comment := ""
		if cut := yamlStripComment(rest); len(cut) < len(rest) {
			comment = rest[len(cut):] // the spaces before it, too
		}
		if d == len(path)-1 {
			lines = yamlSplice(lines, idx, end, []string{head + " " + yamlFormat(v) + comment})
			return strings.Join(lines, "\n") + "\n"
		}
		if strings.TrimSpace(yamlStripComment(rest)) != "" { // it holds a value, and it has to become a group
			lines = yamlSplice(lines, idx, end, []string{head + comment})
			end = idx + 1
		}
		child := indent + 2
		for j := idx + 1; j < end; j++ {
			if yamlSignificant(lines[j]) {
				child = yamlIndentOf(lines[j])
				break
			}
		}
		lo, hi, indent = idx+1, end, child
	}
	return strings.Join(lines, "\n") + "\n"
}

// ---- the file --------------------------------------------------------------------------------------------------------

// rootFilePath is where the project keeps RootFile: the folder that holds the memory repository.
func rootFilePath(mem string) string { return filepath.Join(filepath.Dir(mem), RootFile) }

// readConfigText is the text of the settings file ("" when the project has none).
func readConfigText(mem string) string {
	b, _ := os.ReadFile(rootFilePath(mem))
	return string(b)
}

// readConfigObj reads the settings: empty when there is no file. It fails with what is wrong with the file.
func readConfigObj(mem string) (Obj, error) {
	obj, err := ParseConfig(readConfigText(mem))
	if err != nil {
		return nil, fmt.Errorf("%s: %v", RootFile, err)
	}
	return obj, nil
}

type cfgSet struct {
	path  []string
	value any
}

func set(path string, v any) cfgSet { return cfgSet{strings.Split(path, "."), v} }

// updateConfig changes settings in the project's file, keeping the rest of it as it is (a missing file is made, with its
// header), and writes it only when something changed. It reports whether it wrote. It does not commit: the file is the
// project's.
func updateConfig(mem string, sets ...cfgSet) bool {
	text := readConfigText(mem)
	orig := text
	if strings.TrimSpace(text) == "" {
		text = configHeader
	} else if _, err := ParseConfig(text); err != nil {
		Fail("%s: %v", RootFile, err)
	}
	for _, s := range sets {
		text = yamlSetValue(text, s.path, s.value)
	}
	if text == orig {
		return false
	}
	WriteFile(rootFilePath(mem), text)
	return true
}

// EnsureDefaultConfig writes the settings that are missing from the project's file with their default values (and the
// comment that says what each does), so the file shows everything that can be set. What is there is never changed, and
// "root" is left to SetRootFolder. It reports whether it wrote the
// file. It does not commit: the file is the project's.
func EnsureDefaultConfig(mem string) bool {
	obj, err := readConfigObj(mem)
	if err != nil {
		Fail("%v", err)
	}
	var sets []cfgSet
	for _, d := range configSpec {
		if d.def == nil {
			continue
		}
		if parts := strings.Split(d.path, "."); !isSet(obj, parts) {
			sets = append(sets, cfgSet{parts, d.def})
		}
	}
	return updateConfig(mem, sets...)
}

// isSet says whether the setting at path is in the settings (or a value that is not a group is where its group should be:
// that is the user's, so nothing is added under it).
func isSet(obj Obj, path []string) bool {
	cur := obj
	for i, p := range path {
		v, ok := cur[p]
		if !ok {
			return false
		}
		if i == len(path)-1 {
			return true
		}
		next, isMap := v.(map[string]any)
		if !isMap {
			return true // a value where a group should be: it is the user's, so nothing is added under it
		}
		cur = next
	}
	return false
}
