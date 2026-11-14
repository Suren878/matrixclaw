package tools

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/zeebo/xxh3"
)

// FileState is the version of a file a session saw: its size and xxh3 hash,
// and when the session saw it.
type FileState struct {
	Size   int64
	Hash   uint64
	SeenAt time.Time
}

// FileStates keeps, per session, the version of each file (a real path) the
// session last read or wrote; the daemon keeps them in its store, so they
// outlive a restart and go with their session.
type FileStates interface {
	SaveFileState(ctx context.Context, sessionID string, path string, state FileState) error
	FileState(ctx context.Context, sessionID string, path string) (FileState, bool, error)
}

// fileLedger lets the file-changing tools refuse an existing file the session
// has not seen or that changed since. Without states, or for calls without a
// session (none in runs), nothing is checked.
type fileLedger struct {
	states FileStates
}

func stateOf(content []byte) FileState {
	return FileState{Size: int64(len(content)), Hash: xxh3.Hash(content), SeenAt: time.Now()}
}

// saw records that session has seen the file at path as state; a record that
// fails is logged, and the next change of the file asks for a read first.
func (l *fileLedger) saw(ctx context.Context, session string, path string, state FileState) {
	if l.states == nil || session == "" {
		return
	}
	if err := l.states.SaveFileState(ctx, session, path, state); err != nil {
		log.Printf("tools: record that session %s saw %s: %v", session, path, err)
	}
}

// check reports why session may not change the existing file at path, whose
// content is now content; nil when it saw exactly this content.
func (l *fileLedger) check(ctx context.Context, session string, path string, content []byte) error {
	if l.states == nil || session == "" {
		return nil
	}
	seen, ok, err := l.states.FileState(ctx, session, path)
	switch {
	case err != nil:
		return fmt.Errorf("cannot tell whether %s was read in this session: %w", path, err)
	case !ok:
		return fmt.Errorf("%s has not been read in this session; read it before changing it", path)
	case seen.Size != int64(len(content)) || seen.Hash != xxh3.Hash(content):
		return fmt.Errorf("%s changed after you last read it at %s (edited by the user, a formatter or another agent); read it again before changing it", path, seen.SeenAt.Local().Format(time.TimeOnly))
	}
	return nil
}
