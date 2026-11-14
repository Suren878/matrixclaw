package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Suren878/matrixclaw/internal/tools"
)

func (s *SQLiteStore) SaveFileState(ctx context.Context, sessionID string, path string, state tools.FileState) error {
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO session_files(session_id, path, size, hash, seen_at) VALUES(?, ?, ?, ?, ?)
ON CONFLICT(session_id, path) DO UPDATE SET size = excluded.size, hash = excluded.hash, seen_at = excluded.seen_at`,
		sessionID, path, state.Size, int64(state.Hash), formatTime(state.SeenAt)); err != nil {
		return fmt.Errorf("store: save file state: %w", err)
	}
	return nil
}

func (s *SQLiteStore) FileState(ctx context.Context, sessionID string, path string) (tools.FileState, bool, error) {
	var state tools.FileState
	var hash int64
	var seenAt string
	err := s.db.QueryRowContext(ctx, `SELECT size, hash, seen_at FROM session_files WHERE session_id = ? AND path = ?`, sessionID, path).Scan(&state.Size, &hash, &seenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return tools.FileState{}, false, nil
	}
	if err != nil {
		return tools.FileState{}, false, fmt.Errorf("store: get file state: %w", err)
	}
	state.Hash, state.SeenAt = uint64(hash), mustParseTime(seenAt)
	return state, true, nil
}
