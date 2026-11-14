package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	mcpbridge "github.com/Suren878/matrixclaw/internal/mcp"
	"github.com/Suren878/matrixclaw/internal/mcp/mcptest"
	mcpmodule "github.com/Suren878/matrixclaw/internal/modules/mcp"
	"github.com/Suren878/matrixclaw/internal/setup"
)

func TestTheOAuthCallbackSignsInWithoutTheAPIToken(t *testing.T) {
	auth := mcptest.NewAuthServer(t)
	store := setup.NewFileStore(filepath.Join(t.TempDir(), "setup.json"))
	if err := store.Save(setup.Config{Version: setup.CurrentVersion, Daemon: setup.DaemonConfig{HTTPAddr: "127.0.0.1:8114"}, Modules: setup.ModulesConfig{MCP: setup.MCPConfig{Enabled: true, Servers: []setup.MCPServerConfig{
		{ID: "files", Enabled: true, Transport: "http", Endpoint: mcptest.NewProtectedServer(t, auth), TimeoutSeconds: 5},
	}}}}); err != nil {
		t.Fatal(err)
	}
	service := setup.NewService(store)
	module := mcpmodule.New(nil, mcpbridge.NewOAuth(filepath.Join(t.TempDir(), "mcp-oauth.json"), nil))
	t.Cleanup(func() { _ = module.Close() })
	reload := func(ctx context.Context) error {
		cfg, err := service.Load()
		if err != nil {
			return err
		}
		return module.Apply(ctx, cfg)
	}
	handler := New(Deps{Setup: service, Reload: reload, Modules: Modules{MCP: module}, APIToken: "api-token"}).Handler()

	start := httptest.NewRequest(http.MethodPost, "/v1/modules/mcp/files/sign-in", nil)
	start.Header.Set("Authorization", "Bearer api-token")
	started := httptest.NewRecorder()
	handler.ServeHTTP(started, start)
	var response setup.MCPSignInResponse
	if err := json.Unmarshal(started.Body.Bytes(), &response); err != nil || started.Code != http.StatusOK || response.RedirectURL != "http://127.0.0.1:8114/v1/mcp/oauth/callback" {
		t.Fatalf("start: %d %s", started.Code, started.Body.String())
	}

	landed, err := url.Parse(mcptest.Approve(t, response.URL))
	if err != nil {
		t.Fatal(err)
	}
	callback := httptest.NewRecorder()
	handler.ServeHTTP(callback, httptest.NewRequest(http.MethodGet, landed.RequestURI(), nil))
	if callback.Code != http.StatusOK || !strings.Contains(callback.Body.String(), "Signed in to files") {
		t.Fatalf("callback: %d %s", callback.Code, callback.Body.String())
	}
	if len(module.Tools()) != 1 {
		t.Fatalf("tools after the callback = %d", len(module.Tools()))
	}
	replay := httptest.NewRecorder()
	handler.ServeHTTP(replay, httptest.NewRequest(http.MethodGet, landed.RequestURI(), nil))
	if replay.Code != http.StatusBadRequest {
		t.Fatalf("replayed callback: %d", replay.Code)
	}
}
