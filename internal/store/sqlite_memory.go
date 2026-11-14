package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/memory"
)

const memoryColumns = `id, scope, key, description, content, working_dir, pending, created_at, updated_at, used_at`

const memoryColumnsOfM = `m.id, m.scope, m.key, m.description, m.content, m.working_dir, m.pending, m.created_at, m.updated_at, m.used_at`

func (s *SQLiteStore) CreateMemory(ctx context.Context, entry memory.Entry) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO memories(`+memoryColumns+`)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID,
		string(entry.Scope),
		entry.Key,
		entry.Description,
		entry.Content,
		entry.WorkingDir,
		boolInt(entry.Pending),
		formatTime(entry.CreatedAt),
		formatTime(entry.UpdatedAt),
		usedAt(entry.UsedAt),
	)
	if err != nil {
		return fmt.Errorf("store: create memory: %w", err)
	}
	return nil
}

func (s *SQLiteStore) UpdateMemory(ctx context.Context, entry memory.Entry) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE memories
SET scope = ?, key = ?, description = ?, content = ?, working_dir = ?, pending = ?, updated_at = ?
WHERE id = ?`,
		string(entry.Scope),
		entry.Key,
		entry.Description,
		entry.Content,
		entry.WorkingDir,
		boolInt(entry.Pending),
		formatTime(entry.UpdatedAt),
		entry.ID,
	)
	if err != nil {
		return fmt.Errorf("store: update memory: %w", err)
	}
	return requireRow(result, "update memory")
}

func (s *SQLiteStore) TouchMemory(ctx context.Context, id string, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE memories SET used_at = ? WHERE id = ?`, formatTime(at), id)
	if err != nil {
		return fmt.Errorf("store: touch memory: %w", err)
	}
	return requireRow(result, "touch memory")
}

func (s *SQLiteStore) DeleteMemory(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM memories WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete memory: %w", err)
	}
	return requireRow(result, "delete memory")
}

func (s *SQLiteStore) GetMemory(ctx context.Context, id string) (memory.Entry, error) {
	entry, err := scanMemory(s.db.QueryRowContext(ctx, `SELECT `+memoryColumns+` FROM memories WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return memory.Entry{}, core.ErrNotFound
		}
		return memory.Entry{}, fmt.Errorf("store: get memory: %w", err)
	}
	return entry, nil
}

func (s *SQLiteStore) ListMemories(ctx context.Context, filter memory.Filter) ([]memory.Entry, error) {
	query := `SELECT ` + memoryColumnsOfM + ` FROM memories m`
	var args []any
	var clauses []string
	order := "m.updated_at DESC, m.created_at DESC"
	if filter.Query != "" {
		match := memoryFTSQuery(filter.Query)
		if match == "" {
			return nil, fmt.Errorf("%w: the search query has no words", core.ErrInvalidInput)
		}
		query += ` JOIN memory_fts f ON f.id = m.id`
		clauses = append(clauses, "memory_fts MATCH ?")
		args = append(args, match)
		order = "bm25(memory_fts)"
	}
	clauses = append(clauses, "m.pending = ?")
	args = append(args, boolInt(filter.Pending))
	if filter.Scope != "" {
		clauses = append(clauses, "m.scope = ?")
		args = append(args, string(filter.Scope))
	}
	if filter.WorkingDir != "" {
		// A project entry of the directory or of one above it.
		clauses = append(clauses, "(m.working_dir = '' OR m.working_dir = ? OR substr(?, 1, length(m.working_dir) + 1) = m.working_dir || '/')")
		args = append(args, filter.WorkingDir, filter.WorkingDir)
	}
	query += " WHERE " + strings.Join(clauses, " AND ") + " ORDER BY " + order
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}
	return queryAll(ctx, s.db, "memories", scanMemory, query, args...)
}

// memoryFTSQuery matches entries holding any of query's words, or a word
// they start.
func memoryFTSQuery(query string) string {
	var terms []string
	for _, field := range strings.Fields(query) {
		if field = strings.ReplaceAll(strings.Trim(field, `"*`), `"`, `""`); field != "" {
			terms = append(terms, `"`+field+`"*`)
		}
	}
	return strings.Join(terms, " OR ")
}

func scanMemory(scanner rowScanner) (memory.Entry, error) {
	var entry memory.Entry
	var scope, createdAt, updatedAt, usedAt string
	var pending int
	if err := scanner.Scan(&entry.ID, &scope, &entry.Key, &entry.Description, &entry.Content, &entry.WorkingDir, &pending, &createdAt, &updatedAt, &usedAt); err != nil {
		return memory.Entry{}, err
	}
	entry.Pending = pending != 0
	entry.Scope = memory.Scope(scope)
	entry.CreatedAt = mustParseTime(createdAt)
	entry.UpdatedAt = mustParseTime(updatedAt)
	entry.UsedAt = mustParseTime(usedAt)
	return entry, nil
}

// usedAt is the stored form of an entry's last use; empty when never used.
func usedAt(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return formatTime(at)
}

// requireRow reports core.ErrNotFound when result changed no row.
func requireRow(result sql.Result, what string) error {
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s rows: %w", what, err)
	}
	if rows == 0 {
		return core.ErrNotFound
	}
	return nil
}
