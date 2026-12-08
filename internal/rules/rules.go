// Package rules points raw commands at the tool made to replace them. The hook uses the rules
// to block a command or add a hint; the adoption report counts how often each tool ran and
// how often the raw commands still did.
package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iasonS/claude-habits/internal/habits"
	"github.com/iasonS/claude-habits/internal/transcript"
)

// Escape anywhere in a command lets it through every rule. Written as "# raw-ok: <reason>",
// it records in the transcript what the tool could not do.
const Escape = "raw-ok"

// Rule names a tool and the raw commands it replaces.
type Rule struct {
	Tool    string   `json:"tool"`            // the tool's shape, such as "cwq" or "git across"
	Shapes  []string `json:"shapes"`          // shapes of the raw commands, such as "aws logs start-query"
	Match   string   `json:"match,omitempty"` // a pattern the whole command must also match
	Message string   `json:"message"`         // what Claude is told to use instead
	Block   bool     `json:"block,omitempty"` // block the command; otherwise only add the message

	pattern *regexp.Regexp
}

// Verdict is what the hook does with one command.
type Verdict struct {
	Block string   // why the command is blocked; empty lets it run
	Hints []string // messages of the matching rules that do not block
}

// Usage is how one tool was used, and how often the raw commands it replaces still ran:
// since its first use, or in the whole period when it was never used.
type Usage struct {
	Tool  string    `json:"tool"`
	First time.Time `json:"first_use,omitzero"`
	Last  time.Time `json:"last_use,omitzero"`
	Days  int       `json:"days"`   // days with at least one call of the tool
	Calls int       `json:"calls"`  // calls that ran the tool
	Raw   int       `json:"raw"`    // calls that ran the raw commands instead
	RawOK int       `json:"raw_ok"` // raw calls let through with the escape
}

// Load reads the rules from a JSON file holding a list of rules. A missing file has none.
func Load(path string) ([]Rule, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rules []Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i := range rules {
		if err := rules[i].compile(); err != nil {
			return nil, fmt.Errorf("%s: rule %d: %w", path, i+1, err)
		}
	}
	return rules, nil
}

func (r *Rule) compile() error {
	if r.Tool == "" || len(r.Shapes) == 0 || r.Message == "" {
		return errors.New("a rule needs tool, shapes and message")
	}
	if r.Match == "" {
		return nil
	}
	var err error
	r.pattern, err = regexp.Compile(r.Match)
	return err
}

// matches reports whether a command, given with its shapes, runs what the rule replaces.
func (r Rule) matches(command string, shapes []string) bool {
	if !slices.ContainsFunc(shapes, func(s string) bool { return slices.Contains(r.Shapes, s) }) {
		return false
	}
	return r.pattern == nil || r.pattern.MatchString(command)
}

// Check finds what the hook does with a command: the first blocking rule that matches blocks
// it, and every other matching rule adds its message as a hint.
func Check(rules []Rule, command string) Verdict {
	var verdict Verdict
	if strings.Contains(command, Escape) {
		return verdict
	}
	shapes := habits.Shapes(command, true)
	for _, r := range rules {
		if !r.matches(command, shapes) {
			continue
		}
		if r.Block {
			return Verdict{Block: fmt.Sprintf("%s If %s cannot do this, add a comment '# %s: <what %s lacks>' and run it again.",
				r.Message, r.Tool, Escape, r.Tool)}
		}
		verdict.Hints = append(verdict.Hints, r.Message)
	}
	return verdict
}

// Adoption reports each tool of the rules, in the order the rules name them.
func Adoption(rules []Rule, calls []transcript.Call) []Usage {
	shapes := make([][]string, len(calls))
	for i, c := range calls {
		shapes[i] = habits.Shapes(c.Command, true)
	}
	var usages []Usage
	for _, tool := range tools(rules) {
		usage := toolUse(tool, calls, shapes)
		countRaw(&usage, rulesFor(rules, tool), calls, shapes)
		usages = append(usages, usage)
	}
	return usages
}

func toolUse(tool string, calls []transcript.Call, shapes [][]string) Usage {
	usage := Usage{Tool: tool}
	days := map[string]bool{}
	for i, c := range calls {
		if !runs(shapes[i], tool) {
			continue
		}
		usage.Calls++
		days[c.Time.Local().Format(time.DateOnly)] = true
		if usage.First.IsZero() || c.Time.Before(usage.First) {
			usage.First = c.Time
		}
		if c.Time.After(usage.Last) {
			usage.Last = c.Time
		}
	}
	usage.Days = len(days)
	return usage
}

// countRaw counts the calls since the tool's first use that one of its rules matches, once each.
func countRaw(usage *Usage, rules []Rule, calls []transcript.Call, shapes [][]string) {
	for i, c := range calls {
		if c.Time.Before(usage.First) {
			continue
		}
		if !slices.ContainsFunc(rules, func(r Rule) bool { return r.matches(c.Command, shapes[i]) }) {
			continue
		}
		if strings.Contains(c.Command, Escape) {
			usage.RawOK++
			continue
		}
		usage.Raw++
	}
}

// runs reports whether one of the shapes is the tool, with or without subcommand words.
func runs(shapes []string, tool string) bool {
	return slices.ContainsFunc(shapes, func(s string) bool { return s == tool || strings.HasPrefix(s, tool+" ") })
}

func tools(rules []Rule) []string {
	var names []string
	for _, r := range rules {
		if !slices.Contains(names, r.Tool) {
			names = append(names, r.Tool)
		}
	}
	return names
}

func rulesFor(rules []Rule, tool string) []Rule {
	var kept []Rule
	for _, r := range rules {
		if r.Tool == tool {
			kept = append(kept, r)
		}
	}
	return kept
}
