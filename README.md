# claude-habits

Shows which shell commands Claude Code runs again and again, so the repeated chores can become
a script, an alias or a permission rule. Once they are, it checks that Claude uses them.

It reads the session transcripts under `~/.claude/projects`, takes every command the assistant
ran through the Bash tool and reduces it to its shape: the program and its subcommand words,
without flags or arguments. `aws --profile dev logs start-query --query-string ...` becomes
`aws logs start-query`, and `kubectl -n web get pods -o wide` becomes `kubectl get pods`.
Compound commands are split on `&&`, `||`, `;`, `|` and newlines. Quoted strings, heredoc
bodies and comments are not read as commands.

## Run

    claude-habits                    # most frequent shapes, and in how many sessions they ran
    claude-habits sequences          # shapes that often run right after each other: script candidates
    claude-habits allowlist          # frequent read-only shapes as rules such as Bash(git log:*)
    claude-habits allowlist --json   # the same rules as a block to merge into settings.json
    claude-habits adoption           # per tool you made: how often it ran, and how often the raw
                                     # commands it replaces still did
    claude-habits hook               # a PreToolUse hook that blocks those raw commands or adds a hint

Flags work with every command:

    --since 30d      only calls from the last 30 days (12h and 90m work too)
    --project shop   only commands run in a directory whose path contains "shop"
    --top 50         rows to print, 0 for all (default 25)
    --all            include shell noise: cd, echo, grep, head, loop keywords and the like
    --json           print JSON
    --dir path       where the transcripts are (default ~/.claude/projects)
    --rules path     the rules for adoption and hook (default ~/.config/claude-habits/rules.json)

## Make Claude use the tools you made

Having a tool on the PATH is not enough: Claude often keeps running the raw commands it
replaced. The rules file names each tool and the raw commands it replaces. It is a JSON list:

    [
      {
        "tool": "cwq",
        "shapes": ["aws logs start-query", "aws logs get-query-results"],
        "message": "Use cwq for Logs Insights: cwq -g <group> --since 2h '<query>'.",
        "block": true
      },
      {
        "tool": "jkr",
        "shapes": ["curl"],
        "match": "jenkins\\.example\\.com",
        "message": "Use jkr instead of curl to Jenkins: jkr builds|status|log <job>.",
        "block": true
      },
      {
        "tool": "git across",
        "shapes": ["git show", "git grep", "git log"],
        "match": "\\bfor\\s+\\w+\\s+in\\b",
        "message": "This loops git over repos; git across does it in one call."
      }
    ]

- `tool` is the tool's shape, as `claude-habits` prints it.
- `shapes` are the shapes of the raw commands. A command matches when one of its commands has
  one of these shapes, so text in quotes, heredocs and comments never matches.
- `match` is optional: a regular expression the whole Bash command must also match, for a
  shape as broad as `curl`.
- `message` is what Claude is told. With `block` the command is refused, and Claude is told
  it can add `# raw-ok: <what the tool lacks>` to run it anyway; that comment then shows the
  missing feature in the transcripts. Without `block` the message is only added as a hint
  and the command runs.

Add the hook to `~/.claude/settings.json`:

    "hooks": {
      "PreToolUse": [
        { "matcher": "Bash", "hooks": [{ "type": "command", "command": "claude-habits hook" }] }
      ]
    }

Without a rules file the hook lets every command run. A rules file it cannot read does not
block commands either: the hook exits with an error and the command runs.

`claude-habits adoption --since 30d` reads the same rules and prints, per tool, its first and
last use, the days it ran, its calls, and the raw calls since its first use (in the whole
period when it never ran). Calls let through with `raw-ok` are counted on their own.

## What it does not do

- It counts what the assistant asked to run, including calls that were denied or failed.
- It sees only the Bash tool, not commands you typed yourself or other tools.
- Subcommand words are kept only for CLIs it knows, such as aws, gh, git, kubectl, docker,
  helm, terraform, go and npm. Any other program shows as its name alone.
- It reads commands; it does not run or expand them. Variables and functions stay as written.
- `allowlist` errs towards leaving things out, but a rule allows any arguments after its
  prefix, so read each one before you paste it. It never offers bare programs, script runners
  such as make, npm run or npx, or reads that can reveal credentials (secrets, tokens, config).
- It only reads local files and sends nothing anywhere.

## Build

Go runs in Docker, nothing to install:

    make test    # go vet and go test
    make build   # bin/claude-habits for this machine
