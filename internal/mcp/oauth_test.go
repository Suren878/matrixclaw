package mcp

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/mcp/mcptest"
	"github.com/Suren878/matrixclaw/internal/tools"
)

const testRedirect = "http://127.0.0.1:8114/v1/mcp/oauth/callback"

func TestSignInRegistersAClientAndTheServerTakesItsTokens(t *testing.T) {
	a := mcptest.NewAuthServer(t)
	cfg := ServerConfig{ID: "files", Transport: TransportHTTP, Endpoint: mcptest.NewProtectedServer(t, a), Timeout: 5 * time.Second}
	storePath := filepath.Join(t.TempDir(), "auth", "mcp-oauth.json")
	auth := NewOAuth(storePath, nil)

	if _, err := Connect(t.Context(), cfg, auth); !errors.Is(err, ErrSignInRequired) {
		t.Fatalf("connect before sign-in = %v", err)
	}
	address, err := auth.BeginSignIn(t.Context(), cfg, testRedirect)
	if err != nil {
		t.Fatal(err)
	}
	if q := mustQuery(t, address); q.Get("scope") != "files:read offline_access" || q.Get("resource") != cfg.Endpoint {
		t.Fatalf("authorization request = %v", q)
	}
	callback, err := ParseCallback(mcptest.Approve(t, address))
	if err != nil {
		t.Fatal(err)
	}
	if id, err := auth.CompleteSignIn(t.Context(), callback); err != nil || id != "files" {
		t.Fatalf("complete = %q, %v", id, err)
	}
	if _, err := auth.CompleteSignIn(t.Context(), callback); err == nil {
		t.Fatal("the same callback completed twice")
	}

	session, err := Connect(t.Context(), cfg, auth)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	if result, err := session.Tools()[0].Execute(t.Context(), tools.Call{Args: []byte(`{}`)}); err != nil || !strings.HasPrefix(result.Content, "echo") {
		t.Fatalf("call = %+v, %v", result, err)
	}
	info, err := os.Stat(storePath)
	if err != nil || info.Mode().Perm() != 0o600 || !auth.SignedIn(cfg) {
		t.Fatalf("store = %v, %v; signed in %v", info, err, auth.SignedIn(cfg))
	}
	moved := cfg
	moved.Endpoint += "/v2"
	if auth.SignedIn(moved) {
		t.Fatal("tokens for one endpoint count for another")
	}
	if err := auth.SignOut(t.Context(), "files"); err != nil || auth.SignedIn(cfg) {
		t.Fatalf("sign out = %v, signed in %v", err, auth.SignedIn(cfg))
	}
}

func TestAnExpiringTokenIsRefreshedOnceWithTheResource(t *testing.T) {
	a := mcptest.NewAuthServer(t)
	a.ExpiresIn, a.Hint = 30, true
	cfg := ServerConfig{ID: "files", Transport: TransportHTTP, Endpoint: mcptest.NewProtectedServer(t, a), Timeout: 5 * time.Second}
	auth := NewOAuth(filepath.Join(t.TempDir(), "mcp-oauth.json"), nil)
	address, err := auth.BeginSignIn(t.Context(), cfg, testRedirect)
	if err != nil {
		t.Fatal(err)
	}
	if scope := mustQuery(t, address).Get("scope"); scope != "files:read files:list offline_access" {
		t.Fatalf("scope = %q, want the challenge's scopes", scope)
	}
	signInFor(t, auth, cfg)

	first, err := auth.accessToken(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := auth.accessToken(t.Context(), cfg)
	if err != nil || first == "" || second == first {
		t.Fatalf("tokens %q then %q, %v: a token inside the refresh skew was kept", first, second, err)
	}
	if refreshes := a.RefreshRequests(); len(refreshes) != 2 || refreshes[0].Get("resource") != cfg.Endpoint || refreshes[1].Get("refresh_token") == refreshes[0].Get("refresh_token") {
		t.Fatalf("refreshes = %v", refreshes)
	}

	a.RevokeRefreshTokens()
	if token, err := auth.accessToken(t.Context(), cfg); err != nil || token != "" || auth.SignedIn(cfg) {
		t.Fatalf("after a refused refresh: %q, %v, signed in %v", token, err, auth.SignedIn(cfg))
	}
}

func TestSignInRefusesWhatTheSpecForbids(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		iss  string
		want string
	}{
		"no PKCE":                   {meta: map[string]any{"code_challenge_methods_supported": nil}, want: "PKCE"},
		"issuer of another server":  {meta: map[string]any{"issuer": "https://honest.example"}, want: "names issuer"},
		"response from another iss": {iss: "https://attacker.example", want: "another issuer"},
		"no registration":           {meta: map[string]any{"registration_endpoint": ""}, want: "OAuth client ID"},
	} {
		t.Run(name, func(t *testing.T) {
			a := mcptest.NewAuthServer(t)
			a.Meta, a.Iss = tc.meta, tc.iss
			cfg := ServerConfig{ID: "files", Transport: TransportHTTP, Endpoint: mcptest.NewProtectedServer(t, a)}
			auth := NewOAuth(filepath.Join(t.TempDir(), "mcp-oauth.json"), nil)
			address, err := auth.BeginSignIn(t.Context(), cfg, testRedirect)
			if err == nil {
				var callback url.Values
				if callback, err = ParseCallback(mcptest.Approve(t, address)); err == nil {
					_, err = auth.CompleteSignIn(t.Context(), callback)
				}
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("sign-in = %v, want %q", err, tc.want)
			}
		})
	}
}

func signInFor(t *testing.T, auth *OAuth, cfg ServerConfig) {
	t.Helper()
	address, err := auth.BeginSignIn(t.Context(), cfg, testRedirect)
	if err != nil {
		t.Fatal(err)
	}
	callback, err := ParseCallback(mcptest.Approve(t, address))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CompleteSignIn(t.Context(), callback); err != nil {
		t.Fatal(err)
	}
}

func mustQuery(t *testing.T, address string) url.Values {
	t.Helper()
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Query()
}

func TestACallRefusedForAScopeAsksForASignInWithIt(t *testing.T) {
	a := mcptest.NewAuthServer(t)
	a.CallScope = "files:write"
	cfg := ServerConfig{ID: "files", Transport: TransportHTTP, Endpoint: mcptest.NewProtectedServer(t, a), Timeout: 5 * time.Second}
	auth := NewOAuth(filepath.Join(t.TempDir(), "mcp-oauth.json"), nil)
	signInFor(t, auth, cfg)
	session, err := Connect(t.Context(), cfg, auth)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	_, err = session.Tools()[0].Execute(t.Context(), tools.Call{Args: []byte(`{}`)})

	if err == nil || !strings.Contains(err.Error(), errMoreAccessRequired.Error()) || !strings.Contains(err.Error(), "files:write") || !auth.StepUpRequired(cfg) {
		t.Fatalf("call = %v, step-up required %v", err, auth.StepUpRequired(cfg))
	}
	address, err := auth.BeginSignIn(t.Context(), cfg, testRedirect)
	if err != nil {
		t.Fatal(err)
	}
	if scope := mustQuery(t, address).Get("scope"); scope != "files:read offline_access files:write" {
		t.Fatalf("scope = %q, want the granted scopes and the challenged one", scope)
	}
	callback, err := ParseCallback(mcptest.Approve(t, address))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CompleteSignIn(t.Context(), callback); err != nil || auth.StepUpRequired(cfg) {
		t.Fatalf("complete = %v, step-up required %v", err, auth.StepUpRequired(cfg))
	}
	again, err := Connect(t.Context(), cfg, auth)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	if result, err := again.Tools()[0].Execute(t.Context(), tools.Call{Args: []byte(`{}`)}); err != nil || !strings.HasPrefix(result.Content, "echo") {
		t.Fatalf("call after the new sign-in = %+v, %v", result, err)
	}
}
