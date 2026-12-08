package rules

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/iasonS/claude-habits/internal/transcript"
)

const exampleRules = `[
  {
    "tool": "cwq",
    "shapes": ["aws logs start-query", "aws logs get-query-results"],
    "message": "Use cwq.",
    "block": true
  },
  {
    "tool": "jkr",
    "shapes": ["curl"],
    "match": "jenkins\\.example\\.com",
    "message": "Use jkr.",
    "block": true
  },
  {
    "tool": "git across",
    "shapes": ["git show", "git grep"],
    "match": "\\bfor\\s+\\w+\\s+in\\b",
    "message": "Try git across."
  }
]`

func loadExample(t *testing.T) []Rule {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.json")
	if err := os.WriteFile(path, []byte(exampleRules), 0o600); err != nil {
		t.Fatal(err)
	}
	rules, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestLoadWithoutFileHasNoRules(t *testing.T) {
	rules, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || rules != nil {
		t.Fatalf("got %v, %v", rules, err)
	}
}

func TestLoadRejectsIncompleteRules(t *testing.T) {
	bad := map[string]string{
		"no tool":     `[{"shapes": ["curl"], "message": "m"}]`,
		"no shapes":   `[{"tool": "t", "message": "m"}]`,
		"no message":  `[{"tool": "t", "shapes": ["curl"]}]`,
		"bad pattern": `[{"tool": "t", "shapes": ["curl"], "message": "m", "match": "("}]`,
		"not a list":  `{"tool": "t"}`,
	}
	for name, text := range bad {
		path := filepath.Join(t.TempDir(), "rules.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestCheck(t *testing.T) {
	rules := loadExample(t)
	cases := []struct {
		name, command string
		blocked       bool
		hints         int
	}{
		{"raw query", `Q=$(aws --profile dev logs start-query --query-string "fields @message")`, true, 0},
		{"jenkins curl", `J=https://jenkins.example.com; for b in dev prod; do curl -s "$J/job/$b/api/json"; done`, true, 0},
		{"other curl", `curl -s https://api.github.com/zen`, false, 0},
		{"git loop", `for r in a b; do git -C $r show origin/prod:Makefile; done`, false, 1},
		{"one git show", `git show origin/prod:Makefile`, false, 0},
		{"mention in grep", `grep -n "aws logs start-query" notes.md`, false, 0},
		{"mention in heredoc", "python3 - <<'EOF'\naws logs start-query\nEOF", false, 0},
		{"escape", `aws logs start-query --query-string q  # raw-ok: needs stats over 10k rows`, false, 0},
		{"the tool itself", `cwq -g /app --since 2h 'fields @message'`, false, 0},
	}
	for _, c := range cases {
		verdict := Check(rules, c.command)
		if (verdict.Block != "") != c.blocked || len(verdict.Hints) != c.hints {
			t.Errorf("%s: got %+v", c.name, verdict)
		}
	}
}

func TestCheckBlockNamesTheEscape(t *testing.T) {
	verdict := Check(loadExample(t), "aws logs get-query-results --query-id 1")
	if !strings.HasPrefix(verdict.Block, "Use cwq.") || !strings.Contains(verdict.Block, "raw-ok") {
		t.Fatalf("got %q", verdict.Block)
	}
}

func TestAdoption(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.Local) }
	calls := []transcript.Call{
		{Time: day(1, 9), Command: "aws logs start-query --query-string q"}, // before cwq existed
		{Time: day(2, 9), Command: "cwq -g /app 'fields @message'"},
		{Time: day(2, 10), Command: "cwq -g /app 'stats count()'"},
		{Time: day(3, 9), Command: "aws logs start-query --query-string q; aws logs get-query-results --query-id 1"},
		{Time: day(4, 9), Command: "aws logs start-query --query-string q # raw-ok: why"},
		{Time: day(5, 9), Command: "cwq -g /app 'fields @message'"},
		{Time: day(5, 10), Command: "for r in a b; do git -C $r show origin/prod:Makefile; done"},
	}
	want := []Usage{
		{Tool: "cwq", First: day(2, 9), Last: day(5, 9), Days: 2, Calls: 3, Raw: 1, RawOK: 1},
		{Tool: "jkr"},
		{Tool: "git across", Raw: 1},
	}
	if got := Adoption(loadExample(t), calls); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
