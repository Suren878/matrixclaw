# Web client

`matrixclawd` serves a browser client at its own address: open
`http://127.0.0.1:8080/` (the daemon's `daemon.http_addr`) and sign in with
the API token. It shows the same sessions as the terminal and Telegram:
start a task in the terminal, answer its approval in the browser, continue
from Telegram.

## What it does

- **Sessions:** the list on the left; switch with a click, **+** (or
  `/new`) starts one, the arrow next to a session opens its actions
  (rename, delete, model) from `/session`.
- **Chat:** replies stream as the model writes them; the model's reasoning
  folds under "Thinking". Tool calls are cards titled as in the terminal
  (`internal/toolview`): title, main parameter, the file change as a diff,
  and the output when opened.
- **Run status:** the header says what the run does; under the transcript a
  line shows "Thinking: ..." with the model's latest reasoning or "Preparing
  <tool>" (`run.activity`). **Stop** (or `Esc`) cancels the run.
- **While a run works** a message steers it at its next step; the selector
  next to **Send** switches to queue (run after this one) or interrupt.
  Queued messages wait above the composer until the run takes them.
  `/queue <text>`, `/steer <text>` and `/busy queue|steer|interrupt` work as
  in the terminal.
- **Approvals** dock above the composer with what the call would do: the
  command and its directory, the file diff, or the arguments. Answer
  **Allow**, **Always: session**, **Always: global** (owner only),
  **Deny** or **Deny with reason**. A subagent's approvals appear in its
  parent session, marked with the subagent's name.
- **Todo and tasks:** the panel on the right (the list icon) shows the
  session goal, the todo list and the session's background commands and
  subagents, with **Stop** for running ones.
- **Context and cost:** the header shows the context used of the model's
  window and what the session has cost so far ([USAGE.md](USAGE.md)); click
  them for `/context` and `/usage`.
- **Attachments:** the clip button, paste or drop. Images (PNG, JPEG, GIF,
  WebP) go to the model as images, other files as documents it reads with
  its tools, as from Telegram; up to 25 MB each. They are uploaded to
  temporary storage (`web/images/`, `web/files/`, [STORAGE.md](STORAGE.md)).
- **Commands and settings:** type `/` for the command list, or press
  `Ctrl+K` for the menu. Every command, module page and settings form is the
  daemon's own screen (below), so everything `/modules`, `/provider`,
  `/permissions` and the rest offer in the terminal works here too.
- Light and dark follow the system; the button at the bottom left switches
  between auto, dark and light. On a phone the sessions and the panel slide
  over the chat.

Keys: `Enter` sends, `Shift+Enter` adds a line, `/` focuses the composer
with a command, `Tab` completes a command, `Ctrl+K` opens the menu, `Esc`
closes a screen or stops the run.

Not in the browser: voice, the external editor and the terminal's own
`/server` status panel layout (the command's screen is shown instead).

## Sign-in and the token

The client asks for the daemon's API token: `daemon.api_token` in
setup.json (setup generates one) or `MATRIXCLAW_API_TOKEN`. The token is
checked against the daemon and then kept in the tab's `sessionStorage`, so
it is gone when the tab closes; **Remember on this browser** keeps it in
`localStorage` instead. It never goes into a URL or a cookie: every API
request, the event stream included, sends it as `Authorization: Bearer`.
Because the daemon accepts nothing but that header, another site cannot
make your browser act on the daemon (no CSRF), and the page itself runs
under a strict Content-Security-Policy (own scripts only, no inline script
or style, no third-party requests), which keeps injected script from
reading the token. **Sign out** forgets it.

Each browser gets its own binding (`client=web`, a random `external_key`
kept in `localStorage`), so the session it shows is its own, as each
Telegram chat has its own.

## How it works

The client is plain ES modules and CSS in `clients/web/static`, embedded in
`matrixclawd` with `go:embed`; there is no build step and no Node
toolchain. The daemon serves `/` and `/app/...` without a token (they hold
no data) and the API under `/v1/` with one. JetBrains Mono (SIL Open Font
License, `clients/web/static/app/fonts/OFL.txt`) is served from the same
place; the page loads nothing from other hosts.

- **Live updates** follow the read model in
  [ARCHITECTURE.md](ARCHITECTURE.md#live-events-and-the-terminal-read-model):
  subscribe to `GET /v1/events`, load `GET /v1/snapshot`, drop events at or
  below its `event_id`, and start over after the stream ends. `EventSource`
  cannot send the `Authorization` header, so the client reads the stream
  with `fetch` and parses `text/event-stream` itself.
- **Commands and screens:** `GET /v1/commands` lists the commands;
  `POST /v1/commands` with `{client, external_key, line}` runs one, and with
  `{client, external_key, submit, answer}` answers a prompt. The answer is
  the controlplane `Result`: `{screen: {kind, <kind>: {...}}, reload_snapshot}`
  with `kind` one of `text`, `picker`, `form`, `prompt`, `confirm`, `info`.
  The daemon keeps one controlplane dispatcher per binding and caller (with
  its open forms, for 30 minutes), and every request a command makes goes
  through the API with the caller's own `Authorization` and role, so each
  meets the policy of its route.
- **Tool calls:** `POST /v1/toolview` with `{calls: [{name, input,
  metadata}]}` answers each call's title, main and secondary parameters and,
  for file-changing tools, the change as diff hunks. An approval sends its
  params as both input and metadata.
- Model and tool output is shown as text only; replies are rendered from
  markdown into DOM nodes, never as HTML, and links keep only `http`,
  `https` and `mailto` targets.

## Turning it off

```json
{ "daemon": { "web": { "enabled": false } } }
```

The daemon then answers 404 for the client's paths; the API is unchanged.
The setting applies on reload, without a restart.

## Reaching it from another machine

The daemon listens on loopback and refuses any other address unless
`MATRIXCLAW_ALLOW_REMOTE_HTTP=1` is set (and then only with a token). Keep
it on loopback and reach it one of two ways:

- **SSH tunnel** (nothing to configure on the server):

  ```bash
  ssh -N -L 8080:127.0.0.1:8080 user@server
  ```

  then open `http://127.0.0.1:8080/` on your machine.
- **TLS reverse proxy** on the server, for example nginx:

  ```nginx
  server {
      listen 443 ssl;
      server_name claw.example.com;
      # ssl_certificate ...; ssl_certificate_key ...;
      location / {
          proxy_pass http://127.0.0.1:8080;
          proxy_http_version 1.1;
          proxy_set_header Host $host;
          proxy_buffering off;        # the event stream
          proxy_read_timeout 1h;
      }
  }
  ```

  The token is the only lock, so serve it over HTTPS only and keep the
  token long and secret.
