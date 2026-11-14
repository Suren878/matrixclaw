package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// conversationClause keeps what the user and the assistant said: no tool
// results, tool-call steps, engine notes or summaries.
const conversationClause = `m.role IN ('user', 'assistant') AND m.origin = '' AND m.compaction_json = '' AND m.content <> ''`

func (s *SQLiteStore) SearchMessages(ctx context.Context, filter core.SearchFilter) ([]core.SearchResult, error) {
	query := buildFTSQuery(filter.Query, filter.AnyWord)
	if query == "" {
		return nil, fmt.Errorf("%w: the search query has no words", core.ErrInvalidInput)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	sqlQuery := `
SELECT m.id, m.session_id, f.role,
       snippet(message_fts, 1, '[', ']', '...', 24) AS snippet,
       f.provider, f.model, bm25(message_fts) AS rank, m.created_at
FROM message_fts f
JOIN messages m ON m.seq = f.rowid
JOIN sessions s ON s.id = m.session_id
WHERE message_fts MATCH ?`
	args := []any{query}
	if filter.SessionID != "" {
		sqlQuery += " AND m.session_id = ?"
		args = append(args, filter.SessionID)
	}
	if filter.Conversation {
		sqlQuery += " AND s.hidden = 0 AND " + conversationClause
	}
	if filter.ExceptRunID != "" {
		sqlQuery += " AND m.run_id <> ?"
		args = append(args, filter.ExceptRunID)
	}
	if filter.WorkingDir != "" {
		sqlQuery += " AND (s.working_dir = ? OR substr(s.working_dir, 1, length(?) + 1) = ? || '/')"
		args = append(args, filter.WorkingDir, filter.WorkingDir, filter.WorkingDir)
	}
	if !filter.Since.IsZero() {
		sqlQuery += " AND m.created_at >= ?"
		args = append(args, formatTime(filter.Since))
	}
	if !filter.Until.IsZero() {
		sqlQuery += " AND m.created_at < ?"
		args = append(args, formatTime(filter.Until))
	}
	sqlQuery += "\nORDER BY rank\nLIMIT ?"
	args = append(args, limit)
	return queryAll(ctx, s.db, "search results", func(row rowScanner) (core.SearchResult, error) {
		var result core.SearchResult
		var createdAt string
		if err := row.Scan(&result.MessageID, &result.SessionID, &result.Role, &result.Snippet, &result.Provider, &result.Model, &result.Rank, &createdAt); err != nil {
			return core.SearchResult{}, err
		}
		result.CreatedAt = mustParseTime(createdAt)
		return result, nil
	}, sqlQuery, args...)
}

// ListConversationAround returns, in seq order, up to before user and
// assistant messages of the session before seq and up to after from seq on,
// leaving out tool results, tool-call steps, engine notes and summaries.
func (s *SQLiteStore) ListConversationAround(ctx context.Context, sessionID string, seq int64, before int, after int) ([]transcript.Message, error) {
	columns := `m.id, m.session_id, m.run_id, m.role, m.origin, m.content, m.parts_json, m.model, m.provider, m.created_at, m.updated_at, m.seq, m.compaction_json`
	return s.queryMessages(ctx, `
SELECT * FROM (SELECT `+columns+` FROM messages m WHERE m.session_id = ? AND m.seq < ? AND `+conversationClause+` ORDER BY m.seq DESC LIMIT ?)
UNION ALL
SELECT * FROM (SELECT `+columns+` FROM messages m WHERE m.session_id = ? AND m.seq >= ? AND `+conversationClause+` ORDER BY m.seq ASC LIMIT ?)
ORDER BY seq ASC`, sessionID, seq, before, sessionID, seq, after)
}

// upsertMessageSearch replaces the search row of a stored message; rows are
// keyed by messages.seq.
func upsertMessageSearch(ctx context.Context, execer sqlExecer, message transcript.Message) error {
	if message.ID == "" {
		return nil
	}
	if _, err := execer.ExecContext(ctx, `DELETE FROM message_fts WHERE rowid = (SELECT seq FROM messages WHERE id = ?)`, message.ID); err != nil {
		return fmt.Errorf("store: clear message search row: %w", err)
	}
	if _, err := execer.ExecContext(ctx, `
INSERT INTO message_fts(rowid, role, content, provider, model)
SELECT seq, ?, ?, ?, ? FROM messages WHERE id = ?`,
		string(message.Role),
		messageSearchContent(message),
		message.Provider,
		message.Model,
		message.ID,
	); err != nil {
		return fmt.Errorf("store: upsert message search row: %w", err)
	}
	return nil
}

func messageSearchContent(message transcript.Message) string {
	parts := []string{message.Content}
	for _, part := range message.Parts {
		switch part.Kind {
		case transcript.MessagePartKindText:
			if part.Text != nil {
				parts = append(parts, part.Text.Text)
			}
		case transcript.MessagePartKindReasoning:
			if part.Reasoning != nil {
				parts = append(parts, part.Reasoning.Text)
			}
		case transcript.MessagePartKindToolCall:
			if part.ToolCall != nil {
				parts = append(parts, part.ToolCall.Name, part.ToolCall.Input)
			}
		case transcript.MessagePartKindToolResult:
			if part.ToolResult != nil {
				parts = append(parts, part.ToolResult.Name, part.ToolResult.Content)
			}
		case transcript.MessagePartKindFinish:
			if part.Finish != nil {
				parts = append(parts, part.Finish.Message)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// buildFTSQuery matches messages holding every word of query, or with any
// one of them; a word ending in * matches the words it starts.
func buildFTSQuery(query string, any bool) string {
	fields := strings.Fields(strings.TrimSpace(query))
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		prefix := strings.HasSuffix(field, "*")
		field = strings.ReplaceAll(strings.Trim(field, `"*`), `"`, `""`)
		if field == "" {
			continue
		}
		term := `"` + field + `"`
		if prefix {
			term += "*"
		}
		terms = append(terms, term)
	}
	if any {
		return strings.Join(terms, " OR ")
	}
	return strings.Join(terms, " ")
}

// indexUnsearchedMessages indexes messages without a search row, such as
// streamed snapshots whose final update never arrived.
func indexUnsearchedMessages(db *sql.DB) error {
	rows, err := db.Query(`SELECT seq FROM messages WHERE seq NOT IN (SELECT rowid FROM message_fts) ORDER BY seq`)
	if err != nil {
		return fmt.Errorf("store: list unsearched messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var pending []int64
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return fmt.Errorf("store: scan unsearched message: %w", err)
		}
		pending = append(pending, seq)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate unsearched messages: %w", err)
	}
	if len(pending) == 0 {
		return nil
	}

	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin message search backfill: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, seq := range pending {
		message, err := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE seq = ?`, seq))
		if err != nil {
			return fmt.Errorf("store: read message for search backfill: %w", err)
		}
		if err := upsertMessageSearch(ctx, tx, message); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit message search backfill: %w", err)
	}
	return nil
}
