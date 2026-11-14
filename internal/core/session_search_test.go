package core_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/store"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// searchSession stores a session with one run acting for role, the user's
// message and the given later messages.
func searchSession(t *testing.T, db *store.SQLiteStore, id string, role core.Role, hidden bool, later ...transcript.Message) core.Run {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	session := core.Session{ID: id, Title: "title of " + id, Kind: core.SessionKindAssistant, Hidden: hidden, WorkingDir: "/work/" + id, PermissionMode: core.PermissionModeDefault, Status: core.SessionStatusActive, CreatedAt: at, UpdatedAt: at}
	if hidden {
		session.ParentSessionID = "parent"
	}
	if err := db.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	run := core.Run{ID: "run_" + id, SessionID: id, UserMessageID: "msg_" + id, Role: role, Status: core.RunStatusRunning, StartedAt: at, UpdatedAt: at}
	user := transcript.Message{ID: run.UserMessageID, SessionID: id, RunID: run.ID, Role: transcript.MessageRoleUser, Content: "question in " + id, CreatedAt: at, UpdatedAt: at}
	if err := db.AcceptMessage(ctx, user, run); err != nil {
		t.Fatal(err)
	}
	for _, message := range later {
		message.SessionID, message.RunID, message.CreatedAt, message.UpdatedAt = id, run.ID, at, at
		if _, err := db.AppendMessage(ctx, message); err != nil {
			t.Fatal(err)
		}
	}
	return run
}

// laterRun stores another run of earlier's session, acting for the same role.
func laterRun(t *testing.T, db *store.SQLiteStore, earlier core.Run) core.Run {
	t.Helper()
	run := earlier
	run.ID, run.UserMessageID = earlier.ID+"_later", earlier.UserMessageID+"_later"
	user := transcript.Message{ID: run.UserMessageID, SessionID: run.SessionID, RunID: run.ID, Role: transcript.MessageRoleUser, Content: "what did we say?", CreatedAt: run.StartedAt, UpdatedAt: run.StartedAt}
	if err := db.AcceptMessage(context.Background(), user, run); err != nil {
		t.Fatal(err)
	}
	return run
}

func sessionSearch(t *testing.T, app *core.Core, run core.Run, args string) tools.Result {
	t.Helper()
	result, err := core.NewSessionSearchTool(app).Execute(context.Background(), tools.Call{SessionID: run.SessionID, RunID: run.ID, Args: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSessionSearchFindsWhatWasSaidInEarlierSessions(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	searchSession(t, db, "earlier", core.RoleOwner, false,
		transcript.Message{ID: "msg_reply", Role: transcript.MessageRoleAssistant, Content: "We chose the zebra migration plan because it keeps rollbacks cheap."},
		transcript.Message{ID: "msg_tool", Role: transcript.MessageRoleTool, Content: "zebra in a tool result"},
		transcript.Message{ID: "msg_note", Role: transcript.MessageRoleUser, Origin: transcript.OriginEngineModel, Content: "zebra in an engine note"},
	)
	searchSession(t, db, "child", core.RoleOwner, true, transcript.Message{ID: "msg_in_child", Role: transcript.MessageRoleAssistant, Content: "zebra in a subagent"})
	current := searchSession(t, db, "current", core.RoleOwner, false)

	found := sessionSearch(t, app, current, `{"query":"zebra"}`)
	if found.IsError() || !strings.Contains(found.Content, "msg_reply") || !strings.Contains(found.Content, `"title of earlier"`) {
		t.Fatalf("search = %+v", found)
	}
	for _, noise := range []string{"msg_tool", "msg_note", "msg_in_child"} {
		if strings.Contains(found.Content, noise) {
			t.Fatalf("search shows %s:\n%s", noise, found.Content)
		}
	}
	for args, want := range map[string]bool{
		`{"query":"zebra","since":"2026-11-03"}`:           false,
		`{"query":"zebra","until":"2026-11-02"}`:           true,
		`{"query":"zebra","working_dir":"/work/current"}`:  false,
		`{"query":"zebra","working_dir":"/work/earlier/"}`: true,
		`{"query":"zeb*"}`:                                 true,
	} {
		if got := strings.Contains(sessionSearch(t, app, current, args).Content, "msg_reply"); got != want {
			t.Fatalf("%s finds the reply: %v, want %v", args, got, want)
		}
	}

	if some := sessionSearch(t, app, current, `{"query":"zebra unicorn"}`); !strings.Contains(some.Content, "No message holds every word") || !strings.Contains(some.Content, "msg_reply") {
		t.Fatalf("search with a word nobody said = %q", some.Content)
	}
	if own := sessionSearch(t, app, current, `{"query":"question"}`); !strings.Contains(own.Content, "msg_earlier") || strings.Contains(own.Content, "msg_current") {
		t.Fatalf("search shows the run's own message or misses an earlier one:\n%s", own.Content)
	}

	around := sessionSearch(t, app, current, `{"message_id":"msg_reply"}`)
	if around.IsError() || !strings.Contains(around.Content, "question in earlier") || !strings.Contains(around.Content, "keeps rollbacks cheap") || strings.Contains(around.Content, "tool result") {
		t.Fatalf("around = %+v", around)
	}
}

func TestSessionSearchOfAMemberOrGuestRunStaysInItsSession(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	searchSession(t, db, "owners", core.RoleOwner, false, transcript.Message{ID: "msg_secret", Role: transcript.MessageRoleAssistant, Content: "The owner's zebra plan."})
	for _, role := range []core.Role{core.RoleMember, core.RoleGuest} {
		run := laterRun(t, db, searchSession(t, db, "chat_"+string(role), role, false, transcript.Message{ID: "msg_own_" + string(role), Role: transcript.MessageRoleAssistant, Content: "A zebra of this chat."}))

		found := sessionSearch(t, app, run, `{"query":"zebra"}`)
		if !strings.Contains(found.Content, "msg_own_"+string(role)) || strings.Contains(found.Content, "msg_secret") {
			t.Fatalf("%s search = %q", role, found.Content)
		}
		if other := sessionSearch(t, app, run, `{"query":"zebra","session_id":"owners"}`); !other.IsError() {
			t.Fatalf("%s searched the owner's session: %q", role, other.Content)
		}
		if read := sessionSearch(t, app, run, `{"message_id":"msg_secret"}`); !read.IsError() || strings.Contains(read.Content, "zebra plan") {
			t.Fatalf("%s read the owner's session: %q", role, read.Content)
		}
	}
}
