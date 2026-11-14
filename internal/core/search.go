package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/tools"
)

const defaultSearchLimit = 20

const (
	sessionSearchToolName = "session_search"
	sessionSearchLimit    = 10
	// sessionSearchAround is how many messages a read shows on each side.
	sessionSearchAround = 4
	// sessionSearchMessageRunes cuts each message a read shows.
	sessionSearchMessageRunes = 2000
)

func (c *Core) Search(ctx context.Context, filter SearchFilter) (SearchReport, error) {
	filter.Query = strings.TrimSpace(filter.Query)
	filter.SessionID = strings.TrimSpace(filter.SessionID)
	if filter.Query == "" {
		return SearchReport{}, fmt.Errorf("%w: search query is required", ErrInvalidInput)
	}
	if filter.Limit <= 0 {
		filter.Limit = defaultSearchLimit
	}
	results, err := c.store.SearchMessages(ctx, filter)
	if err != nil {
		return SearchReport{}, err
	}
	return SearchReport{Query: filter.Query, Results: results}, nil
}

// NewSessionSearchTool lets models recall earlier sessions with the user: an
// owner's run searches every session clients list, any other run (a member's,
// a guest's, a call outside a run) only its own session.
func NewSessionSearchTool(app *Core) tools.Executor {
	return &sessionSearchTool{app: app}
}

type sessionSearchTool struct {
	app *Core
}

func (t *sessionSearchTool) Spec() tools.Spec {
	return tools.Spec{
		ID:              sessionSearchToolName,
		Description:     "Search what you and the user said in earlier sessions (tool output is not searched); matches come back grouped by session with their message ids, best first. A match holds every word of the query, or when no message does, some of them; a word ending in * matches words it starts. The current run's own messages are left out. Narrow with session_id, working_dir (sessions in that directory or below), since and until (YYYY-MM-DD or RFC 3339). Pass message_id alone to read the messages around a match. Use it when the user refers to an earlier conversation (\"like last time\", \"the bug we discussed\") or when past decisions matter to the task.",
		Effect:          tools.EffectReadOnly,
		Namespace:       "core.memory",
		Category:        tools.CategoryAutomation,
		InputJSONSchema: sessionSearchToolSchema,
	}
}

type sessionSearchInput struct {
	Query      string `json:"query"`
	SessionID  string `json:"session_id"`
	WorkingDir string `json:"working_dir"`
	Since      string `json:"since"`
	Until      string `json:"until"`
	MessageID  string `json:"message_id"`
	Limit      int    `json:"limit"`
}

func (t *sessionSearchTool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	var input sessionSearchInput
	if len(call.Args) > 0 {
		if err := json.Unmarshal(call.Args, &input); err != nil {
			return tools.Result{}, tools.InvalidArgs(sessionSearchToolName, err)
		}
	}
	reach, err := t.app.searchReach(ctx, call)
	if err != nil {
		return tools.Result{}, err
	}
	var result tools.Result
	if strings.TrimSpace(input.Query) == "" && strings.TrimSpace(input.MessageID) != "" {
		result, err = t.app.readAround(ctx, reach, strings.TrimSpace(input.MessageID))
	} else {
		result, err = t.app.searchSessions(ctx, reach, call, input)
	}
	if errors.Is(err, ErrInvalidInput) || errors.Is(err, ErrNotFound) {
		return tools.Result{Content: err.Error(), Status: tools.ResultStatusError}, nil
	}
	return result, err
}

// searchReach is the one session a call may search, or "" when it may search
// every session: only a call in an owner's run may.
func (c *Core) searchReach(ctx context.Context, call tools.Call) (string, error) {
	if call.RunID != "" {
		run, err := c.store.GetRun(ctx, call.RunID)
		if err != nil {
			return "", err
		}
		if run.Role == RoleOwner {
			return "", nil
		}
	}
	if call.SessionID == "" {
		return "", fmt.Errorf("%w: session_search needs a session", ErrInvalidInput)
	}
	return call.SessionID, nil
}

// searchSessions searches for messages holding every word of the query, or
// when none does, any of them; the call's own run is left out.
func (c *Core) searchSessions(ctx context.Context, reach string, call tools.Call, input sessionSearchInput) (tools.Result, error) {
	filter := SearchFilter{Query: input.Query, SessionID: strings.TrimSpace(input.SessionID), Conversation: true, ExceptRunID: call.RunID, WorkingDir: cleanSearchDir(input.WorkingDir), Limit: input.Limit}
	if filter.Limit <= 0 || filter.Limit > 3*sessionSearchLimit {
		filter.Limit = sessionSearchLimit
	}
	if reach != "" {
		if filter.SessionID != "" && filter.SessionID != reach {
			return tools.Result{}, fmt.Errorf("%w: this run may search only its own session", ErrInvalidInput)
		}
		filter.SessionID = reach
	}
	var err error
	if filter.Since, err = parseSearchTime(input.Since, false); err != nil {
		return tools.Result{}, err
	}
	if filter.Until, err = parseSearchTime(input.Until, true); err != nil {
		return tools.Result{}, err
	}
	report, err := c.Search(ctx, filter)
	if err == nil && len(report.Results) == 0 && len(strings.Fields(filter.Query)) > 1 {
		filter.AnyWord = true
		report, err = c.Search(ctx, filter)
	}
	if err != nil {
		return tools.Result{}, err
	}
	grouped := SessionSearchReport{Query: report.Query, AnyWord: filter.AnyWord, Sessions: []SessionSearchResult{}}
	index := map[string]int{}
	for _, match := range report.Results {
		pos, ok := index[match.SessionID]
		if !ok {
			session, err := c.store.GetSession(ctx, match.SessionID)
			if err != nil {
				return tools.Result{}, err
			}
			grouped.Sessions = append(grouped.Sessions, SessionSearchResult{Session: session})
			pos = len(grouped.Sessions) - 1
			index[match.SessionID] = pos
		}
		grouped.Sessions[pos].Matches = append(grouped.Sessions[pos].Matches, match)
	}
	return tools.Result{Content: formatSessionSearch(grouped, call.SessionID, reach != ""), Metadata: grouped, Status: tools.ResultStatusSuccess}, nil
}

// readAround shows the conversation around one message of a session the
// call may read; the id may leave out its msg_ prefix.
func (c *Core) readAround(ctx context.Context, reach string, messageID string) (tools.Result, error) {
	message, err := c.store.GetMessage(ctx, messageID)
	if errors.Is(err, ErrNotFound) && !strings.HasPrefix(messageID, "msg_") {
		messageID = "msg_" + messageID
		message, err = c.store.GetMessage(ctx, messageID)
	}
	if errors.Is(err, ErrNotFound) {
		return tools.Result{}, fmt.Errorf("%w: no message %s", ErrNotFound, messageID)
	}
	if err != nil {
		return tools.Result{}, err
	}
	if reach != "" && message.SessionID != reach {
		return tools.Result{}, fmt.Errorf("%w: this run may read only its own session", ErrInvalidInput)
	}
	session, err := c.store.GetSession(ctx, message.SessionID)
	if err != nil {
		return tools.Result{}, err
	}
	messages, err := c.store.ListConversationAround(ctx, message.SessionID, message.Seq, sessionSearchAround, sessionSearchAround+1)
	if err != nil {
		return tools.Result{}, err
	}
	lines := []string{fmt.Sprintf("Session %s %q, around %s:", session.ID, session.Title, messageID)}
	for _, m := range messages {
		mark := ""
		if m.ID == messageID {
			mark = " (the match)"
		}
		lines = append(lines, "", fmt.Sprintf("%s %s %s%s:", m.ID, m.Role, searchTime(m.CreatedAt), mark), textutil.Clip(strings.TrimSpace(m.Content), sessionSearchMessageRunes, "..."))
	}
	if len(messages) == 0 {
		lines = append(lines, "No user or assistant messages around it.")
	}
	return tools.Result{Content: strings.Join(lines, "\n"), Status: tools.ResultStatusSuccess}, nil
}

func formatSessionSearch(report SessionSearchReport, current string, ownOnly bool) string {
	if len(report.Sessions) == 0 {
		text := fmt.Sprintf("No messages matched %q.", report.Query)
		if ownOnly {
			text += " This run searches only its own session."
		}
		return text + " Try fewer or other words."
	}
	lines := []string{fmt.Sprintf("Matches for %q, best first:", report.Query)}
	if report.AnyWord {
		lines[0] = fmt.Sprintf("No message holds every word of %q; matches of some of them, best first:", report.Query)
	}
	for _, found := range report.Sessions {
		session := found.Session
		head := fmt.Sprintf("- session %s %q, started %s", session.ID, session.Title, searchTime(session.CreatedAt))
		if session.WorkingDir != "" {
			head += ", in " + session.WorkingDir
		}
		if session.ID == current {
			head += " (this session)"
		}
		lines = append(lines, head)
		for _, match := range found.Matches {
			snippet := textutil.Clip(strings.Join(strings.Fields(match.Snippet), " "), 300, "...")
			lines = append(lines, fmt.Sprintf("  - %s %s %s: %s", match.MessageID, match.Role, searchTime(match.CreatedAt), snippet))
		}
	}
	lines = append(lines, `Read the messages around a match with session_search {"message_id": "<id>"}.`)
	return strings.Join(lines, "\n")
}

func searchTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// parseSearchTime reads a date (the start of that day, or the end of it for
// an upper bound) or an RFC 3339 time; empty is no bound.
func parseSearchTime(value string, end bool) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if day, err := time.Parse(time.DateOnly, value); err == nil {
		if end {
			day = day.AddDate(0, 0, 1)
		}
		return day, nil
	}
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is neither YYYY-MM-DD nor an RFC 3339 time", ErrInvalidInput, value)
	}
	return at, nil
}

func cleanSearchDir(dir string) string {
	return strings.TrimRight(strings.TrimSpace(dir), "/")
}

var sessionSearchToolSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {"type": "string", "description": "Words to search for in earlier messages."},
    "session_id": {"type": "string", "description": "Search only this session."},
    "working_dir": {"type": "string", "description": "Search only sessions in this directory or below it."},
    "since": {"type": "string", "description": "Only messages from this date or time on (YYYY-MM-DD or RFC 3339)."},
    "until": {"type": "string", "description": "Only messages up to this date (inclusive) or before this time."},
    "message_id": {"type": "string", "description": "Without query: read the messages around this match."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 30, "description": "Maximum matches to return; 10 when omitted."}
  },
  "additionalProperties": false
}`)
