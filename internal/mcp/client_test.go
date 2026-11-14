package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/mcp/mcptest"
	"github.com/Suren878/matrixclaw/internal/tools"
)

func TestBrowserToolsAskUnlessTheyOnlyReadThePage(t *testing.T) {
	server := ServerConfig{ID: "browser", ToolPrefix: "browser"}
	for name, wantAsk := range map[string]bool{
		"browser_snapshot":         false,
		"browser_console_messages": false,
		"browser_navigate":         true,
		"browser_evaluate":         true,
		"browser_file_upload":      true,
		"browser_click":            true,
	} {
		executor := newRemoteToolExecutor(server, &Session{}, &sdk.Tool{Name: name})
		if spec := executor.Spec(); spec.Mutates() != wantAsk || spec.Asks != wantAsk {
			t.Errorf("%s: mutates=%v asks=%v, want %v", name, spec.Mutates(), spec.Asks, wantAsk)
		}
	}
	readOnly := newRemoteToolExecutor(ServerConfig{ID: "docs", ReadOnly: true}, &Session{}, &sdk.Tool{Name: "search"})
	if spec := readOnly.Spec(); spec.Asks || spec.Mutates() {
		t.Errorf("read-only server tool: %+v", spec)
	}
	preview, err := newRemoteToolExecutor(server, &Session{}, &sdk.Tool{Name: "browser_click"}).(tools.Previewer).Preview(context.Background(), tools.Call{Args: []byte(`{"ref":"e1"}`)})
	if err != nil || preview.Description != "Call remote MCP tool browser_click on browser" {
		t.Errorf("preview = %+v, %v", preview, err)
	}
}

func TestHTTPServerGetsItsHeadersAndBearerToken(t *testing.T) {
	server := mcptest.NewServer(t, nil, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("X-Team") != "core" {
			http.Error(w, "no team", http.StatusForbidden)
			return false
		}
		return mcptest.BearerGuard("s3cret")(w, r)
	})
	cfg := ServerConfig{ID: "docs", Transport: TransportHTTP, Endpoint: server.URL, Timeout: 5 * time.Second}

	if _, err := Connect(t.Context(), cfg, nil); err == nil {
		t.Fatal("connected without credentials")
	}
	t.Setenv("DOCS_TOKEN", "")
	cfg.Headers, cfg.BearerTokenEnv = map[string]string{"X-Team": "core"}, "DOCS_TOKEN"
	if _, err := Connect(t.Context(), cfg, nil); err == nil || !strings.Contains(err.Error(), "DOCS_TOKEN is not set") {
		t.Fatalf("connect with an unset variable = %v", err)
	}
	t.Setenv("DOCS_TOKEN", "wrong")
	if _, err := Connect(t.Context(), cfg, nil); err == nil || !strings.Contains(err.Error(), "refused its Authorization") || errors.Is(err, ErrSignInRequired) {
		t.Fatalf("connect with a wrong token = %v", err)
	}
	t.Setenv("DOCS_TOKEN", "s3cret")
	session, err := Connect(t.Context(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	result, err := session.Tools()[0].Execute(t.Context(), tools.Call{Args: []byte(`{"q":1}`)})
	if err != nil || result.Content != `echo {"q":1}` {
		t.Fatalf("call = %+v, %v", result, err)
	}
}
