# Memory

What the native agent remembers between sessions, and how it finds what was
said before. The code is in `internal/memory` (entries, the index, the
`memory` tool) and `internal/core/search.go` (`session_search`).

## Memory entries

An entry is one durable note: a scope (`user`, `project` for one working
directory, `global`), an optional key, a one-line description (at most 200
characters) and the content. The model adds, replaces and removes entries
with the `memory` tool, which asks first unless the permission mode lets it
run; session reviews suggest entries that wait for the owner on `/memory
pending` ([SKILLS.md](SKILLS.md#learning-from-sessions)). Entries live in
the `memories` table, searchable through `memory_fts`.

A run sees the `user` and `global` entries and the `project` entries of its
working directory or a directory above it. A run without a working directory
sees no project entries. Subagents see no memory.

## The index in the prompt

Every top-level native run starts with an index of the entries it sees, one
line each:

```text
Memory (one line per entry: id [scope/key] summary):
- memory_3f2a… [project/tests] how this project runs its tests
- memory_91c0… [user] Prefers short commit messages in English.
- 12 more entries are not listed; a memory search finds them.
```

The summary is the description, or the start of the content without one, cut
at 150 characters. The index holds at most 8 KiB (`memory.IndexBytes`).
When the entries do not fit, the project's entries go first, then the rest
by their last use or change, newest first: reading an entry in full records
its use, so entries nobody reads sink and drop out first. The lines kept are
listed by scope and creation time, not by use, so the index text, and with it
the provider's cached prompt prefix, changes only when the set of entries
does.

The index is part of the system prompt, which a run builds once. Entries
added, changed or removed during the run reach the model as a context note
("Memory changed during this run: ...") naming only those entries.

## The memory tool

| Action | What it does | Asks |
|---|---|---|
| `list` (default) | entries of a scope, newest first | never |
| `read {id}` | one entry in full; records its use | never |
| `search {query}` | entries whose key, description or content hold any of the words (prefixes match), best first | never |
| `add`, `replace`, `remove` | change memory | unless the mode allows it |

`list`, `read` and `search` are allowed in every permission mode
(`permission.Builtin`) and count as read-only in plan mode.

## Searching earlier sessions

`session_search {query}` searches the messages of earlier sessions in the
full-text index (`message_fts`) and returns excerpts grouped by session, with
the message id, role and time and the session's title, start and working
directory. A match holds every word of the query; when no message does, the
search is repeated for messages holding any of them, and says so. `word*`
matches a prefix. The messages of the calling run are left out.
`session_id`, `working_dir` (sessions in that directory or below) and
`since`/`until` (a date or an RFC 3339 time) narrow it; `limit` is 10 by
default, at most 30. `session_search {message_id}` reads the messages around
a match (four before, the match and four after, each cut at 2000 characters).

Only what the user and the assistant said is searched: tool results,
tool-call steps, engine notes, summaries and subagent sessions are left out.
The clients' `/search` (`GET /v1/search`) still searches every indexed
message.

Who may search what follows the role the run acts for (`runs.role`):

- the API records the role of the request that sent the message (the
  `X-Matrixclaw-Role` header) on its run and on a queued message; a run
  nobody sent (a wake, goal or automation run, a subagent's first run) takes
  the role of the session's latest run, or of its parent session's;
- an **owner's** run searches and reads every session clients list;
- a **member's** or **guest's** run (a Telegram guest or inline answer runs as
  a guest, often in one of the owner's sessions) searches and reads only the
  session it runs in, whose history it already has; a call outside a run
  (tools API, voice) does the same.

The HTTP API itself keeps reads open to every role, `GET /v1/search`
included; the limit above is on what a model can pull into a conversation
with someone other than the owner.

## Files a session has seen

Not memory in the model's sense, but kept for the same reason: the
`session_files` table holds the size and hash of each file a session last
read or wrote, so after a daemon restart the file tools still let it edit
those files without reading them again. A file changed since is refused until
it is read again. The rows are deleted with their session.
