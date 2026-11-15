// Package mcptest serves MCP servers and an OAuth authorization server over
// httptest for tests.
package mcptest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewServer serves an MCP server with one tool "echo" over streamable
// HTTP; guard answers a request before the server does when it returns false.
func NewServer(t *testing.T, setup func(*sdk.Server), guard func(http.ResponseWriter, *http.Request) bool) *httptest.Server {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "echo", Description: "Echo the text.", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo " + string(req.Params.Arguments)}}}, nil
	})
	if setup != nil {
		setup(server)
	}
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if guard != nil && !guard(w, r) {
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)
	return httpServer
}

// BearerGuard refuses requests without "Authorization: Bearer <token>".
func BearerGuard(token string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.Header().Set("WWW-Authenticate", `Bearer realm="test"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		return true
	}
}

// AuthServer is a minimal OAuth 2.1 authorization server for one MCP
// resource: metadata, dynamic registration, an authorize endpoint that
// approves at once, and a token endpoint checking PKCE and the resource.
type AuthServer struct {
	*httptest.Server
	t        *testing.T
	resource string
	mu       sync.Mutex
	clients  map[string]string // client id -> redirect URI
	codes    map[string]string // code -> code challenge
	scopes   map[string]string // code, then access token -> scope granted
	access   map[string]bool
	refresh  map[string]bool
	issued   int
	// Meta overrides fields of the metadata document.
	Meta      map[string]any
	ExpiresIn int
	// Iss is what the authorize redirect sends as iss; "" sends the issuer.
	Iss       string
	refreshes []url.Values
	// Hint makes the MCP server name its metadata URL in its challenge and
	// serve it only there.
	Hint bool
	// CallScope, when set, is the scope a tool call needs; a token without it
	// is refused with 403 insufficient_scope.
	CallScope string
}

func NewAuthServer(t *testing.T) *AuthServer {
	a := &AuthServer{t: t, clients: map[string]string{}, codes: map[string]string{}, scopes: map[string]string{}, access: map[string]bool{}, refresh: map[string]bool{}, Meta: map[string]any{}, ExpiresIn: 3600}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		doc := map[string]any{
			"issuer":                           a.URL,
			"authorization_endpoint":           a.URL + "/authorize",
			"token_endpoint":                   a.URL + "/token",
			"registration_endpoint":            a.URL + "/register",
			"code_challenge_methods_supported": []string{"S256"},
			"scopes_supported":                 []string{"files:read", "offline_access"},
			"authorization_response_iss_parameter_supported": true,
		}
		for key, value := range a.Meta {
			doc[key] = value
		}
		_ = json.NewEncoder(w).Encode(doc)
	})
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		var meta struct {
			RedirectURIs []string `json:"redirect_uris"`
			AuthMethod   string   `json:"token_endpoint_auth_method"`
			AppType      string   `json:"application_type"`
		}
		if err := json.NewDecoder(r.Body).Decode(&meta); err != nil || len(meta.RedirectURIs) != 1 || meta.AuthMethod != "none" || meta.AppType != "native" {
			http.Error(w, "bad registration", http.StatusBadRequest)
			return
		}
		a.mu.Lock()
		id := fmt.Sprintf("client-%d", len(a.clients)+1)
		a.clients[id] = meta.RedirectURIs[0]
		a.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": id, "redirect_uris": meta.RedirectURIs})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		a.mu.Lock()
		redirect, ok := a.clients[q.Get("client_id")]
		a.mu.Unlock()
		if !ok || redirect != q.Get("redirect_uri") || q.Get("code_challenge_method") != "S256" || q.Get("resource") != a.resource || q.Get("response_type") != "code" {
			http.Error(w, "bad authorization request: "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		code := fmt.Sprintf("code-%d", time.Now().UnixNano())
		a.mu.Lock()
		a.codes[code] = q.Get("code_challenge")
		a.scopes[code] = q.Get("scope")
		a.mu.Unlock()
		back, _ := url.Parse(redirect)
		values := url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {a.URL}}
		if a.Iss != "" {
			values.Set("iss", a.Iss)
		}
		back.RawQuery = values.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form := r.PostForm
		fail := func(code string) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if form.Get("resource") != a.resource {
			fail("invalid_target")
			return
		}
		if _, ok := a.clients[form.Get("client_id")]; !ok {
			fail("invalid_client")
			return
		}
		scope := ""
		switch form.Get("grant_type") {
		case "authorization_code":
			scope = a.scopes[form.Get("code")]
			challenge, ok := a.codes[form.Get("code")]
			delete(a.codes, form.Get("code"))
			digest := sha256.Sum256([]byte(form.Get("code_verifier")))
			if !ok || base64.RawURLEncoding.EncodeToString(digest[:]) != challenge {
				fail("invalid_grant")
				return
			}
		case "refresh_token":
			a.refreshes = append(a.refreshes, form)
			if !a.refresh[form.Get("refresh_token")] {
				fail("invalid_grant")
				return
			}
			delete(a.refresh, form.Get("refresh_token"))
		default:
			fail("unsupported_grant_type")
			return
		}
		a.issued++
		access, refresh := fmt.Sprintf("at-%d", a.issued), fmt.Sprintf("rt-%d", a.issued)
		a.access[access], a.refresh[refresh], a.scopes[access] = true, true, scope
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": a.ExpiresIn, "refresh_token": refresh})
	})
	a.Server = httptest.NewServer(mux)
	t.Cleanup(a.Close)
	return a
}

// RefreshRequests are the refresh grants the token endpoint got.
func (a *AuthServer) RefreshRequests() []url.Values {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]url.Values(nil), a.refreshes...)
}

// RevokeRefreshTokens makes every refresh token issued so far invalid.
func (a *AuthServer) RevokeRefreshTokens() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refresh = map[string]bool{}
}

// valid reports whether token is an access token the server issued.
func (a *AuthServer) valid(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.access[token]
}

// grants reports whether token was issued with scope.
func (a *AuthServer) grants(token, scope string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Contains(strings.Fields(a.scopes[token]), scope)
}

// toolCall reports whether r is a JSON-RPC tools/call, leaving its body to read.
func toolCall(r *http.Request) bool {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	return bytes.Contains(body, []byte(`"method":"tools/call"`))
}

// NewProtectedServer is an MCP server at /mcp taking only a's tokens, with
// its protected resource metadata at the endpoint's well-known path.
func NewProtectedServer(t *testing.T, a *AuthServer) string {
	var endpoint string
	server := NewServer(t, nil, func(w http.ResponseWriter, r *http.Request) bool {
		metadata := "/.well-known/oauth-protected-resource/mcp"
		if a.Hint {
			metadata = "/meta/prm"
		}
		if r.URL.Path == metadata {
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": endpoint, "authorization_servers": []string{a.URL}, "scopes_supported": []string{"files:read"}})
			return false
		}
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !a.valid(token) {
			challenge := `Bearer error="invalid_token", scope="files:read"`
			if a.Hint {
				challenge = `Bearer realm="mcp", resource_metadata="` + strings.TrimSuffix(endpoint, "/mcp") + `/meta/prm", scope="files:read files:list"`
			}
			w.Header().Set("WWW-Authenticate", challenge)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		if a.CallScope != "" && !a.grants(token, a.CallScope) && toolCall(r) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+a.CallScope+`"`)
			http.Error(w, "insufficient scope", http.StatusForbidden)
			return false
		}
		return true
	})
	endpoint = server.URL + "/mcp"
	a.resource = endpoint
	return endpoint
}

// Approve opens the authorization URL as a browser would and returns the
// address it is sent back to.
func Approve(t *testing.T, address string) string {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize: status %d", res.StatusCode)
	}
	return res.Header.Get("Location")
}

// AddDocs gives server a resource docs://readme, a template docs://{page}
// and a prompt "review" taking a required "topic".
func AddDocs(server *sdk.Server) {
	server.AddResource(&sdk.Resource{URI: "docs://readme", Name: "readme", MIMEType: "text/markdown", Description: "How to start."}, func(_ context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: req.Params.URI, MIMEType: "text/markdown", Text: "# Readme\nRun make."}}}, nil
	})
	server.AddResourceTemplate(&sdk.ResourceTemplate{URITemplate: "docs://{page}", Name: "page"}, func(_ context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: req.Params.URI, Text: "page " + req.Params.URI}}}, nil
	})
	server.AddPrompt(&sdk.Prompt{Name: "review", Description: "Review a topic.", Arguments: []*sdk.PromptArgument{{Name: "topic", Required: true}}}, func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{{Role: "user", Content: &sdk.TextContent{Text: "Review " + req.Params.Arguments["topic"] + " carefully."}}}}, nil
	})
}
