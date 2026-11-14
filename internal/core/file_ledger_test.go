package core_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/tools"
)

func TestAFileReadBeforeARestartCanBeEditedAfterIt(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_ledger", dir, core.PermissionModeFullAuto, "")
	if got := resultText(executeTool(t, app, session.ID, "read", `{"file_path":"notes.txt"}`)); !strings.Contains(got, "public notes") {
		t.Fatalf("read = %q", got)
	}

	restarted := core.New(core.Config{Store: db})
	restarted.SetTools(tools.NewRegistry(tools.CoreExecutors(db)...))
	edit := `{"file_path":"notes.txt","old_string":"public notes","new_string":"shared notes"}`
	executeTool(t, restarted, session.ID, "edit", edit)
	if data, err := os.ReadFile(filepath.Join(dir, "notes.txt")); err != nil || string(data) != "shared notes" {
		t.Fatalf("after the edit following the restart the file holds %q (%v)", data, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("changed outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resultText(executeTool(t, restarted, session.ID, "edit", `{"file_path":"notes.txt","old_string":"changed outside","new_string":"x"}`)); !strings.Contains(got, "changed after you last read it") {
		t.Fatalf("edit of a file changed outside = %q", got)
	}

	if err := restarted.DeleteSession(context.Background(), session.ID); err != nil {
		t.Fatal(err)
	}
	if _, seen, err := db.FileState(context.Background(), session.ID, filepath.Join(dir, "notes.txt")); err != nil || seen {
		t.Fatalf("file state after the session was deleted: seen %v, %v", seen, err)
	}
}
