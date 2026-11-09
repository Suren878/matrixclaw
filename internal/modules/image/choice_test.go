package image

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Suren878/matrixclaw/internal/setup"
	"github.com/Suren878/matrixclaw/internal/tools"
)

func TestChoiceRequiresExplicitSelectionAndPersists(t *testing.T) {
	m, _, _ := newTestModule(t, "http://localhost:1234")
	cfg := setup.Config{Providers: []setup.ProviderConfig{{ID: "local", Name: "Local", Type: "openai-compatible", BaseURL: "http://localhost:1234", APIKey: "key"}}, Modules: setup.ModulesConfig{Image: setup.ImageConfig{Enabled: true, Provider: "local", Model: "old"}}}
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	m.SetChoiceSaver(func(ctx context.Context, provider, model string) error {
		cfg.Modules.Image.Provider, cfg.Modules.Image.Model, cfg.Modules.Image.ChoiceConfirmed = provider, model, true
		return m.Apply(ctx, cfg)
	})
	generate := &generateTool{module: m}
	if _, err := generate.Preview(context.Background(), tools.Call{Args: json.RawMessage(`{"prompt":"cat"}`)}); err == nil {
		t.Fatal("generation accepted before choice")
	}
	choice := &choiceTool{module: m}
	bad := tools.Call{Args: json.RawMessage(`{"provider":"unknown","model":"x"}`)}
	if result, _ := choice.Execute(context.Background(), bad); !result.IsError() {
		t.Fatal("unknown provider accepted")
	}
	call := tools.Call{Args: json.RawMessage(`{"provider":"local","model":"qwen-image"}`)}
	if result, _ := choice.Execute(context.Background(), call); result.IsError() {
		t.Fatal(result.Content)
	}
	if !cfg.Modules.Image.ChoiceConfirmed || cfg.Modules.Image.Model != "qwen-image" {
		t.Fatalf("choice not saved: %+v", cfg.Modules.Image)
	}
	if _, err := generate.Preview(context.Background(), tools.Call{Args: json.RawMessage(`{"prompt":"cat"}`)}); err != nil {
		t.Fatal(err)
	}
}
