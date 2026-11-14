package anthropic

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Suren878/matrixclaw/internal/providers"
)

// thinkingServer answers every request with "ok" and records bodies and the
// anthropic-beta header; reject, when it matches a body, answers 400 instead.
func thinkingServer(t *testing.T, model string, effort string, reject func(string) bool) (providers.Runtime, func() ([]string, []string)) {
	t.Helper()
	var mu sync.Mutex
	var bodies, betas []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		betas = append(betas, r.Header.Get("anthropic-beta"))
		mu.Unlock()
		if reject != nil && reject(string(body)) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"thinking: Extra inputs are not permitted"}}`)
			return
		}
		_, _ = io.WriteString(w, textReply("ok"))
	}))
	t.Cleanup(server.Close)
	runtime, err := New(context.Background(), providers.RuntimeConfig{
		APIKey: "k", BaseURL: server.URL, Model: model, ReasoningEffort: effort, HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return runtime, func() ([]string, []string) {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), bodies...), append([]string(nil), betas...)
	}
}

var listRequest = providers.Request{Tools: testTools, Messages: []providers.Message{{Role: "user", Content: "List"}}}

func TestAdaptiveModelsThinkAtTheConfiguredEffort(t *testing.T) {
	runtime, sent := thinkingServer(t, "claude-opus-4-7", "xhigh", nil)
	if _, err := runtime.Generate(context.Background(), listRequest); err != nil {
		t.Fatal(err)
	}
	bodies, betas := sent()
	request := decodeSent(t, []byte(bodies[0]))
	if request.Thinking == nil || *request.Thinking != (anthropicThinking{Type: "adaptive", Display: "summarized"}) ||
		request.Output == nil || request.Output.Effort != "xhigh" || betas[0] != "" {
		t.Fatalf("request = %s, beta = %q", bodies[0], betas[0])
	}
}

func TestBudgetModelsThinkWithinTheOutputLimitAndInterleaveWithTools(t *testing.T) {
	runtime, sent := thinkingServer(t, "claude-sonnet-4-5", "high", nil)
	if _, err := runtime.Generate(context.Background(), listRequest); err != nil {
		t.Fatal(err)
	}
	bodies, betas := sent()
	request := decodeSent(t, []byte(bodies[0]))
	if request.Thinking == nil || request.Thinking.Type != "enabled" || request.Thinking.BudgetTokens != 12288 ||
		request.Output != nil || betas[0] != interleavedThinkingBeta {
		t.Fatalf("request = %s, beta = %q", bodies[0], betas[0])
	}
}

func TestModelsWithoutThinkingGetNoThinkingFields(t *testing.T) {
	for _, model := range []string{"claude-3-5-haiku-20241022", "MiniMax-M2"} {
		runtime, sent := thinkingServer(t, model, "high", nil)
		if _, err := runtime.Generate(context.Background(), listRequest); err != nil {
			t.Fatal(err)
		}
		if bodies, _ := sent(); strings.Contains(bodies[0], `"thinking"`) || strings.Contains(bodies[0], `"output_config"`) {
			t.Fatalf("%s request = %s", model, bodies[0])
		}
	}
}

func TestAServerRejectingThinkingFieldsIsSentRequestsWithoutThem(t *testing.T) {
	hasThinking := func(body string) bool { return strings.Contains(body, `"thinking":{`) }
	runtime, sent := thinkingServer(t, "claude-sonnet-4-6", "medium", hasThinking)
	for range 2 {
		if response, err := runtime.Generate(context.Background(), listRequest); err != nil || response.Text != "ok" {
			t.Fatalf("response = %#v err = %v", response, err)
		}
	}
	bodies, _ := sent()
	if len(bodies) != 3 || !hasThinking(bodies[0]) || hasThinking(bodies[1]) || hasThinking(bodies[2]) || strings.Contains(bodies[2], "output_config") {
		t.Fatalf("requests = %q", bodies)
	}
}
