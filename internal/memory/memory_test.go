package memory_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/memory"
	"github.com/Suren878/matrixclaw/internal/store"
)

func newService(t *testing.T) (*memory.Service, *store.SQLiteStore) {
	t.Helper()
	db, err := store.NewSQLite(filepath.Join(t.TempDir(), "matrixclaw.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return memory.New(db, nil), db
}

func TestAnUnknownScopeIsRefused(t *testing.T) {
	ctx := context.Background()
	service, _ := newService(t)
	kept, err := service.Create(ctx, memory.Entry{Content: "likes tea"})
	if err != nil || kept.Scope != memory.ScopeGlobal {
		t.Fatalf("entry without scope = %+v, %v", kept, err)
	}

	if _, err := service.Create(ctx, memory.Entry{Scope: "projcet", Content: "uses make"}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Fatalf("create with a typo = %v", err)
	}
	if _, err := service.Update(ctx, memory.Entry{ID: kept.ID, Scope: "usr"}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Fatalf("update with a typo = %v", err)
	}
	if _, err := service.List(ctx, memory.Filter{Scope: "globl"}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Fatalf("list with a typo = %v", err)
	}
	if entries, err := service.List(ctx, memory.Filter{Scope: "USER"}); err != nil || len(entries) != 0 {
		t.Fatalf("user entries = %+v, %v", entries, err)
	}
}

type brokenStore struct{ memory.Store }

func (brokenStore) ListMemories(context.Context, memory.Filter) ([]memory.Entry, error) {
	return nil, errors.New("disk gone")
}

func TestTheIndexReportsAnUnreadableStore(t *testing.T) {
	_, db := newService(t)
	if _, err := memory.New(brokenStore{db}, nil).Index(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "disk gone") {
		t.Fatalf("Index error = %v", err)
	}
}

// clockedService is a memory service whose clock moves a minute per call.
func clockedService(t *testing.T) *memory.Service {
	t.Helper()
	db, err := store.NewSQLite(filepath.Join(t.TempDir(), "matrixclaw.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	return memory.New(db, func() time.Time {
		now = now.Add(time.Minute)
		return now
	})
}

func TestTheIndexKeepsTheProjectAndRecentlyUsedEntriesWhenFull(t *testing.T) {
	ctx := context.Background()
	service := clockedService(t)
	project := t.TempDir()
	add := func(entry memory.Entry) memory.Entry {
		t.Helper()
		kept, err := service.Create(ctx, entry)
		if err != nil {
			t.Fatal(err)
		}
		return kept
	}
	stale := add(memory.Entry{Scope: memory.ScopeUser, Description: "the oldest user note", Content: "x"})
	for i := range 200 {
		add(memory.Entry{Scope: memory.ScopeGlobal, Description: fmt.Sprintf("filler note %03d %s", i, strings.Repeat("words ", 15)), Content: "y"})
	}
	pinned := add(memory.Entry{Scope: memory.ScopeProject, WorkingDir: project, Description: "how this project runs its tests", Content: "make test"})
	add(memory.Entry{Scope: memory.ScopeProject, WorkingDir: t.TempDir(), Description: "another project's note", Content: "z"})

	index, err := service.Index(ctx, filepath.Join(project, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Text) > memory.IndexBytes || !strings.Contains(index.Text, "more entries are not listed") {
		t.Fatalf("index of %d bytes:\n%s", len(index.Text), index.Text)
	}
	if !strings.Contains(index.Text, pinned.ID+" [project] how this project runs its tests") || strings.Contains(index.Text, "another project") {
		t.Fatalf("index lacks the project entry or shows another project's:\n%s", index.Text)
	}
	if strings.Contains(index.Text, stale.ID) {
		t.Fatalf("the least recently used entry is listed:\n%s", index.Text)
	}

	if _, err := service.Read(ctx, stale.ID); err != nil {
		t.Fatal(err)
	}
	again, err := service.Index(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(again.Text, stale.ID) {
		t.Fatalf("an entry read just now is not listed:\n%s", again.Text)
	}
}

func TestTheIndexTextDoesNotDependOnTheOrderOfUse(t *testing.T) {
	ctx := context.Background()
	service := clockedService(t)
	var ids []string
	for _, content := range []string{"prefers tabs", "uses Go 1.26", "deploys on Fridays"} {
		entry, err := service.Create(ctx, memory.Entry{Content: content})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, entry.ID)
	}
	before, err := service.Index(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Read(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	after, err := service.Index(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if before.Text != after.Text || !strings.Contains(before.Text, "prefers tabs") {
		t.Fatalf("index changed after a read:\n%s\n---\n%s", before.Text, after.Text)
	}
}

func TestSearchFindsApprovedEntriesByTheirWords(t *testing.T) {
	ctx := context.Background()
	service := clockedService(t)
	kept, err := service.Create(ctx, memory.Entry{Key: "deploy", Description: "how releases go out", Content: "Tag the release, then run scripts/build_release.sh."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, memory.Entry{Content: "Release notes go in CHANGELOG.md.", Pending: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, memory.Entry{Content: "Prefers tea."}); err != nil {
		t.Fatal(err)
	}

	found, err := service.List(ctx, memory.Filter{Query: "releases build"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != kept.ID {
		t.Fatalf("search found %+v", found)
	}
}

func TestChangesNameEntriesAddedAndListedEntriesRemoved(t *testing.T) {
	ctx := context.Background()
	service := clockedService(t)
	gone, err := service.Create(ctx, memory.Entry{Content: "prefers tabs"})
	if err != nil {
		t.Fatal(err)
	}
	index, err := service.Index(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if note, err := service.Changes(ctx, "", index); err != nil || note != "" {
		t.Fatalf("changes before any change = %q, %v", note, err)
	}

	if _, err := service.Create(ctx, memory.Entry{Content: "uses Go 1.26"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	note, err := service.Changes(ctx, "", index)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "uses Go 1.26") || !strings.Contains(note, "Removed: "+gone.ID) {
		t.Fatalf("changes = %q", note)
	}
}
