package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseConfigReadsTheSubsetTheFileUses(t *testing.T) {
	text := `# git-memory settings
root: docs/memory   # where the memories are
autoCommit: true
sessions:
  keepDays: 90
verify:
  enabled: false
  everyDays: 7
briefing:
  always: [rule, "my kind", 'other']
  maxChars: 4000
  more:
    - one
    - two
quoted: "a: b # not a comment"
empty:
`
	got, err := ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	want := Obj{
		"root": "docs/memory", "autoCommit": true,
		"sessions": Obj{"keepDays": 90.0},
		"verify":   Obj{"enabled": false, "everyDays": 7.0},
		"briefing": Obj{"always": []any{"rule", "my kind", "other"}, "maxChars": 4000.0, "more": []any{"one", "two"}},
		"quoted":   "a: b # not a comment",
		"empty":    nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
}

func TestParseConfigRefusesWhatItDoesNotUnderstand(t *testing.T) {
	for name, text := range map[string]string{
		"tab":        "root: a\nsessions:\n\tkeepDays: 1\n",
		"anchor":     "root: &a docs\n",
		"multi-line": "root: |\n  docs\n",
		"no colon":   "just some words\n",
		"duplicate":  "root: a\nroot: b\n",
		"group list": "briefing:\n  always:\n    - a: 1\n",
		"open list":  "briefing:\n  always: [a, b\n",
		"deeper":     "root: a\n    autoCommit: true\n",
		"flow group": "verify: {keepDays: 1}\n",
	} {
		if _, err := ParseConfig(text); err == nil {
			t.Errorf("%s: expected an error for %q", name, text)
		}
	}
}

func TestYamlSetValueChangesOneSettingAndKeepsTheRest(t *testing.T) {
	text := "# mine\nroot: docs/memory  # keep this\n\n# the upkeep\nverify:\n  enabled: true   # on\n  keepDays: 30\n\nbriefing:\n  always:\n    - rule\n    - fact\n  maxChars: 6000\n"
	got := yamlSetValue(text, []string{"verify", "keepDays"}, 5)
	if want := strings.Replace(text, "keepDays: 30", "keepDays: 5", 1); got != want {
		t.Errorf("replacing a value:\n%s\nwant\n%s", got, want)
	}
	got = yamlSetValue(text, []string{"verify", "enabled"}, false)
	if !strings.Contains(got, "enabled: false   # on") {
		t.Errorf("the comment after a value is kept:\n%s", got)
	}
	got = yamlSetValue(text, []string{"briefing", "always"}, []string{"rule", "procedure"})
	if !strings.Contains(got, "always: [rule, procedure]\n  maxChars: 6000") || strings.Contains(got, "- fact") {
		t.Errorf("a list is replaced as a whole:\n%s", got)
	}
	got = yamlSetValue(text, []string{"verify", "everyDays"}, 7)
	if !strings.Contains(got, "  keepDays: 30\n  # how often the pages are checked again\n  everyDays: 7\n\nbriefing:") {
		t.Errorf("a missing setting joins its group, with its comment:\n%s", got)
	}
	got = yamlSetValue(text, []string{"sessions", "keepDays"}, 90)
	if !strings.HasSuffix(got, "\n# housekeeping for session pages (git-memory agent sessions prune, /memory-prune)\nsessions:\n  # a session page older than this many days can be pruned into a digest in archive/; 0 never\n  keepDays: 90\n") {
		t.Errorf("a missing group is added at the end:\n%s", got)
	}
	if !strings.HasPrefix(got, "# mine\nroot: docs/memory  # keep this\n") {
		t.Errorf("the top of the file is untouched:\n%s", got)
	}
	// whatever it writes can be read back
	if obj, err := ParseConfig(got); err != nil || AsObj(obj["sessions"])["keepDays"] != 90.0 {
		t.Errorf("not readable: %v %#v", err, obj)
	}
}
