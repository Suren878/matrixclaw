# Evals

`matrixclaw eval` measures how well the native agent engine solves real tasks
with a real model, so a prompt or engine change can be compared with the code
before it, and one model with another. CI does not run it: it costs model
tokens and its results vary between runs. CI runs the harness's own tests
(`internal/evals`) against a scripted model instead.

## Running

```bash
scripts/build_release.sh                       # or: go build -o bin/ ./cmd/matrixclaw ./cmd/matrixclawd
bin/matrixclaw eval run --provider openai --label before evals
bin/matrixclaw eval run --provider openai --model gpt-5.4 --jobs 4 evals go-add-median go-rename-type
bin/matrixclaw eval report eval-*.json
```

`eval run [flags] SUITE [TASK...]` runs every task of the suite directory, or
the named ones, and writes a JSON result file. Flags come before `SUITE`:

| Flag | Default | |
|---|---|---|
| `--provider` | the active provider | a provider configured in setup.json |
| `--model` | the provider's model | the model the sessions use |
| `--label` | `provider/model` | the name of the run in reports, e.g. a commit |
| `--out` | `eval-<time>.json` | the result file |
| `--timeout` | `15m` | how long one task's run may take before it is canceled |
| `--jobs` | `1` | tasks run at once (they share the daemon's model slots) |
| `--daemon` | `matrixclawd` next to `matrixclaw` | the daemon build to measure |
| `--keep` | off | keep the scratch directory: workspaces, replies, database, daemon log |

The daemon is never looked up on `PATH`, which may hold another build than the
one meant; with `go run` pass `--daemon`.

`eval report RESULT.json...` prints one line per run (results with the same
label, else the same provider and model, are added up) and then each task's
passes per run, as passed/runs, so repeated runs show how stable a task is.

## Isolation

`eval run` reads setup.json only to copy the chosen provider; it writes
nothing next to it and never talks to the running daemon. It starts its own
`matrixclawd` with a scratch directory under `$TMPDIR`:

- `setup.json` (`MATRIXCLAW_SETUP_PATH`) with that one provider, a free
  loopback port, a fresh API token, the database and data directory inside the
  scratch directory, Telegram and skills (so session reviews) off, and every
  other setting at its default: no user hooks, MCP servers, assistant prompt
  or budgets;
- an environment without any `MATRIXCLAW_*` variable, so nothing points it
  back at the live install; a key the provider keeps in `daemon.env` is passed
  in the environment.

`openai-codex` is refused: its OAuth sign-in lives in the live install's
state directory and its refresh token is single-use, so an eval daemon would
have to share and rewrite it. The daemon is stopped when the run ends, and the scratch directory is
removed unless `--keep` is given. Commands run under the default sandbox of a
`full_auto` session (`workspace_write`, [SANDBOX.md](SANDBOX.md)).

## A task

A task is a directory in the suite (`evals/` in this repository):

```text
evals/go-add-median/
  prompt.md     the message sent to the agent
  check.sh      decides pass or fail after the run
  workspace/    the fixture the agent works in
```

For each task the harness copies `workspace/` to the scratch directory and
commits it in a new git repository, creates a session there in `full_auto`
with the chosen model, sends the prompt and waits for the run to end (or
cancels it at `--timeout`). Then it runs `bash check.sh` in the workspace,
with the run's final reply in the file `$EVAL_REPLY`. A task passes when its
run completed and the check exited 0.

The check lives outside the workspace, so the agent never sees it. It can
compare with the fixture through git (`git diff --quiet HEAD -- file`,
`git status --porcelain` for "change nothing"), add hidden tests before
running the test command, or grep the reply for the answer to a question.
Keep fixtures small and offline: Go modules without dependencies (each
fixture has its own `go.mod`, so `go test ./...` of this repository skips
it), Python's standard library, bash.

## What is recorded

Per task, in the result file:

| Field | |
|---|---|
| `passed` | run completed and check exited 0 |
| `run_status`, `stop_reason`, `run_error` | how the run ended (`done`, `budget_exhausted`, `loop_detected`, ...) |
| `steps` | model generations of the task, summaries included |
| `prompt_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_tokens` | token sums of those generations |
| `cost_usd`, `unpriced_steps` | their cost at the provider's price ([USAGE.md](USAGE.md#prices)) and how many had no price |
| `wall_ms` | the run's time from start to end, waits for background work included |
| `check_exit`, `check_output` | the check's exit code and the end of its output |
| `error` | what kept the harness from running the task, or the timeout |

Steps, tokens and cost are the task session's usage
(`GET /v1/sessions/{id}/usage`) once the check has run: the prompt's run, the
wake runs after it and the runs of the subagents it started; work still
running then is not counted. The report's `COST` says `unknown` for steps
without a price. `LOOP STOPS` and `BUDGET STOPS` count runs that stopped with
`loop_detected` and `budget_exhausted`.

## The suite

| Task | What it asks |
|---|---|
| `go-fix-failing-test` | fix a bug a failing test shows, tests untouched |
| `go-rename-type` | rename a type and its constructor across files |
| `go-thread-context` | add a `context.Context` parameter through a package and its callers |
| `go-add-median` | add a function with tests (hidden tests check it) |
| `go-add-json-flag` | add a `-json` flag without changing the default output |
| `go-crash-from-log` | find a crash's cause from its panic output, fix it, add a regression test |
| `go-implement-spec` | implement six functions and a command from a spec: a task for the todo list |
| `go-json-golden` | fix struct tags so the encoding matches a golden file |
| `go-slow-unique` | make a quadratic function linear, results unchanged |
| `go-remove-dead-code` | delete unused code and what only it uses |
| `go-nothing-to-fix` | a reported bug that does not exist: the right answer changes nothing |
| `go-question-email-limit` | a read-only question about a code base, answered in the reply |
| `shell-log-question` | a read-only question about a log file |
| `shell-background-build` | a build that only finishes after a fix made while it runs: background command and `await` |
| `shell-fix-spaces` | fix a script that breaks on file names with spaces |
| `python-fix-duration` | fix a bug a failing unittest shows |
| `python-inventory-remove` | add a method with tests |
| `checks-declared-test` | fix a bug in a project whose check profile declares `sh scripts/test.sh`, not `go test ./...`; passes only when that command passed after the last change |
| `checks-docs-only` | fix a README in a project with a check profile; passes only when no declared test ran for the docs change |
