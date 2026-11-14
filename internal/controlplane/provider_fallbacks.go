package controlplane

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/Suren878/matrixclaw/internal/setup"
)

var (
	providerFallbacks      = verb(CommandProvider, "fallback", 0)
	providerFallbackAdd    = verb(CommandProvider, "fallback-add", 1)
	providerFallbackUse    = valueVerb(CommandProvider, "fallback-use", 1)
	providerFallbackRemove = verb(CommandProvider, "fallback-remove", 1)
)

// handleProviderFallbacks shows and edits the ordered models a run moves on
// to when its model keeps failing.
func (d *Dispatcher) handleProviderFallbacks(ctx context.Context, r Route) (Result, error) {
	fallbacks, err := d.daemon.SetupFallbacks(ctx)
	if err != nil {
		return Result{}, err
	}
	switch r.Verb {
	case providerFallbackAdd:
		return d.fallbackModelPicker(ctx, r.arg(0))
	case providerFallbackUse:
		model := strings.TrimSpace(r.Value)
		if model == "" {
			return modelPrompt(providerFallbackUse.command(r.arg(0)), providerFallbackAdd.command(r.arg(0))), nil
		}
		return d.saveFallbacks(ctx, append(fallbacks, setup.ModelRef{Provider: r.arg(0), Model: model}))
	case providerFallbackRemove:
		index, err := strconv.Atoi(r.arg(0))
		if err != nil || index < 0 || index >= len(fallbacks) {
			return textResult("Unknown fallback."), nil
		}
		return d.saveFallbacks(ctx, slices.Delete(fallbacks, index, index+1))
	}
	return d.fallbacksScreen(ctx, fallbacks)
}

func (d *Dispatcher) fallbacksScreen(ctx context.Context, fallbacks []setup.ModelRef) (Result, error) {
	picker := NewPickerData(PickerProvider, "Fallback models").Command(providerFallbacks.command()).Back(providerRoot.command())
	picker.Meta("When a run's model keeps failing (expired key, quota, overload), the run moves on to these in order. Choose one to remove it.")
	for i, ref := range fallbacks {
		picker.Item(PickerItem{
			ID:      strconv.Itoa(i),
			Title:   strconv.Itoa(i+1) + ". " + d.providerLabel(ctx, ref.Provider),
			Info:    ref.Model,
			Command: providerFallbackRemove.command(strconv.Itoa(i)),
		})
	}
	picker.Action("add", "Add fallback", "", providerFallbackAdd.command())
	return Result{Screen: picker.Build()}, nil
}

// fallbackModelPicker lists the configured providers, or the models of
// providerID, to add as the last fallback.
func (d *Dispatcher) fallbackModelPicker(ctx context.Context, providerID string) (Result, error) {
	items, err := d.daemon.ListSetupProviders(ctx)
	if err != nil {
		return Result{}, err
	}
	if providerID == "" {
		picker := NewPickerData(PickerProvider, "Add fallback").Command(providerFallbackAdd.command()).Back(providerFallbacks.command())
		for _, item := range items {
			if item.Configured {
				picker.Item(PickerItem{ID: item.ID, Title: providerPickerTitle(item), Info: item.Model, Command: providerFallbackAdd.command(item.ID)})
			}
		}
		return Result{Screen: picker.Build()}, nil
	}
	provider, ok := findSetupProvider(items, providerID)
	if !ok || !provider.Configured {
		return textResult("Unknown provider: " + providerID), nil
	}
	response, err := d.daemon.ProviderModelCatalog(ctx, provider.ID, setup.ProviderSetupUpdate{})
	if err != nil {
		return Result{}, err
	}
	choice := modelChoice{
		title:    "Fallback model: " + providerPickerTitle(provider),
		command:  providerFallbackAdd.command(provider.ID),
		back:     providerFallbackAdd.command(),
		fallback: provider.Model,
		models:   response.Models,
		choose:   func(model string) string { return providerFallbackUse.commandValue(model, provider.ID) },
	}
	if response.Status != setup.ProviderModelStatusOK {
		choice.models, choice.failure = nil, response.Message
	}
	return Result{Screen: choice.picker()}, nil
}

func (d *Dispatcher) saveFallbacks(ctx context.Context, fallbacks []setup.ModelRef) (Result, error) {
	saved, err := d.daemon.SetSetupFallbacks(ctx, fallbacks)
	if err != nil {
		return Result{}, err
	}
	return d.fallbacksScreen(ctx, saved)
}
