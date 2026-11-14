package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/providers"
)

func TestGenerateAcceptsJSONWhenGatewayIgnoresStreamRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if !request.Stream {
			t.Error("test did not request a stream")
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Complete JSON reply"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	runtime, err := New(context.Background(), providers.RuntimeConfig{APIKey: "test", BaseURL: server.URL, Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := providers.WithStream(context.Background(), func(providers.Delta) error { t.Error("JSON reply should not invent deltas"); return nil })
	response, err := runtime.Generate(ctx, providers.Request{Messages: []providers.Message{{Role: "user", Content: "hello"}}})
	if err != nil || response.Text != "Complete JSON reply" {
		t.Fatalf("response=%+v err=%v", response, err)
	}
}

func TestGenerateReportsTypedHTTPErrorsWithoutRetrying(t *testing.T) {
	for _, tc := range []struct {
		status int
		kind   providers.ErrorKind
	}{{429, providers.ErrorRateLimit}, {503, providers.ErrorOverloaded}, {401, providers.ErrorAuth}} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"error":{"message":"rejected"}}`))
		}))
		runtime, err := New(context.Background(), providers.RuntimeConfig{APIKey: "test", BaseURL: server.URL, Model: "test"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = runtime.Generate(context.Background(), providers.Request{Messages: []providers.Message{{Role: "user", Content: "hello"}}})
		server.Close()
		var apiErr *providers.APIError
		if !errors.As(err, &apiErr) || apiErr.Kind != tc.kind || apiErr.RetryAfter != 3*time.Second || calls != 1 {
			t.Fatalf("%d: err=%v calls=%d", tc.status, err, calls)
		}
		if err.Error() != fmt.Sprintf("openaicompat: status %d: rejected", tc.status) {
			t.Fatalf("%d: message %q", tc.status, err.Error())
		}
	}
}

func TestGenerateReadsQuotaCodeAndRetryAfterMs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After-Ms", "250")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"You exceeded your current quota.","type":"insufficient_quota","code":"insufficient_quota"}}`))
	}))
	defer server.Close()
	runtime, err := New(context.Background(), providers.RuntimeConfig{APIKey: "test", BaseURL: server.URL, Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = runtime.Generate(context.Background(), providers.Request{Messages: []providers.Message{{Role: "user", Content: "hello"}}})
	kind, wait := providers.ClassifyError(err)
	if kind != providers.ErrorQuota || wait != 250*time.Millisecond {
		t.Fatalf("kind=%s wait=%s err=%v", kind, wait, err)
	}
}

func TestLocalServerNeedsNoAPIKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" {
			t.Errorf("Authorization = %q, want none", auth)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"local"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	runtime, err := New(context.Background(), providers.RuntimeConfig{BaseURL: server.URL, Model: "local-model"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := runtime.Generate(context.Background(), providers.Request{Messages: []providers.Message{{Role: "user", Content: "hi"}}})
	if err != nil || response.Text != "local" {
		t.Fatalf("response=%+v err=%v", response, err)
	}
	if _, err := New(context.Background(), providers.RuntimeConfig{BaseURL: "https://api.example.com/v1", Model: "m"}); err == nil {
		t.Fatal("a remote server without an API key was accepted")
	}
}
