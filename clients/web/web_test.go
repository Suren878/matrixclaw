package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(handler http.Handler, path string, header map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	for key, value := range header {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestThePageAndItsFilesAreServedWithAStrictPolicy(t *testing.T) {
	handler := Handler(func() bool { return true })
	for path, contentType := range map[string]string{
		"/":                  "text/html; charset=utf-8",
		"/app/main.js":       "text/javascript; charset=utf-8",
		"/app/style.css":     "text/css; charset=utf-8",
		"/app/icon.svg":      "image/svg+xml",
		"/app/fonts/OFL.txt": "text/plain; charset=utf-8",
		"/app/fonts/jetbrains-mono-latin-wght-normal.woff2": "font/woff2",
	} {
		got := get(handler, path, nil)
		if got.Code != http.StatusOK || got.Header().Get("Content-Type") != contentType {
			t.Errorf("%s: status %d, type %q", path, got.Code, got.Header().Get("Content-Type"))
		}
		csp := got.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") || got.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", path, got.Header())
		}
	}
	page := get(handler, "/", nil).Body.String()
	if !strings.Contains(page, `<script type="module" src="/app/main.js">`) || strings.Contains(page, "<script>") {
		t.Fatalf("page loads no module or has an inline script:\n%s", page)
	}
}

func TestAnUnchangedFileIsNotSentAgain(t *testing.T) {
	handler := Handler(func() bool { return true })
	etag := get(handler, "/app/app.js", nil).Header().Get("ETag")
	if got := get(handler, "/app/app.js", map[string]string{"If-None-Match": etag}); etag == "" || got.Code != http.StatusNotModified {
		t.Fatalf("etag %q: status %d", etag, got.Code)
	}
}

func TestUnknownPathsAndADisabledClientAreNotFound(t *testing.T) {
	enabled := true
	handler := Handler(func() bool { return enabled })
	for _, path := range []string{"/app/missing.js", "/static/index.html", "/../web.go", "/favicon.ico"} {
		if got := get(handler, path, nil); got.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, got.Code)
		}
	}
	enabled = false
	if got := get(handler, "/", nil); got.Code != http.StatusNotFound {
		t.Fatalf("disabled: status %d, want 404", got.Code)
	}
}
