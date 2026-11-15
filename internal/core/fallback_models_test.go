package core_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/api"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// twoProviderLLMs serves the session's provider "main" and a "backup" one.
type twoProviderLLMs struct {
	recoveryLLMs
	main, backup providers.Runtime
}

func (r twoProviderLLMs) Normalize(providerID string, modelID string) (core.SessionProviderOption, string, error) {
	providerID = textutil.FirstNonEmpty(providerID, "main")
	return core.SessionProviderOption{ID: providerID, Label: strings.ToUpper(providerID), Configured: true}, textutil.FirstNonEmpty(modelID, providerID+"-model"), nil
}

func (r twoProviderLLMs) Resolve(_ context.Context, providerID string, modelID string) (providers.Runtime, core.SessionProviderOption, string, error) {
	option, model, _ := r.Normalize(providerID, modelID)
	if option.ID == "backup" {
		return r.backup, option, model, nil
	}
	return r.main, option, model, nil
}

func TestARunMovesToTheFallbackModelWhenItsProviderRefusesTheKey(t *testing.T) {
	t.Parallel()
	db, cleanup := newCrashRecoveryStore(t)
	defer cleanup()
	app := core.New(core.Config{Store: db, RunStarter: &recordingRunStarter{}})
	ctx := context.Background()
	main := identifiedRuntime{provider: "anthropic-compatible", model: "main-model", generationRuntimeFunc: func(context.Context, providers.Request) (providers.Response, error) {
		return providers.Response{}, providers.NewAPIError("anthropic", 401, "authentication_error", "invalid x-api-key", nil)
	}}
	backup := identifiedRuntime{provider: "openai-compatible", model: "backup-model", generationRuntimeFunc: func(context.Context, providers.Request) (providers.Response, error) {
		return providers.Response{Text: "Answered by the backup.", Provider: "openai-compatible", Model: "backup-model"}, nil
	}}
	app.SetSessionLLMs(twoProviderLLMs{main: main, backup: backup})
	app.SetTuning(core.Tuning{Fallbacks: []core.ModelRef{{Provider: "main", Model: "main-model"}, {Provider: "backup", Model: "backup-model"}}})
	session, run := saveCrashRecoveryRun(t, db, "fallback", core.RunStatusAccepted, false)
	session.ProviderID, session.ModelID = "main", "main-model"
	if err := db.UpdateSession(ctx, session); err != nil {
		t.Fatal(err)
	}

	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}

	if got, err := db.GetRun(ctx, run.ID); err != nil || got.Status != core.RunStatusCompleted {
		t.Fatalf("run = %+v, err = %v", got, err)
	}
	steps, err := db.ListRunSteps(ctx, run.ID)
	if err != nil || len(steps) != 2 || steps[0].Model != "main-model" || steps[0].StopReason != "fallback" || steps[1].Model != "backup-model" {
		t.Fatalf("run steps = %+v, err = %v", steps, err)
	}
	messages, err := db.ListMessages(ctx, session.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var note, reply string
	for _, message := range messages {
		switch {
		case message.Origin == transcript.OriginEngine:
			note = message.Content
		case message.Role == transcript.MessageRoleAssistant:
			reply = message.Content
		}
	}
	if !strings.Contains(note, "main-model failed") || !strings.Contains(note, "continues on BACKUP, model backup-model") || reply != "Answered by the backup." {
		t.Fatalf("note = %q, reply = %q", note, reply)
	}
}

// backupPricedLLMs prices only the backup provider's models.
type backupPricedLLMs struct{ twoProviderLLMs }

func (r backupPricedLLMs) Price(providerID string, _ string, _ time.Time) (providers.ModelPrice, bool) {
	return providers.ModelPrice{Rates: providers.Rates{Input: 1, Output: 2}}, providerID == "backup"
}

func TestAStepOnAFallbackModelIsPricedAtItsProvidersPrice(t *testing.T) {
	t.Parallel()
	db, cleanup := newCrashRecoveryStore(t)
	defer cleanup()
	app := core.New(core.Config{Store: db, RunStarter: &recordingRunStarter{}})
	ctx := context.Background()
	main := identifiedRuntime{provider: "anthropic-compatible", model: "main-model", generationRuntimeFunc: func(context.Context, providers.Request) (providers.Response, error) {
		return providers.Response{}, providers.NewAPIError("anthropic", 401, "authentication_error", "invalid x-api-key", nil)
	}}
	backup := identifiedRuntime{provider: "openai-compatible", model: "backup-model", generationRuntimeFunc: func(context.Context, providers.Request) (providers.Response, error) {
		return providers.Response{Text: "Answered.", Provider: "openai-compatible", Model: "backup-model", Usage: providers.Usage{PromptTokens: 1_000_000, OutputTokens: 1000}}, nil
	}}
	app.SetSessionLLMs(backupPricedLLMs{twoProviderLLMs{main: main, backup: backup}})
	app.SetTuning(core.Tuning{Fallbacks: []core.ModelRef{{Provider: "backup", Model: "backup-model"}}})
	session, run := saveCrashRecoveryRun(t, db, "fallback_priced", core.RunStatusAccepted, false)
	session.ProviderID, session.ModelID = "main", "main-model"
	if err := db.UpdateSession(ctx, session); err != nil {
		t.Fatal(err)
	}

	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}

	steps, err := db.ListRunSteps(ctx, run.ID)
	if err != nil || len(steps) != 2 {
		t.Fatalf("run steps = %+v, err = %v", steps, err)
	}
	if steps[0].ProviderID != "main" || steps[0].CostUSD != nil || steps[1].ProviderID != "backup" || steps[1].CostUSD == nil || *steps[1].CostUSD != 1.002 {
		t.Fatalf("fallback step = %+v, backup step = %+v", steps[0], steps[1])
	}
}

func TestSessionUsageNamesTheProviderOfEachStepOfAFallbackRun(t *testing.T) {
	t.Parallel()
	db, cleanup := newCrashRecoveryStore(t)
	defer cleanup()
	app := core.New(core.Config{Store: db, RunStarter: &recordingRunStarter{}})
	ctx := context.Background()
	calls := 0
	main := identifiedRuntime{provider: "anthropic-compatible", model: "main-model", generationRuntimeFunc: func(context.Context, providers.Request) (providers.Response, error) {
		if calls++; calls == 1 {
			return providers.Response{Text: "Looking.", Provider: "anthropic-compatible", Model: "main-model", Usage: providers.Usage{PromptTokens: 1_000_000, OutputTokens: 1000}, ToolCalls: []providers.ToolCall{{ID: "c1", Name: "dump", Arguments: []byte(`{}`)}}}, nil
		}
		return providers.Response{}, providers.NewAPIError("anthropic", 401, "authentication_error", "invalid x-api-key", nil)
	}}
	backup := identifiedRuntime{provider: "openai-compatible", model: "backup-model", generationRuntimeFunc: func(context.Context, providers.Request) (providers.Response, error) {
		return providers.Response{Text: "Answered.", Provider: "openai-compatible", Model: "backup-model", Usage: providers.Usage{PromptTokens: 1_000_000, OutputTokens: 1000}}, nil
	}}
	app.SetTools(tools.NewRegistry(outputTool{spec: recoveryToolSpec("dump", tools.EffectReadOnly), content: "dumped"}))
	app.SetSessionLLMs(perProviderPrices{twoProviderLLMs{main: main, backup: backup}})
	app.SetTuning(core.Tuning{Fallbacks: []core.ModelRef{{Provider: "backup", Model: "backup-model"}}})
	session, run := saveCrashRecoveryRun(t, db, "fallback_usage", core.RunStatusAccepted, false)
	session.ProviderID, session.ModelID = "main", "main-model"
	if err := db.UpdateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	api.New(api.Deps{Core: app}).Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/sessions/"+session.ID+"/usage", nil))

	var body core.UsageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); recorder.Code != http.StatusOK || err != nil {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var models []string
	for _, model := range body.Usage.Models {
		models = append(models, fmt.Sprintf("%s/%s:%d:$%.3f", model.Provider, model.Model, model.Steps, model.CostUSD))
	}
	slices.Sort(models)
	if got := strings.Join(models, ","); got != "backup/backup-model:1:$2.002,main/main-model:1:$1.002" || body.Usage.Summary.Steps != 2 || body.Usage.Summary.UnpricedSteps != 0 {
		t.Fatalf("models = %s, summary = %+v", got, body.Usage.Summary)
	}
}

// perProviderPrices prices main's models at 1/2 and backup's at 2/2 per million.
type perProviderPrices struct{ twoProviderLLMs }

func (r perProviderPrices) Price(providerID string, _ string, _ time.Time) (providers.ModelPrice, bool) {
	input := map[string]float64{"main": 1, "backup": 2}[providerID]
	return providers.ModelPrice{Rates: providers.Rates{Input: input, Output: 2}}, input > 0
}
