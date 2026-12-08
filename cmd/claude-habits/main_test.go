package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHook(t *testing.T) {
	rulesPath := filepath.Join(t.TempDir(), "rules.json")
	rules := `[{"tool": "cwq", "shapes": ["aws logs start-query"], "message": "Use cwq.", "block": true},
	           {"tool": "git across", "shapes": ["git show"], "match": "\\bfor\\b", "message": "Try git across."}]`
	if err := os.WriteFile(rulesPath, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	hook := func(command string) map[string]any {
		t.Helper()
		event, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": command}})
		var out bytes.Buffer
		if err := run([]string{"hook", "--rules", rulesPath}, bytes.NewReader(event), &out); err != nil {
			t.Fatal(err)
		}
		if out.Len() == 0 {
			return nil
		}
		var answer struct {
			Output map[string]any `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			t.Fatalf("%q: %v", out.String(), err)
		}
		return answer.Output
	}

	blocked := hook("aws logs start-query --query-string q")
	if blocked["permissionDecision"] != "deny" || blocked["hookEventName"] != "PreToolUse" ||
		!strings.HasPrefix(blocked["permissionDecisionReason"].(string), "Use cwq.") {
		t.Errorf("block: got %v", blocked)
	}
	hinted := hook("for r in a b; do git -C $r show HEAD:x; done")
	if hinted["additionalContext"] != "Try git across." || hinted["permissionDecision"] != nil {
		t.Errorf("hint: got %v", hinted)
	}
	if passed := hook("git status"); passed != nil {
		t.Errorf("pass: got %v", passed)
	}
}

func TestHookWithoutRulesLetsEverythingRun(t *testing.T) {
	event := strings.NewReader(`{"tool_input": {"command": "aws logs start-query"}}`)
	var out bytes.Buffer
	if err := run([]string{"hook", "--rules", filepath.Join(t.TempDir(), "none.json")}, event, &out); err != nil || out.Len() != 0 {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestAdoptionNeedsRules(t *testing.T) {
	args := []string{"adoption", "--rules", filepath.Join(t.TempDir(), "none.json"), "--dir", t.TempDir()}
	if err := run(args, strings.NewReader(""), &bytes.Buffer{}); err == nil {
		t.Fatal("no error without a rules file")
	}
}

func TestParseSince(t *testing.T) {
	good := map[string]time.Duration{"": 0, "30d": 30 * 24 * time.Hour, "12h": 12 * time.Hour, "90m": 90 * time.Minute}
	for text, want := range good {
		if got, err := parseSince(text); err != nil || got != want {
			t.Errorf("parseSince(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"d", "-3d", "0d", "soon", "-1h"} {
		if _, err := parseSince(text); err == nil {
			t.Errorf("parseSince(%q) gave no error", text)
		}
	}
}

func TestParseArgsTakesFlagsOnEitherSide(t *testing.T) {
	opts, err := parseArgs([]string{"--top", "5", "sequences", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.command != "sequences" || opts.top != 5 || !opts.json {
		t.Fatalf("got %+v", opts)
	}
	if _, err := parseArgs([]string{"sequence"}); err == nil {
		t.Fatal("no error for an unknown command")
	}
}
