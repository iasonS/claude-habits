// claude-habits ranks the shell commands Claude Code ran through its Bash tool, so the
// repeated chores can become a script, an alias or a permission rule.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iasonS/claude-habits/internal/habits"
	"github.com/iasonS/claude-habits/internal/rules"
	"github.com/iasonS/claude-habits/internal/transcript"
)

const usageText = `Usage: claude-habits [report|sequences|allowlist|adoption|hook] [flags]

  report     the most frequent command shapes (the default)
  sequences  shapes that often run one right after the other
  allowlist  frequent read-only shapes as Claude Code permission rules
  adoption   per tool in the rules file: how often it ran, and how often the raw commands it
             replaces still ran
  hook       a Claude Code PreToolUse hook for Bash: blocks or adds a hint to raw commands that
             a rule names

Flags:
`

var commands = map[string]bool{"report": true, "sequences": true, "allowlist": true, "adoption": true, "hook": true}

type options struct {
	command string
	dir     string
	rules   string
	project string
	since   time.Duration
	top     int
	json    bool
	all     bool
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "claude-habits:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	opts, err := parseArgs(args)
	if err != nil {
		return err
	}
	if opts.command == "hook" {
		return runHook(opts.rules, in, out)
	}
	var toolRules []rules.Rule
	if opts.command == "adoption" {
		if toolRules, err = loadRequired(opts.rules); err != nil {
			return err
		}
	}

	filter := transcript.Filter{Project: opts.project}
	if opts.since > 0 {
		filter.Since = time.Now().Add(-opts.since)
	}
	calls, err := transcript.Read(opts.dir, filter)
	if err != nil {
		return err
	}
	shaped := shapeCalls(calls, opts.all)
	if !opts.json {
		fmt.Fprintf(out, "%d Bash calls in %d sessions\n\n", len(calls), countSessions(calls))
	}

	switch opts.command {
	case "sequences":
		return printPairs(out, first(habits.Sequences(shaped), opts.top), opts.json)
	case "allowlist":
		return printAllowlist(out, first(habits.ReadOnly(habits.Top(shaped)), opts.top), opts.json)
	case "adoption":
		return printAdoption(out, rules.Adoption(toolRules, calls), opts.json)
	default:
		return printCounts(out, first(habits.Top(shaped), opts.top), opts.json)
	}
}

// parseArgs accepts the flags before or after the command name.
func parseArgs(args []string) (options, error) {
	opts := options{command: "report"}
	home, _ := os.UserHomeDir()
	flags := flag.NewFlagSet("claude-habits", flag.ExitOnError)
	flags.StringVar(&opts.dir, "dir", filepath.Join(home, ".claude", "projects"), "directory with the Claude Code transcripts")
	flags.StringVar(&opts.rules, "rules", filepath.Join(home, ".config", "claude-habits", "rules.json"), "file with the rules for adoption and hook")
	flags.StringVar(&opts.project, "project", "", "only commands run in a directory whose path contains this text")
	since := flags.String("since", "", "only calls from this recent period, such as 30d or 12h")
	flags.IntVar(&opts.top, "top", 25, "number of rows to print, 0 for all")
	flags.BoolVar(&opts.json, "json", false, "print JSON")
	flags.BoolVar(&opts.all, "all", false, "include shell noise such as cd, echo, grep and loop keywords")
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), usageText)
		flags.PrintDefaults()
	}

	flags.Parse(args)
	if flags.NArg() > 0 {
		opts.command = flags.Arg(0)
		flags.Parse(flags.Args()[1:])
	}
	if flags.NArg() > 0 {
		return opts, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if !commands[opts.command] {
		return opts, fmt.Errorf("unknown command %q; want report, sequences, allowlist, adoption or hook", opts.command)
	}

	var err error
	opts.since, err = parseSince(*since)
	return opts, err
}

// parseSince reads a period such as 30d, 12h or 90m; empty means no limit.
func parseSince(text string) (time.Duration, error) {
	if text == "" {
		return 0, nil
	}
	if days, found := strings.CutSuffix(text, "d"); found {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("--since %q: want a number of days such as 30d", text)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	period, err := time.ParseDuration(text)
	if err != nil || period <= 0 {
		return 0, fmt.Errorf("--since %q: want a period such as 30d or 12h", text)
	}
	return period, nil
}

func shapeCalls(calls []transcript.Call, withNoise bool) []habits.Call {
	shaped := make([]habits.Call, 0, len(calls))
	for _, c := range calls {
		shaped = append(shaped, habits.Call{
			Session:    c.Session,
			Transcript: c.Transcript,
			Shapes:     habits.Shapes(c.Command, withNoise),
		})
	}
	return shaped
}

func countSessions(calls []transcript.Call) int {
	sessions := map[string]bool{}
	for _, c := range calls {
		sessions[c.Session] = true
	}
	return len(sessions)
}

// first returns the first n items, or all of them when n is 0.
func first[T any](items []T, n int) []T {
	if n <= 0 || n >= len(items) {
		return items
	}
	return items[:n]
}

func printCounts(out io.Writer, counts []habits.Count, asJSON bool) error {
	if asJSON {
		return writeJSON(out, counts)
	}
	fmt.Fprintf(out, "%7s %8s  %s\n", "COUNT", "SESSIONS", "SHAPE")
	for _, c := range counts {
		fmt.Fprintf(out, "%7d %8d  %s\n", c.Count, c.Sessions, c.Shape)
	}
	return nil
}

func printPairs(out io.Writer, pairs []habits.Pair, asJSON bool) error {
	if asJSON {
		return writeJSON(out, pairs)
	}
	fmt.Fprintf(out, "%7s %8s  %s\n", "COUNT", "SESSIONS", "FIRST -> THEN")
	for _, p := range pairs {
		fmt.Fprintf(out, "%7d %8d  %s -> %s\n", p.Count, p.Sessions, p.First, p.Then)
	}
	return nil
}

// printAllowlist prints a table, or with JSON the part of settings.json that allows the shapes.
func printAllowlist(out io.Writer, counts []habits.Count, asJSON bool) error {
	if asJSON {
		rules := make([]string, 0, len(counts))
		for _, c := range counts {
			rules = append(rules, habits.Rule(c.Shape))
		}
		return writeJSON(out, map[string]any{"permissions": map[string]any{"allow": rules}})
	}
	fmt.Fprintf(out, "%7s %8s  %s\n", "COUNT", "SESSIONS", "RULE")
	for _, c := range counts {
		fmt.Fprintf(out, "%7d %8d  %s\n", c.Count, c.Sessions, habits.Rule(c.Shape))
	}
	return nil
}

func printAdoption(out io.Writer, usages []rules.Usage, asJSON bool) error {
	if asJSON {
		return writeJSON(out, usages)
	}
	fmt.Fprintf(out, "%-14s %-10s %-10s %5s %6s %5s %6s\n", "TOOL", "FIRST USE", "LAST USE", "DAYS", "CALLS", "RAW", "RAW-OK")
	for _, u := range usages {
		fmt.Fprintf(out, "%-14s %-10s %-10s %5d %6d %5d %6d\n", u.Tool, date(u.First), date(u.Last), u.Days, u.Calls, u.Raw, u.RawOK)
	}
	fmt.Fprintln(out, "\nRAW counts the calls that ran what the tool replaces, since its first use (in the whole period when it never ran).")
	return nil
}

func date(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format(time.DateOnly)
}

// runHook answers one PreToolUse event in Claude Code's hook format: a block for the first
// blocking rule that matches the command, otherwise the hints of the rules that match.
func runHook(rulesPath string, in io.Reader, out io.Writer) error {
	toolRules, err := rules.Load(rulesPath)
	if err != nil {
		return err
	}
	var event struct {
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if err := json.NewDecoder(in).Decode(&event); err != nil {
		return fmt.Errorf("reading the hook event: %w", err)
	}
	verdict := rules.Check(toolRules, event.ToolInput.Command)
	if verdict.Block != "" {
		return writeHookOutput(out, map[string]any{"permissionDecision": "deny", "permissionDecisionReason": verdict.Block})
	}
	if len(verdict.Hints) > 0 {
		return writeHookOutput(out, map[string]any{"additionalContext": strings.Join(verdict.Hints, "\n")})
	}
	return nil
}

func writeHookOutput(out io.Writer, fields map[string]any) error {
	fields["hookEventName"] = "PreToolUse"
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": fields})
}

func loadRequired(path string) ([]rules.Rule, error) {
	toolRules, err := rules.Load(path)
	if err != nil {
		return nil, err
	}
	if len(toolRules) == 0 {
		return nil, fmt.Errorf("no rules in %s; the README shows the format", path)
	}
	return toolRules, nil
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
