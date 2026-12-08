# Changelog

## v0.2.5

- **Subagents on another provider or model.** The `agent` tool takes
  `provider`, so a parent on a cloud model can start its children on a local
  server, or on another model of its own provider (`model: "gemma"`; a part
  of the name that fits one listed model is enough, and a wrong name comes
  back with the provider's model list). Without either the children run on
  the parent's own model. Owner agent files take `provider:` too. Guests'
  reply-once runs keep their children on their own provider. See
  [Subagents](docs/SUBAGENTS.md#the-childs-model).
- **Request limit per provider.** `providers[].concurrency` bounds one
  provider's model requests at once in place of `daemon.model_concurrency`,
  so ten children can share a local GPU while cloud providers keep the
  daemon's limit.
- **Owner agent types in chat.** The owner's agent files
  (`~/.config/matrixclaw/agents/*.md`) are offered to every run but a guest's
  reply-once answer, so a Telegram chat without a working directory can
  start a `writer` type too. Project agent files still need the project.
- **Subagents get `tool_search`.** A child's MCP tools are deferred behind
  `tool_search` like its parent's when their definitions take too much of
  the child's window, instead of all being sent whole.
- **Web client.** `matrixclawd` serves a browser client at its own address
  (`http://127.0.0.1:8080/`): sign in with the API token and work with the
  same sessions as in the terminal and Telegram, on a desktop or a phone.
  Streamed replies, tool calls with their diffs and output, the model's
  thinking, approvals with their preview (subagents' too), steering, queued
  messages, cancel, the todo list, background tasks, context and cost in the
  header, image and document attachments, and every slash command and
  settings screen, which the daemon now also serves over HTTP
  (`/v1/commands`, `/v1/toolview`). No Node or build step: the client is
  embedded in the binary. Turn it off with `daemon.web.enabled: false`; reach
  it remotely through an SSH tunnel or a TLS proxy. See [Web client](docs/WEB.md).
- **Project checks.** A project declares its build, test, lint and other
  check commands in `.matrixclaw/checks.json`, each with its directory,
  timeout and the files it covers. The agent is told them instead of guessing,
  and a run that changed files is held back once with the exact commands of
  the checks covering them until it ran them; a docs-only change asks for
  nothing. The daemon never runs them itself: they run as the agent's own
  commands, with the session's approvals and sandbox. `/checks` asks the
  agent to propose the file, written only after you confirm. See
  [Project checks](docs/CHECKS.md).
- **Sharper repository map beyond Go.** `repo_map` now reads TypeScript,
  JavaScript, Python, Rust and the other lexed languages by scope: calls in
  test callbacks and function bodies are no longer listed as definitions,
  class and interface methods with multi-line signatures or `#private` names
  are, a function's local helpers are left out, and Python module constants
  and Rust `macro_rules!` count. False definitions fell from up to 9% to
  under 1% on real TypeScript code. See [Repository map](docs/REPO_MAP.md).
- **Agent evals.** `matrixclaw eval run SUITE` measures the native agent on
  real tasks with a chosen provider and model: each task's fixture is copied
  to a scratch git repository, the prompt runs in a `full_auto` session of an
  isolated daemon (its own setup, database and port, never the live install)
  and a check script decides pass or fail. Per task it records the run's
  status, stop reason and time, and the steps, tokens and cost of the task
  with its subagents and wake runs, in a JSON result file;
  `matrixclaw eval report` compares result files per model or label. The
  repository ships 17 offline Go, Python and shell tasks in `evals/`. See
  [Evals](docs/EVALS.md).
- **Claude thinks.** The native Anthropic provider now asks Claude to think
  at the provider's reasoning effort, which settings now offer for Claude
  models: adaptive thinking with that effort on Claude 4.6 and later (xhigh
  from 4.7), a thinking budget on Claude 3.7 to 4.5. Thinking text comes back
  summarized. An Anthropic-compatible server that rejects the thinking fields
  is sent requests without them. A new Anthropic provider defaults to
  Claude Sonnet 5.5 (`claude-sonnet-5-5`), and the Claude 5 family, Opus 4.8
  and Fable count with their 1M-token window before the model list is read.
- **Fallback models.** When the session's model keeps failing (expired key,
  quota, an overloaded or unreachable provider), the run continues on the
  next model of `fallback_models` instead of stopping; a summary, `/compact`'s
  too, falls back the same way. The switch is shown as a note in the session
  and as a `fallback` row in the run's steps. Set the list under `/provider`
  -> Fallback models.
- **See the model think.** While a reply streams, the terminal's working line
  shows "Thinking: ..." with the latest line of the model's reasoning, and
  "Preparing <tool>" as soon as the model starts writing a tool call, before
  the call is complete (`run.activity` events).
- **Tools show images.** An image a tool returns, such as a browser
  screenshot from an MCP server, reaches the model with the tool's result:
  inside the result on Anthropic and Gemini 3, in a message right after the
  results elsewhere; a model or format that cannot take it gets a note. The
  images are kept in temporary storage, not in the database. Before, MCP
  images reached the model only as a line like
  `<image mime=image/png bytes=...>`.
- **Headers for remote MCP servers.** An http MCP server takes `headers`
  (an API key, `Authorization: Bearer ...`) or `bearer_token_env`, the
  variable holding its token; both are set on the server's edit screen.
  Header values are secrets: clients see them masked, and the token variable
  is hidden from commands and stdio servers.
- **Sign in to remote MCP servers.** An http server that asks for OAuth
  shows **Sign in** on its `/modules mcp` screen, in the terminal and in
  Telegram. Discovery, dynamic client registration, PKCE and token refresh
  follow the MCP authorization spec; a browser on another machine works by
  pasting the address it ends on. Tokens are kept in `mcp-oauth.json` in the
  auth directory, not in setup.json. Servers without dynamic registration
  take `oauth_client_id` and `oauth_client_secret`. A call refused for a
  missing scope asks for a new sign-in that includes it.
- **MCP resources and prompts.** The assistant lists and reads the resources
  of connected MCP servers with the read-only `list_mcp_resources` and
  `read_mcp_resource`. `/prompts` sends a server's prompt, its arguments
  filled in a form, as your message.
- **MCP tools load on demand.** When the MCP tools' definitions would take
  more than 10% of the model's context window
  (`modules.mcp.tool_search_percent`), a run gets them by name with a
  one-line description and loads the ones it needs with `tool_search`. A
  loaded tool is appended to the tool list, so the prompt cache misses once,
  and stays loaded for the session's later runs; approvals, rules and plan
  mode treat it like any tool.
- **What runs cost.** Every model step is priced in USD when it is recorded
  and keeps that price: from `providers[].prices` in setup.json (by model id
  or `"*"`; a local model can cost 0), else the provider's own listing
  (OpenRouter), else a built-in table of OpenAI, Anthropic, Gemini, DeepSeek,
  xAI and Z.AI list prices read on 2026-11-14 (long-prompt tiers, DeepSeek
  peak hours and announced price changes included). A model without a known
  price shows its tokens and "price unknown", never a guess. `/usage` shows
  the session's cost with its subagents, cache savings, by model and by day;
  `/usage days` covers every session; the API returns the same
  (`GET /v1/sessions/{id}/usage`, `GET /v1/usage?days=`). The TUI header
  shows the session's cost so far. See [docs/USAGE.md](docs/USAGE.md).
- **Spend limits.** `daemon.spend.session` caps a top-level session with its
  subagents, `/budget spend <dollars>` (owner only) sets one session's limit,
  `daemon.spend.day` caps the daemon per day in `daemon.timezone`. A reached
  limit ends the run with its final turn (`budget_exhausted`) and a note
  naming the limit; raise it and `/continue`.
- **`/trace`.** The latest run step by step: model, time, tokens, cost, stop
  reason and retries of each step, its tool calls with status and duration,
  summaries, loop-guard and budget notes, and the subagents it started
  (`/trace runs`, `GET /v1/runs/{id}/trace`).
- **Memory past 20 entries.** The prompt now carries an index of memory, one
  line per entry (id, scope and key, a short description), within 8 KiB: the
  project's entries first, then the most recently used or changed. The model
  reads an entry in full with `memory` `read` and finds the rest with
  `search`; neither asks. Entries get a one-line `description`, shown on
  `/memory` too, and session reviews fill it in for the memory they suggest
  and no longer suggest what memory already holds. A run in a subdirectory of
  a project sees that project's entries, and a run without a working
  directory no longer sees every project's. The index keeps a fixed order, so
  the provider's prompt cache survives between runs. See
  [docs/MEMORY.md](docs/MEMORY.md).
- **`session_search` searches what was said.** Matches leave out tool output,
  tool-call steps, engine notes, summaries and subagent sessions; they can be
  narrowed by working directory and date, and `message_id` reads the
  conversation around a match. A member's or guest's run (a Telegram guest or
  inline answer among them) searches only its own session; before, any run
  could search every session. Runs record the role they act for.
- **No re-reads after a restart.** The versions of the files a session read or
  wrote are kept in the database, so editing a file read before a daemon
  restart no longer asks for another read; a file changed outside since is
  still refused.
- The terminal's info screens scroll, so a long `/trace` step shows whole.

### Upgrade notes

- **Back up the database first** (see
  [docs/STORAGE.md](docs/STORAGE.md#database)). It gains migrations 008
  (memory descriptions and search), 009 (run roles and the file versions
  sessions saw) and 010 (`run_steps` provider, reply, retries and cost,
  `session_budgets.spend_usd`, an index on `run_steps.created_at`).
  Migrations are one-way: an older binary refuses the migrated database.
- **setup.json keys an older binary refuses** ("unknown keys") once they are
  set: `fallback_models`, `providers[].prices`, `providers[].concurrency`,
  `daemon.spend`, `modules.mcp.tool_search_percent`, and `headers`,
  `bearer_token_env`,
  `oauth_client_id` and `oauth_client_secret` on MCP servers. Remove them
  before going back. OAuth tokens in `mcp-oauth.json` are ignored by older
  binaries.
- Steps recorded before the upgrade have no price and show as "price
  unknown"; they count toward no spend limit. Tool durations and step
  retries are recorded from the upgrade on.
- OpenRouter prices are learned the next time its models are listed (the
  model picker or setup); until then its models have no price.
- `GET /v1/sessions/{id}/usage` now covers the session with its subagents and
  reports `summary`, `models`, `days`, `records` and `spend`; `summary` no
  longer carries `session_id` (the report does).
- An Anthropic provider whose model is not set in setup.json now uses
  `claude-sonnet-5-5` instead of `claude-sonnet-4-5`, which Anthropic retires
  on 2026-11-30; a provider that names its model keeps it.

## v0.2.4

- **Choose the image generator in chat.** The assistant asks for an image
  provider the first time, remembers the choice across restarts and can switch
  when requested. The choice is shared across sessions; selecting it through
  `/modules` remains available. Existing installations are asked once.

- **HTTP API actions.** `http_request` sends authenticated requests with a
  method, URL, headers and body, and returns HTTP status and text/JSON even
  for API errors. It follows session permissions, rejects private addresses,
  requires HTTPS for credential headers and never follows redirects. The
  assistant is told to use it for authorized API actions and report actual
  errors instead of assuming network access is unavailable. A matching pair
  of quotes around a header name is removed before validation, so a copied
  curl header does not silently lose authentication; values stay unchanged.

- **Images through an external agent.** The image module can hand
  `generate_image` to an external agent that draws with its own tools:
  Codex, through its image generation tool and the Codex CLI's ChatGPT
  sign-in. Pick "Codex (external agent)" as the provider in `/modules` ->
  Image generation; it edits attached photos too. Claude Code does not draw
  and is not offered.

- **Files reach the assistant.** A document sent in Telegram (PDF, Word,
  Excel, text, zip, ...) goes to the session with its caption as a file
  attachment. Before, the bot only replied "Temporary file saved" and the
  model never saw the file or the caption. Videos, video notes and GIFs go
  the same way under `telegram/videos/`; before, the bot ignored them.
- **`storage_read` reads attachments and documents.** It finds temporary
  files, where every attachment lies, and returns the text of PDF, Word,
  Excel, PowerPoint and OpenDocument files, the file list of a zip, and text
  in Windows-1251. Before, it found only stored files and returned binary
  files as garbage.
- **Telegram albums, replies, stickers.** Photos and files sent together go
  as one message with the caption, not one run each. A reply to a photo or
  file attaches it again. A still sticker is shown as a picture.
- **Pictures the model can take.** BMP and TIFF are converted; a picture over
  4 MB or 4096 px is scaled down to 2560 px for the model and kept whole as a
  file. HEIC, SVG and other formats go as files instead of "I can't open".
  An image too large for the model is noted instead of failing the run.
- **External agents get attachments.** Claude Code and Codex sessions get
  the message's photos and files by local path; Codex is also shown the
  pictures. Before, they got the text only.
- **Cyrillic file names from macOS.** Storage paths are kept in Unicode NFC,
  so a name with `й` sent decomposed is found when the model types it back.
- Telegram: a picture Telegram refuses as a photo is sent as a document.
- Telegram: files over the Bot API's 20 MB download limit get a reply saying
  so.
- **Model lists.** A session's model list gives the provider 8 s, under the
  10 s clients wait. The provider is asked every time; only when it is slow or
  down does the picker show its last listing, marked "showing the list from
  HH:MM", instead of a `context deadline exceeded`.
- Telegram: a photo or file that storage failed to save no longer crashes
  the handler after the bot reported the failure.

## v0.2.3

The assistant now works with images: it draws them, edits photos you send and
delivers the result to Telegram as a photo.

- **Image module.** `generate_image` draws through any configured provider
  with an OpenAI-compatible images API (OpenAI, xAI, Gemini through its
  `/openai` path, a self-hosted server). Pick the provider and model in
  `/modules` -> Image generation; the provider's key and base URL are reused
  and the model list comes from its `/models`. See docs/IMAGES.md.
- **Editing.** With `images` (up to four storage paths: a photo you attached,
  an image generated earlier) the call goes to `images/edits`. A provider
  without that endpoint gets a clear error instead of a new picture drawn
  from scratch.
- **Telegram.** Generated images arrive as photos (`sendPhoto`), as a
  document above the 10 MB photo limit.
- **Models without image input** are told that an attached image is still in
  storage and usable by path, instead of "not sent", so they pass the photo to
  a tool rather than asking you to describe it.

## v0.2.2

- Telegram: a reference cache an older version saved is removed once instead
  of being reported on every start.
- install.sh suggests `matrixclaw service restart` after an update of a
  configured install, not `matrixclaw setup`.

## v0.2.1

The native agent now works on large coding tasks by itself: it knows the
project, edits robustly, checks its own work, can be undone, splits work
across isolated subagents and keeps going on a goal until it is verifiably
done.

### Coding agent

- Coding runs (a working directory and tools) get an operating manual:
  autonomy, verification after changes, reading before editing, matching the
  code's style, git safety, todo discipline, prompt-injection caution. The
  manual names only the tools the run has; subagents get the same manual.
- Project instructions: `~/.config/matrixclaw/AGENTS.md`, then `AGENTS.md`
  (or `CLAUDE.md`) and `.matrixclaw/instructions.md` from the project top down
  to the working directory, 32 KiB at most. Runs also get the date, timezone,
  client, permission mode, OS and a git snapshot (branch, status, recent
  commits) in the context note.
- `read` pages within a token budget, cuts very long lines and refuses binary
  files. `edit`/`multiedit`/`write` refuse a file the session has not read or
  that changed since; edits fall back from exact matching to indentation-,
  whitespace- and quote-tolerant matching with guards, report the closest
  lines on a miss, return a numbered snippet and write atomically.
- `apply_patch` (Codex patch format, multi-file and all-or-nothing) replaces
  `edit`/`multiedit` for GPT and Codex models.
- `glob`, `grep` and `ls` use one matcher (`**/` matches zero directories,
  braces, classes) and follow `.gitignore`; `grep` gained case-insensitive,
  context, output modes and paging. A deny rule on a path no longer blocks a
  whole search; matches under it are left out.
- `bash` results always state the exit code, keep the head and the tail of
  long output, and kill processes the command left behind. Commands, hooks,
  MCP stdio servers and language servers no longer inherit provider API keys.
- Diagnostics after edits: gofmt and `go vet`, `tsc`, Python compile, `cargo
  check` or JSON parsing, and language servers (gopls, typescript-language-
  server, pyright/pylsp, rust-analyzer) when installed, including errors in
  other files a change broke. New `lsp` tool for definitions, references,
  hover, symbols and implementations; new `repo_map` tool with an Aider-style
  ranked map of a code base.
- Verification gate: a run that changed files and did not build or test
  afterwards is asked once to verify before it ends.
- File checkpoints: a shadow git snapshot before each tool batch that may
  change files (bash included). `/undo`, `/rewind` and the `checkpoint_diff`
  tool.
- Plan mode (`/plan`): read-only work, then `exit_plan_mode` shows the plan
  for approval and switches the session to `accept_edits`.
- Hooks compatible with the Claude Code protocol (PreToolUse, PostToolUse,
  Stop, SubagentStop, SessionStart, PreCompact, Notification) from setup.json
  and from a project's `.matrixclaw/hooks.json` once the owner trusts it.
- Goals: `/goal <objective> [--check cmd] [--max-runs N] [--tokens N]` keeps
  starting runs until the model reports the goal complete with evidence, the
  check passes and no todo item is open; the same failure three times blocks
  it.
- Subagents: `agent_type` (`general`, `explore`, `plan`, `review`, `verify`
  and user agents from `.matrixclaw/agents/*.md` or
  `~/.config/matrixclaw/agents/*.md`), `output_schema`, `agent_steer`.
  Worktree children start from the parent's current files, commit to
  `mc/<task>` and are brought back with `worktree_merge` or dropped with
  `worktree_discard`.
- Session learning: an idle session that did enough work gets one background
  review that files quarantined skill drafts and memory suggestions for the
  owner to approve (`modules.skills.review`; on when skills are on).

### Reliability

- One retry policy for generations and summaries (6 attempts, server-requested
  waits honoured); a reply cut mid-stream is generated again; malformed tool
  arguments go back to the model as an error. Provider errors are classified
  (rate limit, overloaded, auth, quota, transient), and quota errors are no
  longer retried.
- The reasoning-text filter no longer cuts replies that mention a tag.
- The loop guard catches failing repeats, two-call cycles and echoed replies.
- One compaction path for runs and `/compact`; summaries keep work state,
  tests and version-control status, and the files edited last are re-attached
  after a summary.
- Events are delivered in order; a lagging client is disconnected and reloads
  instead of silently missing events. SSE sends a keepalive.
- A run's end always notifies waiting parents; blocking subagent calls no
  longer fail when the child ends first.
- Learned model metadata stays with the provider that listed it. Codex token
  refreshes are locked across processes and a 401 refreshes once.
- Reload re-applies run budgets, model concurrency, background limits, the
  automation timezone and delivery targets.
- A memory scope other than global, user or project is refused (400 on the
  API) instead of being saved as global. Memory that cannot be read is
  logged, and a run is no longer told every entry was removed.
- A message sent while a run works (and `agent_steer` to a subagent) reaches
  the model as a user message before its next step. It used to be appended
  to a tool result, where models took it for tool output and ignored it.
- The model is told which provider and model it runs on in the context note
  next to the newest messages, so after a model switch it no longer repeats
  the name an earlier model gave itself.
- On Linux a shell command dies with the daemon, so a killed daemon leaves
  no command running unseen.
- A Go file a language server checked is also checked for gofmt formatting.

### Install and service

- `install.sh` piped without a controlling terminal no longer fails when it
  starts setup: it says to run `matrixclaw setup` later. `uninstall.sh
  --purge` without a terminal refuses unless `--yes` is given, by the same
  check.
- Without a systemd user session (containers, macOS) `matrixclaw service stop`
  stops the daemon through its API and waits until it is down, `service
  restart` replaces the running daemon instead of starting a second one the
  data lock refused, and a daemon that fails to start is an error with the
  end of its log. `uninstall.sh` stops such a daemon before removing the
  binaries and reports one it could not stop.
- A directly launched daemon runs detached and logs to
  `~/.local/state/matrixclaw/matrixclawd.log`; `service logs` reads it when
  the journal has nothing.
- On macOS `install.sh` and `uninstall.sh --purge` use the directory the
  daemon keeps setup.json in (`~/Library/Application Support/matrixclaw`),
  so `--purge` removes the API keys there too. Setup written by v0.2.0 stays
  where it is.
- A leading `~` in `daemon.db_path` (or `MATRIXCLAW_DB_PATH`) is the home
  directory, not a directory named `~`.
- `matrixclaw doctor` before the first start notes the missing api_token and
  database as created on first start instead of reporting errors.
- `matrixclaw setup --help` and `tui --help` print usage; an unknown `update`
  subcommand is an error.

### Security

- Every API route has one policy (`open`, `owner`, `session`); members and
  guests are refused on all session writes in unattended sessions.
- Deny rules reach commands run through package runners and wrappers
  (`npx`, `pnpm exec`, `uv run`, `docker run`, `sh -c`, ...); in-place editors
  (`sed -i`, `perl -i`) count as risky.
- Skills installs run with a timeout, no prompts, the keyless environment and
  path checks.
- Shell sandbox (`daemon.sandbox`, docs/SANDBOX.md): `full_auto` commands
  may write only the working directory, its `.git`, temporary directories and
  package caches; plan mode and read-only children run read-only. It uses
  bubblewrap, Landlock or sandbox-exec, whichever works, and `/status` shows
  which one or that none is available.

### Telegram and terminal

- `/provider` (and a session's **Model** row) picks provider and model in one
  go: every configured provider, the current one too, opens its model picker,
  which falls back to the setup model and typing a model id when the provider
  lists no models. A session's choice no longer rewrites the provider's model
  in setup.json. The provider form keeps key, endpoint and options (a model
  only for custom providers) and saving it no longer switches the session; the
  owner picks **Default for new sessions** (provider, then model) explicitly,
  and the setup wizard has the same row in its provider form. A session
  without a model uses its own provider's default, not the active one's.

### Upgrade notes (breaking)

- Back up first, with the daemon running or stopped (see
  [docs/STORAGE.md](docs/STORAGE.md#database)):

  ```bash
  sqlite3 ~/.local/state/matrixclaw/matrixclaw.db ".backup '$HOME/matrixclaw-backup.db'"
  cp ~/.config/matrixclaw/setup.json ~/setup.json.backup
  ```

- Replace both binaries (`matrixclaw update install`, or the installer), then
  run `matrixclaw service restart` so the running daemon is the new one.
  Installs older than v0.2.0 must upgrade through v0.2.0 first.
- The first start converts the database once to a canonical schema
  (`PRAGMA user_version`), keeping `matrixclaw.db.pre-v1` next to it, drops
  tables and columns nothing reads, then applies migrations 002-007.
- setup.json is converted to version 4 when the new daemon first starts (or a
  setup change is saved), keeping `setup.json.pre-v4`. From then on unknown
  keys and alias values are refused with an error naming them.
- Rollback: stop the daemon, restore `matrixclaw.db.pre-v1` over
  `matrixclaw.db` (delete the `-wal`/`-shm` files) and `setup.json.pre-v4`
  over `setup.json`, then start the old binary. A backup made before the
  upgrade works the same way.
- Telegram buttons sent before the upgrade are stale and answer "Unknown
  command"; use the command again to get fresh ones.
- Sandbox: `full_auto` sessions are confined by the shell sandbox as soon as
  the host supports it. A session working in `~` can then write only
  temporary directories and caches. Set `daemon.sandbox.mode` to `off` to opt
  out.
- The built-in default assistant system prompt is gone. A `system_prompt`
  saved in setup.json by an older wizard still applies and may contradict the
  coding manual; clear it unless you wrote it.
- `/provider` changed: `/provider <id>` opens the provider's models instead of
  its settings (`/provider edit <id>`), `/provider use` takes
  `<session> <provider> <model>`, and `/provider key` is gone (set the key in
  the provider's form or with `api_key_env`). Other typed commands changed
  too: `/modules mcp delete <id>`, `/tasks bg-output <id>`.
- API: `PATCH /v1/sessions/{id}/llm` requires `model_id` (with an optional
  `provider_id`, else the session's) and no longer saves the owner's choice to
  setup.json; `GET /v1/sessions/{id}/models` takes `?provider=` and reports a
  failed discovery in `models_error`. Saving a provider through
  `PATCH /v1/setup/providers/{id}` makes it active only with `"active": true`
  or when no provider is active. `GET /v1/approvals` requires `session_id`
  (it answered an empty list without one). Sessions lost `runtime_id` (use
  `kind`); new routes cover checkpoints, hooks, goals and memory approval.

## v0.2.0

Native runs now use a new agent engine built for long tasks.

- Moved the native loop into a new engine (`internal/agent`). A run keeps
  going until the work is done. It stops on a budget of steps, active time and
  tokens: 300 steps / 4 h for user messages, 100 / 1 h for subagents, and
  50 / 30 min for automation and wake runs. Tokens are unlimited by default. At
  80% of any limit the model is told to wrap up. At the limit, a final turn
  without tools says what is done and what remains. The old 32-step failure is
  gone.
- Runs now report a stop reason: `done`, `budget_exhausted`, `loop_detected`
  or `context_exhausted`. A loop guard warns when the same call with the same
  result shows up 3 times among the last 20 calls, in a row or in a cycle, and
  stops the run at 5. Polling that returns new output does
  not count. Replies cut by the output limit are continued, up to 3 times in a
  row.
- Added `/continue`, which starts a fresh-budget run after one that stopped
  early (the TUI shows a hint; Telegram shows a Continue button). Added
  `/budget [steps N | time 2h | tokens N | tokens off | reset]` for
  per-session overrides. Engine notes appear as system notes in the TUI and
  Telegram.
- Reworked context handling. History is cut at structured boundaries ordered
  by a per-database message `seq` instead of emoji text markers. Old bulky tool
  results are hidden from the request at 60% of the window. At 80% the older
  history is summarised with the run's own request prefix, so the summary is
  served from the cache; the assignment and steer messages are kept verbatim.
  The system prompt stays fixed during a run, and changing state (todo list,
  warnings, recovery notices) arrives as context notes instead. Tool results
  over about 8k tokens are saved to a file in the session directory, and the
  model gets the head, the tail and the path.
- Every model's context window is capped at 200k tokens by default
  (`daemon.context_window_cap`). An optional `daemon.compact_model` names a
  cheaper model for summaries. A provider's context-overflow error now forces
  a summary and one retry instead of failing the run.
- Added prompt caching on native Anthropic (system prompt, tools and the latest
  turns) and on Claude models through OpenRouter, plus `prompt_cache_key` for
  OpenAI and Codex. `/usage` shows runs, steps, prompt, cache read/write,
  output and reasoning tokens, and the cache hit rate. Every model generation
  is recorded in `run_steps`.
- Updated the provider contract: every adapter reports a normalised stop reason
  and normalised usage. Output limits come from the provider config, then the
  model catalog when it is lower, then a 16k default. A limit is raised once
  when it cuts a reply off before any text or in the middle of a tool call.
  Whole-request timeouts were replaced by a 120 s stream idle timeout.
  OpenAI-compatible streams request usage. Gemini streams over SSE, converts
  tool schemas to its Schema subset, batches function responses and returns
  thought signatures. Codex requests encrypted reasoning and sends it back
  between steps. Native Anthropic gained real tool use, thinking replay and
  stop reasons.
- Changed approvals: a denial no longer fails the run. The model receives
  `User denied: <reason>` and continues; the TUI (`r`) and Telegram
  ("Deny with reason") can attach a reason. In one reply, a mutating call that
  waits for approval holds back every call after it, while the calls before it
  still run. The run resumes once every approval is decided.
- Added permission rules (`allow`, `ask`, `deny`, per session or global) for
  bash commands, paths, domains and MCP tools. They apply to runs, the tools
  API, voice and the MCP server alike. Approval prompts offer "Always allow"
  with a suggested rule such as `bash: go test:*`. `/permissions add|delete`
  manages rules. Global rules, the permission mode and external agent sessions
  can be changed or started only from the TUI and the Telegram owner chat.
  Other chats cannot use sessions that run tools unattended. Telegram's
  in-memory auto-approval was removed.
- The tool calls of one reply now run in parallel, up to 8 at once. Calls that
  touch the same working directory or MCP server take turns, across runs too.
  `daemon.model_concurrency` (default 4) bounds model requests across all
  runs.
- Replaced Planning Mode with a todo list: `todo_write`, a TUI side panel
  (`ctrl+n`), the Telegram run status message and `/todo`. A run that stops
  with open items is asked once to finish them. `/plan` and the plan tools are
  gone. See [docs/TODO_LIST.md](docs/TODO_LIST.md).
- Added durable background tasks. `bash` has a timeout (default 600 s, at most
  3600 s) and moves commands still running after 120 s to the background.
  `run_in_background` starts one there directly. Output goes to size-capped
  files, is read with `task_output` and stopped with `task_kill` (replacing
  `job_output` / `job_kill`). `await` parks a run in the new `waiting_events`
  status until its tasks finish, a timer fires or the user writes.
  Finished work in an idle session starts a wake run (at most 20 in a row
  without a user message) and reaches Telegram. `/tasks` lists and stops the
  session's background tasks above the scheduled ones. A session runs at most
  `daemon.background_tasks` (default 8) background commands. After a daemon
  restart, leftover commands are stopped and marked `lost`. Stopping a command
  sends SIGTERM, then SIGKILL after 3 s.
- Replaced `delegate_task`, `spawn_subagent`, `list_subagents` and
  `read_subagent_result` with one `agent` tool: `description`, `prompt`,
  `background`, `isolation` (`shared` or `worktree`), `readonly`, `runtime` and
  `model`. Read-only, worktree and background children run in parallel.
  Read-only Codex and Claude Code children cannot write. A session runs at most
  `daemon.background_agents` (default 4) background subagents. A child's
  background commands stop when it finishes, and a blocking child's time does
  not count against the parent's budget. The TUI shows agent calls as subagent
  cards.
- Messages sent while a run is active now steer it by default (TUI, Telegram,
  the iOS app and the API without `busy_mode`). They also wake a run that is
  waiting for events. `/queue` and `/busy` still pick another mode in the TUI.
- Canceling or interrupting a run now also stops the background commands and
  subagents it started.
- The daemon's startup no longer rebuilds the message search index on every
  start, which took about 30 s on large databases. The index is now keyed by
  message `seq`, and search rows of deleted messages are removed.
- Made native turns and Telegram delivery sturdier. Generation retries happen
  before any output or tool dispatch. Run checkpoints and crash recovery are
  more thorough, and interrupted runs are rescheduled while the daemon runs.
  Telegram draft streaming, flood waits and chunk delivery are retry-safe.
- Telegram shows one silent, edited status message per run (state, step
  n/limit, running tool, background tasks, todo list) instead of one message
  per tool call, and loads only new run messages by `seq` on each delivery.
- Fixed module context (storage, MCP, skills) dropping out of the assistant
  prompt after a daemon reload.
- The iOS package decodes external agent sessions (`external_agent` runtime)
  and unknown run statuses as `.unknown`. It also decodes
  stop reasons, continuations, run triggers and message origin.

New `setup.json` keys under `daemon` (all optional; 0 or absent keeps the
default):

```json
{
  "daemon": {
    "budgets": {
      "user":       {"steps": 300, "active_time": "4h",  "tokens": 0},
      "subagent":   {"steps": 100, "active_time": "1h",  "tokens": 0},
      "automation": {"steps": 50,  "active_time": "30m", "tokens": 0}
    },
    "context_window_cap": 200000,
    "compact_model": {"provider": "", "model": ""},
    "model_concurrency": 4,
    "background_tasks": 8,
    "background_agents": 4
  }
}
```

### Reworked subsystems

- Runs: one lifecycle path writes run status, with an explicit table of
  allowed transitions; one recovery entry point; cancel works through the
  run's context instead of polling the database. Shell and subagent tasks are
  one task model (`task.updated`; the `subagent.updated` event and the old
  subagent JSON field names are gone). A subagent's approval is its own,
  names the subagent and is sent to the parent's Telegram chat; while a
  blocking subagent waits for it, the parent shows `running`. A canceled
  subagent ends `canceled`; a failed parent cancels its blocking subagents.
  Output an external agent sent just before a cancel is kept.
- Tools: core alone decides whether a call asks, from the tool's default,
  permission rules and the session mode; tools only build a side-effect-free
  preview. An ask rule now shows the real diff or command. Mutating tools that
  never ask no longer hold back later calls in a batch. Edit and multiedit
  validate the whole file before asking. Approvals have no "Action:" line;
  tool results carry only `status`.
- Web: `web_search` and `web_fetch` only. `web_fetch {url}` returns the page's
  main content as markdown (long pages go to a session file) and never drives
  a browser; for JavaScript-only pages it suggests the browser tools.
  `web_research`, `web_research_ask` and `web_research_status` are gone; deep
  research runs through read-only subagents. Old research tables and the
  `web-research` folder are removed on start.
- Setup: setup.json is one typed config edited in place. Picking a model or
  editing a provider never contacts Telegram or a provider. Built-in defaults
  are no longer stored, so catalog updates reach existing installs. Leaving
  the setup wizard half-way no longer resumes its edits. Clients see web
  search keys only as masked previews.
- Modules share one lifecycle. MCP server and browser changes apply without a
  restart, and one failing MCP server no longer disables the rest. Telephony,
  TTS and skill tools appear only while their module is on. Voice runtimes
  stop when deselected and when the daemon exits. `GET /v1/modules` reports
  every module's status.
- Commands and settings: clients run slash commands through one daemon
  client; module settings screens (TTS, STT, realtime voice, telephony, web
  search, browser) come from the daemon and render the same in the terminal
  and Telegram. Only the owner can change settings, permission modes and
  global rules or restart/stop the daemon; other Telegram chats see module
  status read-only, without key previews. The HTTP API uses Go's route
  patterns; module settings live at `GET`/`POST /v1/settings/{module}`, and
  skills got named endpoints (`?order=usage`, `POST /v1/modules/skills/drafts`,
  `/v1/sessions/{id}/skills`). The old per-module voice, telephony, web search
  and browser endpoints are gone.
- Terminal: one read model updated in place from live events (no reload after
  every action); expanded tool output stays expanded; context usage comes from
  the daemon (`context.updated`); the help line at the bottom is visible
  again. Telegram progress lines share the terminal's tool wording.

### Fixes

- Security: `read` and `grep` refuse agent login tokens (the Codex OAuth
  store, Codex CLI `auth.json`, Claude Code credentials). Bash allow rules no
  longer let `cargo --config`, npm/pnpm `--script-shell`/`--node-options`,
  `docker compose run` or `kubectl run` through, and deny/ask rules catch
  options before the subcommand (`git -C . push`). Non-owners can't create
  sessions with elevated modes, save model changes, run tools or realtime
  voice in unattended sessions, create external agent sessions, or read MCP
  secrets or key previews. Edit approvals on large files show the change
  itself. `read`, `grep`, `glob` and `ls` ask before touching `~/.ssh`,
  `~/.gnupg`, `~/.aws`, `~/.kube`, `~/.netrc`, `~/.git-credentials` and other
  places where keys and login tokens live, unless a rule allows it.
- Telegram: cancel a running task with `/cancel` or the status message's
  Cancel button. Restarts no longer re-send a task's earlier messages or
  leave a stale "Working" status. Inline requests that need approval ask in
  the private chat, and inline requests during a running task are answered
  when it ends. "Deny with reason" works for any session; open prompts expire
  after 10 minutes. `/context compact` no longer fails after 15 s; long
  choices page; code blocks survive message splits; `/budget` and `/todo`
  show each value once; a new bot token is polled from its first update.
- Runs: an approval answered from two places runs once; deleting a session
  stops its run and subagents; a photo sent during a run reaches the model; a
  reminder due while its session is busy fires once it is free; stopping the
  daemon no longer breaks a session's self-waking; a call that finished as
  the run was canceled keeps its result; a cancel or database error while a
  run pauses no longer leaves the session stuck. Terminal clients no longer
  pile up undelivered run deliveries. The model is told which provider and
  model it runs on.
- Daemon: it starts and stays reachable even when MCP tools clash or the
  active provider's key is missing. MCP servers can't share a tool prefix;
  switching one to http asks for the endpoint instead of deleting it; a
  crashed MCP server (the browser too) restarts on the next call.
- Providers and agents: mid-stream rate limits are retried; Kimi-style
  reused tool-call IDs, empty tool arguments and index-less tool-call deltas
  work; long Codex replies no longer fail at the end; a canceled run no longer
  loses the ChatGPT login or breaks Codex until restart; Codex approval
  requests are declined instead of hanging; Claude Code prompts starting with
  "-" are sent as prompts.
- Tools: `grep` skips huge and binary files and unreadable folders;
  multi-line edits work on CRLF files; an empty `old_string` no longer wipes a
  file; `web_fetch` reads undeclared UTF-8; `web_search` reports provider
  failures; `matrixclaw skills install <GitHub URL>` works again.
- Terminal: an approval or update prompt that pops up while typing no longer
  takes the keys, and "always allow" needs Enter (Enter alone denies);
  messages starting with a path are sent; the spinner stops when a run fails
  at once; clicking request text doesn't answer an approval.
- Editing a provider or switching a session's model no longer resets the
  `daemon` settings above, and an abandoned setup wizard draft can no longer
  overwrite the live config. Concurrent module settings changes no longer
  overwrite each other.
- setup.json keeps only your own system prompt; an empty value means the
  built-in one, so prompt updates reach existing installs. Saved copies of
  old built-in prompts and their generated "Project context" block are read
  as no override. setup.json no longer writes `completed_at`,
  `clients.terminal`, `modules.mcp.servers[].require_approval` or
  `modules.skills.self_improve`; `modules.skills.enabled` and `auto_invoke`
  can now be turned off.
- The daemon shuts down cleanly on `systemctl stop`/`restart`: runs are
  interrupted and recovered on the next start. It no longer uses the
  `<db>-workflows.db` file (go-workflows is gone), which can be deleted.
- Module settings edits no longer restart Telegram polling or external
  agents. MCP and browser settings say when a daemon restart is needed.
- `/memory` works in Telegram and the terminal; removing a skill works.
- Rate limits and server errors from every provider, Codex included, are
  retried, honouring Retry-After up to a minute. Codex OAuth refresh no
  longer races between parallel runs, and its auth file is written
  atomically.
- `web_fetch` no longer reaches private or cloud-metadata addresses through
  the browser fallback. Browser MCP tools other than reading the open page
  (snapshot, console, network) now ask for approval unless a permission rule
  allows them.
- The terminal no longer leaks an event-stream connection on every reload;
  Up recalls the latest prompt first; images you send show in the
  transcript; space expands tool output again.
- Realtime voice and telephony no longer refuse new sessions after failed
  calls; a failed whisper or supertonic start returns an error instead of
  crashing the daemon. Canceled runs record when they finished.
- Run-state checks no longer load the whole session history (two new
  indexes are created on first start). External agent versions are probed
  once instead of on every run. The Telegram worker polls the daemon a
  quarter as often while idle and its inline cache is bounded.
- Removed: `matrixclaw skills curator`, the setup wizard's "Refresh project
  context" item, the `MATRIXCLAW_CONTEXT_WINDOW_CACHE` variable, and the
  `files` list in session snapshots.

### Upgrade notes (breaking)

- Update `matrixclawd` and `matrixclaw-telephony-gateway` together: their
  health payloads now use a boolean `ready`.
- Telephony: inbound calls are rejected unless
  `MATRIXCLAW_TELEPHONY_INBOUND_ALLOWED_CALLERS` is set.
  `MATRIXCLAW_TELEPHONY_PHONE_PROMPT` and `MATRIXCLAW_TELEPHONY_ASSISTANT_NAME`
  are removed (the daemon sends the configured prompt and identity), as are
  `MATRIXCLAW_REALTIME_VOICE_*` and
  `MATRIXCLAW_{GEMINI_LIVE,GROK_VOICE,OPENAI_REALTIME}_*`.

- **Back up the database before upgrading.** The migrations are one-way, and
  an older binary cannot use the migrated database. Downgrading is not
  supported. The daemon can keep running during the backup (use your
  `daemon.db_path` if it is not the default):

  ```bash
  sqlite3 ~/.local/state/matrixclaw/matrixclaw.db \
    ".backup '$HOME/matrixclaw-before-upgrade.db'"
  ```

- The first start after the upgrade migrates the database once: message
  `seq` backfill, search index rekey, and table moves. This can take tens of
  seconds on a large database.
- Only one daemon may use a data directory. The daemon holds
  `matrixclawd.lock` next to the database, and a second daemon on the same data
  exits with an error.
- Tables removed on open: `session_plan_items`, `plan_runs` and
  `session_goals` (existing plans are not migrated); `run_usage` (moved to
  `run_steps`); and `subagent_tasks` (copied into `tasks`). The message search
  table is rebuilt. New tables: `run_steps`, `run_checkpoints`, `run_wakeups`,
  `permission_rules`, `session_todos`, `session_budgets`,
  `session_engine_state` and `tasks`.
- The store opens SQLite with `synchronous = NORMAL` under WAL. A daemon crash
  loses nothing, but a power loss or OS crash can lose the last commits since
  the previous checkpoint.
- Removed tools: `delegate_task`, `spawn_subagent`, `list_subagents`,
  `read_subagent_result`, `job_output`, `job_kill` and the plan tools. Removed
  commands: `/plan`. Old plan-runner prompts in a history now reach the model as
  ordinary user messages.
- API changes:
  - Usage records and summaries replace `input_tokens`, `total_tokens` and
    `cached_tokens` (and record `id`, `message_id`, `created_at`) with `steps`,
    `prompt_tokens`, `cache_read_tokens`, `cache_write_tokens` and
    `updated_at`.
  - `GET` and `DELETE /v1/sessions/{id}/todo` replace the `/plan` endpoints.
    The `todo.updated` event replaces `plan.updated`.
  - Runs gain `trigger`, `continues_run_id`, `stop_reason` and the
    `waiting_events` status. `GET /v1/runs/{id}/steps` lists a run's
    generations; `GET /v1/runs/{id}/progress` returns its budget steps used,
    its step limit and the session's running background tasks.
  - Messages gain `seq`, `origin` and `compaction`. `GET /v1/messages` accepts
    `after_seq`, and a message with `continue: true` continues the latest run.
  - `POST /v1/sessions/{id}/clear` clears the context.
  - `GET` and `PUT /v1/sessions/{id}/budget` read and set the budget overrides.
  - `GET` and `POST /v1/sessions/{id}/permission-rules` and
    `DELETE /v1/permission-rules/{id}` manage permission rules.
  - Approval resolution accepts `reason` and `always` (`session` or `global`),
    and approvals carry `reason` and `suggestion`.
  - `GET /v1/sessions/{id}/tasks`, `GET /v1/tasks/{id}` and
    `POST /v1/tasks/{id}/cancel` handle background tasks. The `task.updated`
    event reports their changes.
  - Compact and clear requests during an active run return 409. Messages from
    restricted clients into sessions that run tools unattended return 403.
- Optional: once the upgrade has run, reclaim the space freed by the dropped
  tables. With the daemon stopped, run
  `sqlite3 ~/.local/state/matrixclaw/matrixclaw.db 'VACUUM;'`. On one real
  database this went from 65.8 MB to 12.8 MB.

## v0.1.19

- Improved provider selection in Telegram and the shared control plane: choosing
  a configured provider now immediately offers its model catalog when multiple
  models are available, and provider edits keep the updated session selection.
- Made image delivery model-aware so text-only OpenAI-compatible models no
  longer receive unsupported `image_url` message parts. Live model modalities
  and conservative static rules now determine image support, while unavailable
  images remain visible as attachment notices instead of aborting later runs.
- Increased the OpenAI-compatible request timeout for slower inference servers
  and isolated workflow-engine SQLite state from the main message database to
  prevent workflow pollers from blocking normal session writes.
- Blocked model file tools from reading MatrixClaw setup files, daemon
  environment files, legacy provider/client credential files, and their backup
  copies; local runtime/config files are also excluded from Git.
- Added regression coverage for provider/model switching, text-only image
  payloads, long-running requests, workflow database isolation, and credential
  file protection. CI and release verification now run the complete Go test
  suite before building artifacts.

## v0.1.18

- Added OpenAI Realtime speech-to-speech support with `gpt-realtime-2.1`,
  streaming audio, server VAD and interruption handling, transcripts, tool
  calls, provider setup, and transparent 16 kHz to 24 kHz input resampling.
- Made Telegram attachments resilient: unsupported image formats are preserved
  as temporary files with a clear supported-format notice, oversized downloads
  are bounded, and missing or expired images no longer abort later conversation
  runs.
- Improved telephony audio startup and diagnostics with an outbound caller-audio
  gate, playback preroll, optional bounded debug WAV capture, safer debug-file
  permissions, and persistent playback-worker error reporting.
- Hardened web fetching against DNS rebinding and redirects to private targets,
  expanded blocked IPv4 and IPv6 ranges, and bounded fetched response bodies.
- Fixed terminal selection across multiple chat items and isolated subagent
  worktrees for repositories that share the same directory name.
- Split daemon execution, realtime voice, telephony tools, and Skills control
  plane code into smaller focused modules, while cleaning up obsolete helpers
  and normalizing wrapped-error handling.
- Updated the Go baseline to 1.26.5 and refreshed networking, rendering,
  telemetry, image, and supporting dependencies.

## v0.1.17

- Hardened the telephony gateway runtime by splitting call lifecycle,
  ARI/event-hub, RTP bridging, playback, recording, inbound/outbound, cleanup,
  reporting, and MatrixClaw API code into smaller focused modules.
- Fixed telephony realtime playback and made call shutdown safer with root
  context cancellation, active-call pruning, setup-aware tool visibility, shared
  phone-number normalization, and stronger recording format validation.
- Improved call recording finalization by retrying stored-recording downloads
  with backoff, preserving ARI stop/download diagnostics, and logging nearby
  stored-recording candidates when Asterisk does not expose the expected file.
- Guarded managed browser setup from unsafe shell execution and made browser
  runtime startup use the managed Chromium executable consistently.
- Improved long-running session reliability by failing orphaned running runs,
  routing background workers through `safego`, recovering remaining background
  panics, refreshing Telegram typing indicators during active runs, and
  surfacing external runtime and subagent aftermath store errors.
- Split realtime voice and local voice control-plane flows into smaller option,
  setup, status, provider-selection, runtime, and action modules.
- Added architecture, browser, Telegram, testing, and refactoring documentation
  that records the current module boundaries and cleanup decisions.
- Reset the legacy broad test suite and added focused coverage for run
  recovery, subagent lifecycle, Telegram typing, managed browser guards,
  realtime/voice setup inputs, telephony phone normalization, and recording
  retry behavior.

## v0.1.16

- Added provider-neutral realtime voice setup for Gemini Live and Grok Voice,
  including provider selection, API key validation, model/voice/language
  controls, and provider-specific status in the control plane.
- Added xAI Grok Voice Agent support for realtime speech-to-speech sessions,
  including language hints, manual audio turn commits, tool-call routing, and
  transcript handling tuned for cumulative Grok transcription events.
- Refactored control-plane navigation around consistent Back/Close behavior so
  menus, pickers, status views, and action dialogs return to their parent
  surface instead of leaking stale pickers or collapsing the menu stack.
- Added the optional `matrixclaw-telephony-gateway` binary for self-hosted
  Asterisk/SIP deployments, bridging ARI `externalMedia` RTP audio into
  MatrixClaw realtime voice sessions.
- Added approval-gated `telephony_call` tooling, outbound call objectives,
  inbound caller allowlists, phone-specific prompts, final call transcripts,
  post-call reports, and temporary MP3 call recording plumbing.
- Improved telephony runtime stability with faster inbound answering, a single
  long-lived ARI app listener, hangup-extension filtering, safer RTP/VAD turn
  handling, and cleanup for realtime close races.
- Updated release packaging, installer, uninstall script, local release build,
  and Homebrew template to include `matrixclaw-telephony-gateway`.
- Documented realtime voice providers, telephony gateway boundaries, SIP/PBX
  deployment assumptions, environment variables, and privacy considerations.

## v0.1.15

- Reworked Telegram around normal private-chat sessions again: `/new`,
  `/sessions`, session use, and session deletion no longer depend on forum
  topics or `message_thread_id` routing.
- Added Telegram inline and guest delivery support so the bot can be invoked
  from other chats, edit the inline placeholder with the assistant answer, and
  answer guest-mode requests through the new Bot API flow.
- Improved Telegram live delivery with draft previews, a compact thinking
  placeholder, clearer running states, persistent inline request recovery, and
  fewer duplicate or stale delivery updates.
- Fixed Telegram voice/TTS routing so generated audio follows the originating
  chat or inline message, while the model only sends extra written text when it
  is actually useful.
- Added Telegram inline location handling so geolocation attached by Telegram is
  passed into the assistant request instead of being lost.
- Added browser module plumbing and managed browser MCP configuration paths,
  including daemon/client/control-plane APIs for browser provider state.
- Expanded storage APIs with base64 byte reads for durable and temporary files,
  and made storage not-found handling use typed errors instead of text matching.
- Made voice and session-LLM error handling rely on typed errors, removing more
  phrase-based diagnostics and locale-sensitive behavior.

## v0.1.14

- Added smart web research with `web_research`, `web_research_ask`, and
  `web_research_status`, returning compact answers, facts, sources, warnings,
  next actions, and reusable `research_id` values.
- Added the shared `internal/work` storage layer with `work_jobs`,
  `work_artifacts`, and `work_facts` for heavy assistant jobs and large runtime
  artifacts.
- Moved new web research persistence onto the shared work tables, leaving raw
  page text, HTML, browser snapshots, and extraction artifacts out of the main
  provider prompt by default.
- Added deterministic web extraction for titles, snippets, page text chunks,
  schema-style facts, ratings, and review counts, with browser fallback support
  for dynamic or sparse pages.
- Updated `web_fetch` compatibility behavior: task mode now routes through web
  research extraction, while plain URL fetch returns compact diagnostics and
  artifact references instead of long raw excerpts.
- Kept `web_search` as a compact compatibility search tool and updated runtime
  guidance to prefer `web_research` for current, source-backed answers.
- Added MCP browser adapter wiring so web research can use a configured browser
  MCP server as its fallback renderer.
- Mirrored subagent lifecycle state into the shared work layer and made
  `read_subagent_result` return compact job summaries and refs instead of child
  transcript excerpts.
- Refactored web tool wiring around a single injected web service adapter,
  removing hidden global state between `web_fetch`, `web_search`, and
  `web_research`.

## v0.1.13

- Added live Terminal subagent cards for `delegate_task` and `spawn_subagent`,
  with Matrix-style codenames, running/completed/failed/canceled states,
  expandable task text, and metadata previews.
- Added async subagent state merging so spawned background agents keep updating
  the original tool card after the spawn result is returned.
- Added queued busy input behavior: Enter queues while the assistant is busy,
  with `/queue`, `/steer`, `/interrupt`, and `/busy` commands for explicit
  control.
- Reworked the TUI status line to show the main model phase first and append
  active subagent or queued-input details.
- Added `/context clear`, clear markers, compact markers, context blocks, and
  corrected header token estimates based on effective post-clear context.
- Added persistent session input storage for queued/steered/interrupted user
  messages.
- Refined chat scrolling, viewport restoration, command pickers, permission
  rendering, and subagent/tool previews.
- Split local voice runtime management into Piper, Supertonic, and Whisper.cpp
  drivers with install/status coverage.
- Added README release highlights for the live-subagents/context release.

## v0.1.12

- Added MatrixClaw subagents through `delegate_task`, with native child-session
  runs and external Codex/Claude Code runtime options.
- Added model-facing subagent guidance so assistants know when to delegate
  bounded work and which runtimes are available.
- Added subagent task persistence, parent/child session links, result delivery,
  and terminal rendering for delegated work.
- Added durable memory and assistant-facing `memory` tools, plus API,
  daemon-client, and controlplane support.
- Added session model/title improvements and external-agent runtime discovery
  updates.
- Added TUI self-restart support after daemon updates.

## v0.1.11

- Refactored the Terminal UI stack by moving shared command-menu components into
  reusable surface components.
- Reworked command, picker, prompt, confirm, form, and info dialogs for more
  consistent rendering and navigation.
- Added dialog occlusion handling and simplified controlplane picker
  presentation.
- Tightened setup screen rendering, provider editing, storage/temp views, and
  module picker behavior.
- Updated CI lint configuration for Go 1.26 and limited golangci-lint to new
  issues.

## v0.1.10

- Added daemon-first local voice modules: Text to Speech now supports Piper and
  Supertonic 3, while Speech to Text supports Whisper.cpp through the same
  shared module UI used by Terminal and Telegram.
- Added local voice runtime installation with `install.sh --voice-runtime` and
  `scripts/install_voice_runtime.sh` for Piper, Supertonic, Whisper.cpp, and
  ffmpeg.
- Added Run Per Task and Always Running modes for local voice providers. Run Per
  Task is the memory-saving default; Always Running keeps Piper, Supertonic, or
  Whisper.cpp warm for lower startup latency.
- Added online catalog-backed voice/model selection: Piper voices by language,
  Supertonic voice styles and language modes, and Whisper.cpp model tiers from
  `tiny` through `large-v3`.
- Added local Whisper.cpp speech-to-text execution through `whisper-cli` and
  `whisper-server`, with STT request limits sized for Telegram voice/audio
  uploads.
- Added voice status screens with installed storage, selected provider/model,
  runtime mode, and live RAM usage for managed local processes.
- Fixed local Piper text-to-speech so longer responses are generated without
  returning only the first chunk.
- Added Telegram voice delivery for TTS tool results and `/tts`, with generated
  audio saved into Matrixclaw Storage under `telegram/audio/`.
- Fixed Telegram TTS/STT daemon calls to use the long voice-runtime timeout
  instead of the short JSON timeout.
- Added storage/temp file documentation and kept Telegram-downloaded files in
  Matrixclaw storage with collision-safe names.
- Documented daemon-first architecture, local voice run modes, storage/temp
  files, Telegram voice/file flow, and open-source voice runtime installation.

## v0.1.9

- Added OpenAI Codex subscription OAuth provider support and provider-login CLI
  plumbing.
- Added Telegram image/document upload handling backed by Matrixclaw storage,
  including temporary files and explicit save/delete controls.
- Added Telegram voice/audio transcription and text-to-speech delivery flows.
- Added daemon API and controlplane support for local voice modules.
- Added MCP, storage, automation, provider, and module command refinements.
- Added daemon stop controls, Piper runtime management, and process status
  helpers for local runtime processes.
- Improved Ubuntu install/runtime discovery, automation delivery fan-out to
  Telegram, and voice runtime activation guards.
- Documented Storage and Voice modules.

## v0.1.8

- Added session capabilities so Matrixclaw and external-agent sessions expose
  only the controls that apply to their runtime.
- Marked Provider, Permission Mode, and Planning Mode as Matrixclaw-only for
  Codex sessions, with explicit explanations instead of silent no-op behavior.
- Refined the New Session picker copy for Matrixclaw and Codex runtime choices.
- Reworked Codex module options into editable Path and Enabled controls, with
  Enabled opening a standard picker and Path using the standard text prompt.
- Fixed external-agent path updates so changing the Codex binary path does not
  accidentally reset the enabled state.
- Renamed user-facing Goal/Plan labels to Planning Mode.

## v0.1.7

- Added a persistent Planning Mode runner with SQLite-backed checkpoints for
  current item, last run, status, attempts, and errors.
- Changed plan execution from "model runs the whole plan" to one executable
  item at a time, with the daemon selecting the next leaf task.
- Added task/subtask execution semantics: parent items with open children are
  treated as sections and auto-close when all children are terminal.
- Made successful plan-run steps close the checkpointed item in core, reducing
  reliance on the model remembering to call `plan_update_item`.
- Kept blocked plan steps open and recorded blocked runner state instead of
  incorrectly marking work done.
- Improved TUI planning panel behavior, auto-run continuation, and plan summary
  display during multi-item execution.
- Documented Planning Mode architecture in `docs/PLANNING.md`.

## v0.1.6

- Added TUI startup update checks against the latest GitHub Release, with a
  shared confirmation dialog and `matrixclaw update` CLI commands.
- Added update installation through the release installer and a follow-up TUI
  prompt to restart the daemon so the service binary is refreshed.
- Added `/modules -> External Agents` management with enable/disable controls,
  installed state, resolved binary path, mode, and version details.
- Moved external-agent daemon wiring into a built-in registry factory so future
  agents can be added without changing core session logic.
- Fixed Server Status back navigation by giving status info dialogs a return
  command and expanding the generic Info back key handling.
- Documented auto-update and external-agent management flows.

## v0.1.5

- Improved Codex external-agent sessions: restored thread resume handling,
  normalized Codex tool activity into shared tool-call events, and preserved
  streamed `text -> tool -> text` ordering.
- Fixed TUI rendering so assistant text before and after tool calls is shown in
  the correct order without reimplementing Codex edits or diffs.
- Restored mouse-wheel scrolling in the terminal chat while keeping keyboard
  copy support for selected chat blocks.
- Cleaned up external-agent runtime plumbing and documentation so future
  runtimes can reuse the same event path.
- Refined TUI and Telegram command-menu parity.

## v0.1.4

- Added Codex as an external agent runtime with app-server session attachment,
  CLI discovery/start commands, and daemon API support.
- Moved session architecture toward runtime-scoped settings: sessions now carry
  runtime, provider/model, and permission mode state.
- Added runtime-aware session creation for MatrixClaw and Codex in the shared
  controlplane used by TUI and Telegram.
- Moved Provider and Permission Mode out of the top-level menu and into
  session-scoped actions.
- Fixed Telegram provider switching callbacks and DeepSeek/OpenAI-compatible
  reasoning-content handling.

## v0.1.3

- Replaced the repository-hosted README demo GIF with a GitHub attachment link
  and removed the large media file from git history.
- Changed empty-provider setup continuation to use the shared confirmation card.

## v0.1.2

- Fixed macOS installer compatibility by removing a GNU-specific `sed` script
  from latest-release detection.
- Fixed installer cleanup after download failures so network errors do not
  trigger a secondary `tmp: unbound variable` failure.
- Added `matrixclaw tui [WORKDIR]` for opening a terminal session rooted at an
  explicit project directory, including external macOS volumes.
- Improved filesystem tool errors to show the active working directory when a
  requested path is outside the session root.

## v0.1.1

- Improved provider setup and TUI provider editing: model pickers now open on
  the active model, tool-use pickers no longer show a misleading active marker,
  and provider edit dialogs keep consistent back/save navigation.
- Refreshed README positioning around `matrixclaw` as local personal AI
  infrastructure and moved README media assets under `.github/assets`.

## v0.1.0

- Added daemon-backed terminal and Telegram clients.
- Added SQLite-backed sessions, runs, approvals, files, and client deliveries.
- Added setup flow for providers, daemon settings, Telegram, timezone, and assistant profile.
- Added automation jobs for reminders and scheduled AI tasks.
- Added release-readiness hardening for automation fires, SSE fan-out, Telegram monitoring, and daemon bind safety.
- Simplified setup/provider and storage API contracts to reduce daemon API/client drift.
