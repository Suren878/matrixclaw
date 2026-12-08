# MCP

matrixclaw speaks the Model Context Protocol in both directions:

- as an **MCP client**, the daemon connects MCP servers you configure, offers
  their tools to the assistant as ordinary matrixclaw tools, lets it read
  their resources and lets you send their prompts with `/prompts`;
- as an **MCP server**, `matrixclaw mcp serve` offers matrixclaw's tools to
  another MCP host over stdio.

Tools, resources and prompts are bridged. Roots, elicitation, sampling and
resource subscriptions are not.

## MCP client

### Configure servers

Open `/modules mcp` (**Modules → MCP**) in the terminal or the Telegram owner
chat. Turn **External MCP** on, then **Add Server**: give it an ID and edit its
name, transport, command, args, endpoint, tool prefix, read-only flag and
timeout. New servers start disabled; enable them on the server's screen. Only
the owner can change MCP settings.

Or edit `setup.json` directly:

```json
{
  "modules": {
    "mcp": {
      "enabled": true,
      "servers": [
        {
          "id": "github",
          "enabled": true,
          "transport": "stdio",
          "command": "npx",
          "args": ["-y", "@modelcontextprotocol/server-github"],
          "env": { "GITHUB_PERSONAL_ACCESS_TOKEN": "..." }
        },
        {
          "id": "docs",
          "enabled": true,
          "transport": "http",
          "endpoint": "http://127.0.0.1:3333/mcp",
          "read_only": true
        }
      ]
    }
  }
}
```

| Field | Meaning |
|---|---|
| `modules.mcp.enabled` | Turns all user-defined servers on or off. |
| `id` | Server ID: lowercased, non-alphanumeric runs become `_`. Used in permission rules. |
| `name` | Display name (defaults to the ID). |
| `enabled` | Whether to connect this server. |
| `transport` | `stdio` (default) or `http` (streamable HTTP). |
| `command`, `args` | Program and arguments of a stdio server. |
| `env` | Extra environment variables for a stdio server. It also inherits the daemon's environment without API key variables and `MATRIXCLAW_*`; name a key here to pass it. Not editable from `/modules`. |
| `endpoint` | URL of an http server. |
| `headers` | Headers sent with every request to an http server, such as `{"Authorization": "Bearer ..."}`. Values are secrets: every client, the owner's included, sees them masked. Names are stored in canonical form; the transport's own headers (`Content-Type`, `Accept`, `Mcp-Session-Id`, ...) are refused. |
| `bearer_token_env` | Variable holding a token an http server gets as `Authorization: Bearer <token>`; read when the server connects. It is kept in `daemon.env` like provider keys and hidden from commands and stdio servers. Set it or an `Authorization` header, not both. |
| `oauth_client_id`, `oauth_client_secret` | A client registered by hand with the server's authorization server, for servers that offer no dynamic registration. The secret is shown masked. |
| `tool_prefix` | Prefix of the tool IDs; defaults to the ID. Must be unique. |
| `read_only` | Treat every tool of this server as read-only (no approval). |
| `timeout_seconds` | Connect timeout (default 15 s) and per-call timeout (default 2 min). Servers added from `/modules` get 30. |

A stdio server needs a `command` and an http server an `endpoint`; an
incomplete entry is refused when saved from `/modules` and skipped when read
from the file. The ID and the tool prefix `browser` are reserved for the
[Browser module](BROWSER.md).

### Sign in with OAuth

An http server without an `Authorization` header or `bearer_token_env` can
ask for a sign-in: its connect fails with "the server asks for sign-in", and
its screen in `/modules mcp` shows **Sign in** (`Sign-in required`). Sign-in
follows the MCP authorization spec (2026-07-28):

1. The daemon sends the server an unauthenticated request and reads the
   `WWW-Authenticate` challenge of its 401: the `resource_metadata` URL and the
   `scope` it asks for.
2. It fetches the protected resource metadata (RFC 9728) from that URL, else
   from `/.well-known/oauth-protected-resource/<endpoint path>`, else from the
   root. Its `resource` must be the endpoint or a parent path on the same
   origin; tokens are asked for that resource (RFC 8707, in the authorization,
   code and refresh requests).
3. It fetches the first authorization server's metadata from the OAuth, then
   the OpenID Connect well-known URLs, and refuses a document whose `issuer`
   differs, endpoints that are not HTTPS (plain HTTP only to a loopback host)
   and a server without `S256` in `code_challenge_methods_supported`.
4. Client: `oauth_client_id` when set, else the client it registered with the
   same issuer and redirect before, else dynamic registration (RFC 7591:
   `application_type: native`, no client secret, `refresh_token` grant).
   Client ID metadata documents are not used: MatrixClaw hosts no HTTPS
   document to name as its client.
5. Scopes are the challenge's, else the metadata's `scopes_supported`, plus
   `offline_access` when the authorization server lists it.
6. The screen shows the authorization URL (PKCE S256, random state). The
   redirect is the daemon itself, `http://127.0.0.1:<daemon port>/v1/mcp/oauth/callback`,
   a route that needs no API token: the sign-in's state authorizes it. A
   browser on the daemon's machine lands there and the sign-in completes.
   A browser on another machine (a phone, a laptop reaching a headless
   server) ends on a page that does not load: copy its address and paste it
   with **Paste the address**. Either way the `iss` of the answer is checked
   (RFC 9207), the code is exchanged and the server reconnects.

Tokens live outside setup.json in `mcp-oauth.json` in the auth directory
(`$MATRIXCLAW_AUTH_DIR`, else `~/.local/state/matrixclaw/auth`), mode 0600,
changed under a file lock; file tools refuse it. An access token is refreshed
a minute before it expires, keeping a rotated refresh token; a refused
refresh drops the tokens and the server asks for sign-in again. Tokens are
sent only to the endpoint they were issued for: changing a server's endpoint
needs a new sign-in. **Sign Out** forgets them and disconnects the server. A
sign-in in progress expires after 10 minutes.

A call the server refuses with 403 `insufficient_scope` fails with "the
server asks for more access", naming the scope, and the server's screen shows
**Sign in** (`Sign-in required`) again: the next sign-in asks for the scopes
granted before plus the challenged ones (the MCP spec's step-up). Client ID
metadata documents are not used.

### How servers run

Changes apply without a daemon restart: added or changed servers connect,
removed ones disconnect, and the others keep their connection. A server that
fails to connect is reported in the module status (`GET /v1/modules`,
**Modules**) while the rest keep working. A server that stops is restarted on
the next call to one of its tools; a call that was running when it died is not
repeated.

### Tool IDs

Each remote tool becomes `mcp_<prefix>_<remote tool>`, lowercased with other
characters turned into `_`. A tool `search_issues` on server `github` becomes
`mcp_github_search_issues`. The remote name is kept as it is, so a server whose
tools already start with its own name doubles it (`mcp_browser_browser_click`).
`GET /v1/tools` lists the registered IDs.

Text and structured results are passed to the model. PNG, JPEG, GIF and
WebP images reach a model with image input with the result (kept in temporary
storage, see [IMAGES.md](IMAGES.md#images-tools-return)); other images and
audio reach it as a placeholder such as `<audio mime=audio/wav bytes=48213>`.

### Deferred tools and `tool_search`

Five or ten servers can bring hundreds of tools whose definitions fill the
context window before the conversation starts. When the definitions of a
run's MCP tools (their names, descriptions and schemas, estimated in tokens)
take more than `modules.mcp.tool_search_percent` of the model's context window
(default 10; 100 never defers; **Modules → MCP → Tool search**), the run gets
them by name only:

- the request's tool list carries the other tools and `tool_search`, whose
  description lists every deferred tool with the first line of its
  description;
- `tool_search {names}` loads tools by name, `tool_search {query}` the five
  that best match the words; its result says which it loaded;
- from the next request on, a loaded tool's definition is part of the tool
  list and the model calls it by its own name.

A loaded tool is the same tool: the same permission rules and approval, plan
mode, read-only subagents (which neither list nor load a tool they could not
call) and restart recovery apply to it. The tools a run may load are fixed
when it starts, as its whole tool list is. Subagents defer and load the same
way, measured against their own model's window, so a child on a small local
model is not handed every MCP definition.

**Prompt cache.** The tool list is the start of the cached prompt prefix, so
it changes only by appending: a loaded definition goes after every tool the
request already had, and nothing is ever removed or reordered. Loading costs
one cache miss from the tool list on, on the next request; every request after
it hits the cache again. Which tools are loaded is read from the session's
history (the `load` of `tool_search` results since the last summary), so a run
resumed after an approval or a restart, and the session's next run, send the
same list as the last request did and keep the cache. A summary drops older
loads with the history it replaces; the model searches again. The alternative,
keeping the list fixed and calling loaded tools through one proxy tool, would
never miss the cache but would make approvals, rules and recovery see the
proxy instead of the tool, and is not done.

### Resources

When a connected server declares resources, the assistant gets two tools for
all such servers:

- `list_mcp_resources {server, cursor}` lists a server's resources (URI, name,
  type, description) and its resource templates, one page at a time;
- `read_mcp_resource {server, uri}` reads one: text as it is, binary contents
  as a placeholder with type and size.

Both are read-only: they never ask, run in plan mode and in read-only
subagents, and rerun after a restart. Their permission subjects are
`<server>__list_resources` and `<server>__read_resource`, so a rule on a
server's tools (`deny mcp github__*`) covers its resources.

### Prompts

A server's prompts are templates the user picks, not something the model
calls, so they are a command rather than a skill: `/prompts` lists the prompts
of the connected servers; picking one fills its arguments in a form (required
ones are marked) and sends what the server renders as your message in the
current session. Only the owner renders prompts.

### Approvals and permission rules

Remote servers can wrap browsers, databases, cloud APIs or shells, so their
tools ask for approval by default:

- tools of a server with `read_only: false` ask for approval, unless a
  permission rule or the session's permission mode allows them;
- tools of a server with `read_only: true` run without asking;
- on the managed browser server, only the tools that read the open page skip
  approval (see [Browser](BROWSER.md)).

Permission rules for MCP tools use the tool name `mcp` and match
`<server id>__<remote tool>` with `*` wildcards:

```text
/permissions add allow mcp github__search_*    every search tool of the github server
/permissions add deny mcp github__* global     every tool of the server, in all sessions
```

Mark a server `read_only` only when it cannot change anything; database,
browser, cloud, email, ticketing and shell servers should stay approval-gated
unless their own configuration enforces read-only access.

Tool calls and results are stored in the session history like any other tool.

## MCP server

`matrixclaw mcp serve` runs a stdio MCP server that offers the daemon's tool
registry (`GET /v1/tools`) to an MCP host and runs each call through
`POST /v1/tools/execute` in one matrixclaw session. It starts the daemon if it
is not running.

```bash
matrixclaw mcp serve --session SESSION_ID [--workdir DIR]
```

| Option | Meaning |
|---|---|
| `--session`, `-s` | Session the calls run in. Required, or set `MATRIXCLAW_MCP_SESSION_ID`. |
| `--workdir`, `-C` | Working directory passed to tool calls (defaults to the session's). |

Configure it in the host as a stdio server command, for example:

```json
{
  "mcpServers": {
    "matrixclaw": {
      "command": "matrixclaw",
      "args": ["mcp", "serve", "--session", "sess_123", "--workdir", "/path/to/project"]
    }
  }
}
```

Calls follow the session's permission rules and mode. A call that needs
approval is not run: the host gets an error result
`matrixclaw approval required: ...` and the approval is left pending in the
session (`GET /v1/approvals`). Approving it runs the call in the session, but
the result is not sent back to the host; allow the tool with a permission rule
if the host should call it directly.
