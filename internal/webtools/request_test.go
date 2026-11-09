package webtools

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/Suren878/matrixclaw/internal/permission"
	"github.com/Suren878/matrixclaw/internal/tools"
)

const publicAPI = "https://93.184.215.14"

func servePublicAPI(t *testing.T, handler http.HandlerFunc) *atomic.Int32 {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	transport := server.Client().Transport.(*http.Transport).Clone()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport.TLSClientConfig.ServerName = target.Hostname()
	dialed := new(atomic.Int32)
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		dialed.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	previous := webFetchTransport
	webFetchTransport = transport
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		webFetchTransport = previous
	})
	return dialed
}

func apiRequest(t *testing.T, p httpRequestParams) tools.Result {
	t.Helper()
	args, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tools.NewRegistry(NewRequestTool()).Execute(t.Context(), httpRequestToolName, tools.Call{Args: args})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestHTTPRequestCreatesResourceWithHeadersAndJSON(t *testing.T) {
	servePublicAPI(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/users" || r.Header.Get("X-Agent-Key") != "test-key" ||
			r.Header.Get("Content-Type") != "application/json" || string(body) != `{"display_name":"Тест"}` {
			t.Errorf("unexpected request: %s %s, body %q, headers %v", r.Method, r.URL.Path, body, r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"user_id":"test-user"}`)
	})
	result := apiRequest(t, httpRequestParams{URL: publicAPI + "/users", Method: "POST", Headers: map[string]string{"X-Agent-Key": "test-key"}, Body: `{"display_name":"Тест"}`})
	var response struct {
		Status int    `json:"status_code"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal([]byte(result.Content), &response); err != nil {
		t.Fatal(err)
	}
	if result.IsError() || response.Status != 201 || response.Body != `{"user_id":"test-user"}` {
		t.Fatalf("result = %+v", result)
	}
}

func TestHTTPRequestPreservesAPIErrors(t *testing.T) {
	servePublicAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"rate_limited"}`)
	})
	result := apiRequest(t, httpRequestParams{URL: publicAPI})
	for _, want := range []string{`"status_code":429`, `rate_limited`, `"Retry-After":"60"`} {
		if !result.IsError() || !strings.Contains(result.Content, want) {
			t.Fatalf("result = %+v; missing %s", result, want)
		}
	}
}

func TestHTTPRequestDoesNotFollowRedirectsOrForwardCredentials(t *testing.T) {
	var requests atomic.Int32
	servePublicAPI(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "https://8.8.8.8/collect", http.StatusTemporaryRedirect)
	})
	result := apiRequest(t, httpRequestParams{URL: publicAPI, Method: "POST", Headers: map[string]string{"Authorization": "Bearer test-secret"}, Body: "payload"})
	if !result.IsError() || requests.Load() != 1 || !strings.Contains(result.Content, `"status_code":307`) || !strings.Contains(result.Content, `"redirect_not_followed":true`) {
		t.Fatalf("requests = %d, result = %+v", requests.Load(), result)
	}
}

func TestHTTPRequestRejectsPrivateTargetsBeforeConnecting(t *testing.T) {
	dialed := servePublicAPI(t, func(http.ResponseWriter, *http.Request) { t.Error("private target reached server") })
	for _, target := range []string{"https://127.0.0.1/admin", "https://10.0.0.1/", "https://169.254.169.254/latest/meta-data/", "https://[::1]/"} {
		if result := apiRequest(t, httpRequestParams{URL: target}); !result.IsError() {
			t.Fatalf("accepted %s", target)
		}
	}
	if dialed.Load() != 0 {
		t.Fatalf("dialed %d times", dialed.Load())
	}
}

func TestHTTPRequestUnquotesHeaderNamesWithoutChangingValues(t *testing.T) {
	servePublicAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Key") != "test-key" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("If-Match") != `"etag-value"` {
			t.Errorf("incorrect request headers: %v", r.Header)
		}
		for name := range r.Header {
			if strings.ContainsAny(name, "'\"`") {
				t.Errorf("quoted header sent: %q", name)
			}
		}
		w.WriteHeader(http.StatusCreated)
	})
	result := apiRequest(t, httpRequestParams{URL: publicAPI, Method: "POST", Headers: map[string]string{
		"'X-Agent-Key'": "test-key", `"Authorization"`: "Bearer test-token", "`If-Match`": `"etag-value"`,
	}})
	if result.IsError() || !strings.Contains(result.Content, `"status_code":201`) {
		t.Fatalf("result = %+v", result)
	}
}

func TestHTTPRequestRejectsMalformedHeaderQuotesBeforeConnecting(t *testing.T) {
	dialed := servePublicAPI(t, func(http.ResponseWriter, *http.Request) { t.Error("quoted header reached server") })
	for _, name := range []string{"'X-Agent-Key", "X-Agent-Key'", "''X-Agent-Key''", "\"X-Agent-Key'"} {
		result := apiRequest(t, httpRequestParams{URL: publicAPI, Headers: map[string]string{name: "test-secret"}})
		if !result.IsError() || !strings.Contains(result.Content, "unmatched or repeated quotes") || strings.Contains(result.Content, "test-secret") {
			t.Fatalf("header %q: result = %+v", name, result)
		}
	}
	if dialed.Load() != 0 {
		t.Fatalf("dialed %d times", dialed.Load())
	}
}

func TestHTTPRequestRejectsInvalidInputsBeforeConnecting(t *testing.T) {
	dialed := servePublicAPI(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid request reached server") })
	for _, p := range []httpRequestParams{
		{URL: "file:///etc/passwd"},
		{URL: "https://user:password@93.184.215.14/"},
		{URL: publicAPI, Method: "TRACE"},
		{URL: publicHost, Headers: map[string]string{"X-Agent-Key": "test-key"}},
		{URL: publicAPI, Headers: map[string]string{"X-Test": "value\r\nInjected: true"}},
		{URL: publicAPI, Headers: map[string]string{"Host": "127.0.0.1"}},
		{URL: publicAPI, Headers: map[string]string{"'Host'": "127.0.0.1"}},
		{URL: publicAPI, Headers: map[string]string{"Content-Length": "5"}},
		{URL: publicAPI, Headers: map[string]string{"X-Test": "one", "x-test": "two"}},
		{URL: publicAPI, Headers: map[string]string{"'X-Test'": "one", "x-test": "two"}},
		{URL: publicHost, Headers: map[string]string{"'Authorization'": "Bearer test-key"}},
		{URL: publicAPI, Timeout: -1},
		{URL: publicAPI, Timeout: 61},
		{URL: publicAPI, Body: strings.Repeat("a", maxRequestBytes+1)},
	} {
		if result := apiRequest(t, p); !result.IsError() {
			t.Fatalf("accepted invalid request: method %s URL %s", p.Method, p.URL)
		}
	}
	if dialed.Load() != 0 {
		t.Fatalf("dialed %d times", dialed.Load())
	}
}

func TestHTTPRequestCapsResponseAtUTF8Boundary(t *testing.T) {
	servePublicAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "a"+strings.Repeat("я", maxResponseBytes))
	})
	result := apiRequest(t, httpRequestParams{URL: publicAPI})
	var response struct {
		Body      string `json:"body"`
		Truncated bool   `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(result.Content), &response); err != nil {
		t.Fatal(err)
	}
	if result.IsError() || !response.Truncated || len(response.Body) != maxResponseBytes-1 || !utf8.ValidString(response.Body) || strings.ContainsRune(response.Body, utf8.RuneError) {
		t.Fatalf("status %s, truncated %t, body length %d", result.Status, response.Truncated, len(response.Body))
	}
}

func TestHTTPRequestTimeoutReportsUncertainWrite(t *testing.T) {
	servePublicAPI(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	result := apiRequest(t, httpRequestParams{URL: publicAPI, Method: "POST", Timeout: 1})
	if !result.IsError() || !strings.Contains(result.Content, "deadline exceeded") || !strings.Contains(result.Content, "before retrying") {
		t.Fatalf("result = %+v", result)
	}
}

func TestHTTPRequestApprovalOmitsCredentialsAndUsesDomainRules(t *testing.T) {
	tool := NewRequestTool()
	args := json.RawMessage(`{"url":"https://api.example.com/users?token=query-secret","method":"POST","headers":{"Authorization":"Bearer header-secret"},"body":"body-secret"}`)
	call := tools.Call{Args: args}
	preview, err := tool.(tools.Previewer).Preview(t.Context(), call)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") || preview.Description != "POST https://api.example.com/users" {
		t.Fatalf("unsafe preview: %s", encoded)
	}
	registry := tools.NewRegistry(tool)
	want := permission.Subject{Kind: permission.KindDomain, Value: "api.example.com"}
	if got := registry.Subject(httpRequestToolName, call); got != want {
		t.Fatalf("subject = %+v, want %+v", got, want)
	}
}
