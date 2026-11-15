# Project checks

A project declares the commands that verify a change in
`.matrixclaw/checks.json`: how it is built, tested, linted, type-checked or
format-checked, where each command runs and which files it covers. The native
agent is told these commands instead of guessing them, and the engine's
completion check asks for exactly the declared checks that cover the files a
run changed.

```json
{"checks": [
  {"name": "test", "command": "go test ./...", "timeout": 600, "paths": ["*.go", "go.mod", "go.sum"]},
  {"name": "lint", "command": "golangci-lint run", "paths": ["*.go", ".golangci.yml"]},
  {"name": "web", "command": "pnpm test", "dir": "clients/web", "paths": ["clients/web/**"]}
]}
```

Code: `internal/workspace/checks.go` (the file), `internal/agent/verify.go`
and `completion.go` (the check), `internal/agent/prompt/checks.go` (what the
model reads).

## The file

The file is found from the session's working directory up to the root of its
git repository (outside a repository only the working directory is looked
at), like `.matrixclaw/hooks.json` and `.matrixclaw/agents/`. The directory
holding `.matrixclaw/` is the project directory. One file applies to a run:
a monorepo declares its parts' checks in one file with `dir` and `paths`.

| Key | |
|---|---|
| `name` | required, unique: letters, digits, `.`, `_`, `-`, at most 40 |
| `command` | required: one bash command line, run as written |
| `dir` | where it runs, relative to the project directory (default: the project directory); it may not leave the project |
| `timeout` | seconds, 0 to 3600; the model passes it as bash's `timeout` (0: bash's default of 10 minutes) |
| `paths` | the files it covers, globs relative to the project directory (a pattern without a slash matches a name at any depth, as in `.gitignore`); none means every file but docs (`.md`, `.txt`, `.rst`, `.adoc`, ...) |

Reading is strict, like setup.json: an unknown key, a missing name or
command, a name used twice, a command that is not a bash line, a `dir`
outside the project, a timeout out of range, an empty pattern, no checks or
more than 20 make the whole file invalid. An invalid file declares nothing:
the run gets the check without a profile, and its prompt names the file and
the error.

The file is read once when a run starts (and when it resumes), for its
prompt and its check alike; a change takes effect from the next run.

## What the model sees

A coding run with bash gets a "Project checks" section in its system prompt,
after the project instructions: each check with its command, directory,
timeout and the files it covers, and the rule to run a check exactly as
written, in its directory, with its timeout and without piping it into
another command, so its exit code is the check's. Runs that can edit are told
to run every check covering a file they changed before they finish. The
section changes only when the file does, so the cached prompt prefix stays.

Subagents get the same section from their working directory (a worktree
child reads its worktree's copy). The `verify` type takes its commands from
it before looking for any elsewhere.

## The completion check

With a valid profile, the engine tracks the declared checks instead of
guessing at build and test commands:

- A successful `edit`, `multiedit`, `write` or `apply_patch` makes the
  checks covering each file it changed pending. A file outside the project,
  or one no check covers (a README under the default paths), makes none
  pending. A bash command that may write files (a redirection into the tree,
  `sed -i`, `mv`, `git checkout`, ...) makes every check pending, since
  which files it wrote is unknown.
- A successful foreground bash command that ran a declared command clears
  that check. It counts when the check's command, as written (spacing,
  comments and output redirections such as `2>&1` aside), is part of the &&
  chain of the line's last statement and runs in the check's directory,
  reached through the call's `working_dir` or `cd` before it. `cd web &&
  pnpm test`, `go vet ./... && go test ./...` and `go test ./... 2>&1` count
  for their checks; `go test ./... | tail`, `go test ./... || true`, `go test
  ./...; echo done` and a background run do not, because their exit status
  is not the check's.
- When the model replies without tools while checks are pending, the reply
  is held back once a run, with the pending checks' exact commands and
  directories, and the model goes on. Like the check without a profile, this
  needs budget left and bash in the run.

Without a profile, the check is the heuristic one ([ARCHITECTURE.md](ARCHITECTURE.md#agent-engine)):
files changed after the run's last successful command that looks like a
build, test, lint or type check hold the reply back once.

## Trust: the engine never runs the checks

A cloned repository's `checks.json` is untrusted input, like its
`AGENTS.md`. So the profile only informs: the engine never runs a declared
command itself. Every check runs as the model's bash call, which meets the
session's permission rules, mode, PreToolUse hooks and shell sandbox like any
other command, and asks for approval wherever the same command typed by the
model would. A project file therefore cannot run a command the session would
not have run, and it needs no trust step of its own. In `full_auto`, where
every call runs without asking, a profile weighs what an `AGENTS.md` asking
the model to run a command weighs: open untrusted repositories in another
mode.

Running the checks in the engine when a run would end, as a session goal's
check command does through the `Verifier` port, was left out for that reason:
the goal's command is set by the owner, while a project file is not, and
running it unconfirmed outside the sandbox would make a cloned repository a
way to run commands. Giving it the hooks' trust step (the owner confirms the
file's SHA256) would make it safe, but would also run every check at every
end, held back or not, in sessions that may not want to pay for a full test
suite; asking the model costs one held-back reply and lets the model run the
narrow check first. A goal that must not end before a command passes keeps
using `/goal --check`.

## Creating the profile

`/checks` asks the agent in the current session to find the project's
commands (project instructions, Makefile, `package.json` scripts, `go.mod`,
`pyproject.toml`, `Cargo.toml`, CI config), try them, and propose the file
in its reply, writing it only after the user confirms; `/checks <text>` adds
a note to the request. The write is an ordinary `write` call, so it also asks
for approval where file writes do. The file can of course be written by hand.
