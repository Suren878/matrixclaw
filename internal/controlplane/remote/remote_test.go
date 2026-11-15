package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/api"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/store"
)

const token = "secret-token"

// newDaemon serves the daemon API with commands over a store holding session
// s1, bound to the web client "browser-1".
func newDaemon(t *testing.T) (http.Handler, *core.Core) {
	t.Helper()
	st, err := store.NewSQLite(filepath.Join(t.TempDir(), "matrixclaw.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	if err := st.CreateSession(ctx, core.Session{ID: "s1", Title: "s1", Kind: core.SessionKindAssistant, Status: core.SessionStatusActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	app := core.New(core.Config{Store: st})
	if _, err := app.UseBinding(ctx, core.UseBindingInput{Client: "web", ExternalKey: "browser-1", SessionID: "s1"}); err != nil {
		t.Fatal(err)
	}
	return api.New(api.Deps{Core: app, Commands: Handler, APIToken: token}).Handler(), app
}

func call(handler http.Handler, role core.Role, method string, body string) (*httptest.ResponseRecorder, Response) {
	request := httptest.NewRequest(method, "/v1/commands", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	if role != "" {
		request.Header.Set(core.RoleHeader, string(role))
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var response Response
	_ = json.Unmarshal(recorder.Body.Bytes(), &response)
	return recorder, response
}

func TestTheCommandListHoldsWhatAUserMayType(t *testing.T) {
	handler, _ := newDaemon(t)
	got, _ := call(handler, "", http.MethodGet, "")
	var list struct{ Commands []Command }
	if err := json.Unmarshal(got.Body.Bytes(), &list); err != nil || got.Code != http.StatusOK {
		t.Fatalf("status %d %s: %v", got.Code, got.Body.String(), err)
	}
	names := map[string]bool{}
	for _, command := range list.Commands {
		names[command.Command] = true
	}
	if !names["/new"] || !names["/modules"] || names["/approval"] {
		t.Fatalf("commands = %+v", list.Commands)
	}
}

func TestCommandsNeedTheToken(t *testing.T) {
	handler, _ := newDaemon(t)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/commands", strings.NewReader(`{"client":"web","external_key":"browser-1","line":"/sessions"}`)))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", recorder.Code)
	}
}

func TestAPromptIsAnsweredWithItsSubmitCommandForTheBoundSession(t *testing.T) {
	handler, app := newDaemon(t)
	got, response := call(handler, "", http.MethodPost, `{"client":"web","external_key":"browser-1","line":"/session rename s1"}`)
	if got.Code != http.StatusOK || response.Screen == nil || response.Screen.Kind != "prompt" {
		t.Fatalf("rename: status %d %s", got.Code, got.Body.String())
	}
	answer, _ := json.Marshal(Request{Client: "web", ExternalKey: "browser-1", Submit: response.Screen.Prompt.Submit, Answer: "From the browser"})
	got, response = call(handler, "", http.MethodPost, string(answer))
	if got.Code != http.StatusOK || !response.ReloadSnapshot {
		t.Fatalf("answer: status %d %s", got.Code, got.Body.String())
	}
	session, err := app.GetSession(context.Background(), "s1")
	if err != nil || session.Title != "From the browser" {
		t.Fatalf("session = %+v, %v", session, err)
	}
}

func TestACommandsRequestsMeetTheirRoutesPolicyAsTheCaller(t *testing.T) {
	handler, app := newDaemon(t)
	if _, err := app.UpdateSessionPermissionMode(context.Background(), core.UpdateSessionPermissionModeInput{SessionID: "s1", PermissionMode: core.PermissionModeFullAuto}); err != nil {
		t.Fatal(err)
	}
	clear := `{"client":"web","external_key":"browser-1","line":"/todo clear confirm"}`
	if got, _ := call(handler, core.RoleMember, http.MethodPost, clear); got.Code != http.StatusForbidden {
		t.Fatalf("member in a full_auto session: status %d %s, want 403", got.Code, got.Body.String())
	}
	if got, response := call(handler, core.RoleOwner, http.MethodPost, clear); got.Code != http.StatusOK || response.Screen == nil {
		t.Fatalf("owner: status %d %s", got.Code, got.Body.String())
	}
}

func TestABadCommandRequestIsRefused(t *testing.T) {
	handler, _ := newDaemon(t)
	for _, body := range []string{
		`{"external_key":"browser-1","line":"/sessions"}`,
		`{"client":"web","external_key":"browser-1"}`,
		`{"client":"web","external_key":"browser-1","line":"/sessions","submit":"/session rename s1"}`,
		`{"client":"web","line":"/sessions","extra":1}`,
	} {
		if got, _ := call(handler, "", http.MethodPost, body); got.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, got.Code)
		}
	}
}
