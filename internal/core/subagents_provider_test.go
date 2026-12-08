package core_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/tools"
)

// houseLLMs serves a "cloud" provider and a "house" one that lists two
// models; every request is answered by answer with the provider and model
// it went to.
type houseLLMs struct {
	recoveryLLMs
	answer func(provider, model string, request providers.Request) providers.Response
}

var houseModels = map[string][]string{"cloud": {"cloud-model"}, "house": {"qwen-35b", "gemma-4-26b", "gemma-4-e4b"}}

func (r houseLLMs) Providers() []core.SessionProviderOption {
	return []core.SessionProviderOption{{ID: "cloud", Configured: true, DefaultModel: "cloud-model"}, {ID: "house", Label: "House GPU", Configured: true, DefaultModel: "gemma-4-26b"}}
}

func (r houseLLMs) Normalize(providerID string, modelID string) (core.SessionProviderOption, string, error) {
	providerID = textutil.FirstNonEmpty(providerID, "cloud")
	for _, option := range r.Providers() {
		if option.ID == providerID {
			return option, textutil.FirstNonEmpty(modelID, option.DefaultModel), nil
		}
	}
	return core.SessionProviderOption{}, "", core.ErrNotFound
}

func (r houseLLMs) Models(_ context.Context, providerID string) ([]string, error) {
	return houseModels[providerID], nil
}

func (r houseLLMs) Resolve(_ context.Context, providerID string, modelID string) (providers.Runtime, core.SessionProviderOption, string, error) {
	option, model, err := r.Normalize(providerID, modelID)
	return generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		return r.answer(option.ID, model, request), nil
	}), option, model, err
}

// runChildOn runs a parent on parentProvider/parentModel whose one agent call
// has args, as a guest's reply-once run when guest is set, and returns the provider/model the child's requests went to and
// the parent's tool result.
func runChildOn(t *testing.T, parentProvider string, parentModel string, args string, guest bool) (child string, result string) {
	t.Helper()
	app, db, cleanup := newCrashRecoveryCore(t)
	t.Cleanup(cleanup)
	app.SetTools(tools.NewRegistry(core.AgentToolExecutors(app)...))
	var mu sync.Mutex
	app.SetSessionLLMs(houseLLMs{answer: func(provider, model string, request providers.Request) providers.Response {
		mu.Lock()
		defer mu.Unlock()
		results := toolResults(request)
		switch {
		case childTask(request) != "":
			child = provider + "/" + model
			return providers.Response{Text: "child done"}
		case len(results) == 0:
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-child", Name: "agent", Arguments: json.RawMessage(args)}}}
		default:
			result = results[0]
			return providers.Response{Text: "Parent done."}
		}
	}})
	session, run := saveCrashRecoveryRun(t, db, "provider", core.RunStatusAccepted, false)
	session.ProviderID, session.ModelID = parentProvider, parentModel
	if err := db.UpdateSession(context.Background(), session); err != nil {
		t.Fatal(err)
	}
	if guest {
		delivery := core.ClientDelivery{ID: "delivery_guest", Type: core.ClientDeliveryTypeRun, Client: "telegram", ExternalKey: "42", SessionID: session.ID, RunID: run.ID, Address: json.RawMessage(`{"kind":"inline","inline_message_id":"im"}`), ReplyOnce: true, Status: core.ClientDeliveryStatusPending}
		if err := db.CreateClientDelivery(context.Background(), delivery); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return child, result
}

func TestAChildRunsOnTheProviderAndModelTheCallNames(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ parent, args, want string }{
		"same as the parent":          {"house/qwen-35b", `{"description":"Same","prompt":"same task"}`, "house/qwen-35b"},
		"another model by a part":     {"house/qwen-35b", `{"description":"Gemma","prompt":"gemma task","model":"26b"}`, "house/gemma-4-26b"},
		"another provider's default":  {"cloud/cloud-model", `{"description":"House","prompt":"house task","provider":"house"}`, "house/gemma-4-26b"},
		"another provider's model":    {"cloud/cloud-model", `{"description":"Qwen","prompt":"qwen task","provider":"house","model":"QWEN-35B"}`, "house/qwen-35b"},
		"the parent's from elsewhere": {"cloud/cloud-model", `{"description":"Cloud","prompt":"cloud task"}`, "cloud/cloud-model"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			parentProvider, parentModel, _ := strings.Cut(tc.parent, "/")
			child, result := runChildOn(t, parentProvider, parentModel, tc.args, false)
			if child != tc.want {
				t.Fatalf("child ran on %q, want %q; result: %s", child, tc.want, result)
			}
		})
	}
}

func TestAModelTheProviderDoesNotListIsRefusedWithItsList(t *testing.T) {
	t.Parallel()
	child, result := runChildOn(t, "cloud", "cloud-model", `{"description":"Llama","prompt":"llama task","provider":"house","model":"llama"}`, false)
	if child != "" {
		t.Fatalf("a child started on %s", child)
	}
	if !strings.Contains(result, "qwen-35b, gemma-4-26b, gemma-4-e4b") {
		t.Fatalf("result = %s, want the house models listed", result)
	}
	child, result = runChildOn(t, "cloud", "cloud-model", `{"description":"Gemma","prompt":"gemma task","provider":"house","model":"gemma"}`, false)
	if child != "" || !strings.Contains(result, "fits several models of provider house: gemma-4-26b, gemma-4-e4b") {
		t.Fatalf("an ambiguous name started %q; result: %s", child, result)
	}
}

func TestAGuestsChildrenStayOnTheRunsProvider(t *testing.T) {
	t.Parallel()
	child, result := runChildOn(t, "house", "qwen-35b", `{"description":"Cloud","prompt":"cloud task","provider":"cloud"}`, true)
	if child != "" || !strings.Contains(result, "own provider house") {
		t.Fatalf("a guest's child ran on %q; result: %s", child, result)
	}
	if child, _ := runChildOn(t, "house", "qwen-35b", `{"description":"Gemma","prompt":"gemma task","model":"26b"}`, true); child != "house/gemma-4-26b" {
		t.Fatalf("a guest's child on its own provider ran on %q", child)
	}
}

func TestAProviderWithItsOwnLimitDoesNotWaitOnTheDaemonsSlots(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	app.SetTuning(core.Tuning{ModelConcurrency: 1, ProviderSlots: map[string]int{"house": 2}})
	started := make(chan string, 4)
	release := make(chan struct{})
	app.SetSessionLLMs(houseLLMs{answer: func(provider, model string, request providers.Request) providers.Response {
		started <- provider
		<-release
		return providers.Response{Text: "done"}
	}})
	var runs []core.Run
	for i, provider := range []string{"cloud", "cloud", "house", "house"} {
		session, run := saveCrashRecoveryRun(t, db, provider+string(rune('a'+i)), core.RunStatusAccepted, false)
		session.ProviderID = provider
		session.ModelID = houseModels[provider][0]
		if err := db.UpdateSession(context.Background(), session); err != nil {
			t.Fatal(err)
		}
		runs = append(runs, run)
	}
	var wg sync.WaitGroup
	for _, run := range runs {
		wg.Go(func() { _ = app.ExecuteRun(context.Background(), run.ID) })
	}
	counts := map[string]int{}
	for range 3 {
		counts[<-started]++
	}
	if counts["cloud"] != 1 || counts["house"] != 2 {
		t.Fatalf("requests in flight = %v, want cloud 1 (daemon limit) and house 2 (its own)", counts)
	}
	close(release)
	wg.Wait()
	if extra := <-started; extra != "cloud" {
		t.Fatalf("the request left waiting went to %s, want cloud", extra)
	}
}
