package sessionllm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/providers/discovery"
	providerfactory "github.com/Suren878/matrixclaw/internal/providers/factory"
	"github.com/Suren878/matrixclaw/internal/textutil"
)

var (
	ErrNoActiveProvider      = errors.New("no active provider configured; open setup providers to configure one")
	ErrProviderNotConfigured = errors.New("provider is not configured")
)

type Registry struct {
	mu        sync.Mutex
	providers map[string]ProviderSpec
	order     []string
	activeID  string
	runtimes  map[string]providers.Runtime
	// models is each provider's last listing, served when a new one fails.
	models map[string]modelListing
}

type modelListing struct {
	ids []string
	at  time.Time
}

// modelsTimeout keeps a listing under the 10 s clients wait for the daemon,
// so a slow provider falls back to its last listing instead of a timeout.
var modelsTimeout = 8 * time.Second

// modelsFresh is how long a listing is served without asking the provider
// again, so children started together share one listing.
var modelsFresh = time.Minute

type ProviderSpec struct {
	ID              string
	Name            string
	Type            string
	APIKey          string
	BaseURL         string
	Model           string
	ContextWindow   int
	MaxOutputTokens int64
	ReasoningEffort string
	ToolUseMode     providers.ToolUseMode
	// Prices are the user's prices by model id, "*" for every model.
	Prices map[string]providers.Rates
}

func New(activeProviderID string, providerSpecs []ProviderSpec) *Registry {
	reg := &Registry{
		providers: make(map[string]ProviderSpec, len(providerSpecs)),
		order:     make([]string, 0, len(providerSpecs)),
		activeID:  strings.TrimSpace(activeProviderID),
		runtimes:  map[string]providers.Runtime{},
		models:    map[string]modelListing{},
	}
	for _, provider := range providerSpecs {
		id := strings.TrimSpace(provider.ID)
		if id == "" {
			continue
		}
		provider.ID = id
		provider.Type = providers.NormalizeOptionalProviderType(provider.Type)
		provider.Model = strings.TrimSpace(provider.Model)
		reg.providers[providers.CanonicalProviderID(id)] = provider
		reg.order = append(reg.order, id)
	}
	if reg.activeID == "" && len(reg.order) > 0 {
		reg.activeID = reg.order[0]
	}
	return reg
}

func (r *Registry) ActiveSelection() (string, string) {
	cfg, ok := r.lookup(strings.TrimSpace(r.activeID))
	if !ok {
		return "", ""
	}
	return cfg.ID, strings.TrimSpace(cfg.Model)
}

func (r *Registry) Providers() []core.SessionProviderOption {
	options := make([]core.SessionProviderOption, 0, len(r.order))
	for _, id := range r.order {
		cfg, ok := r.lookup(id)
		if !ok {
			continue
		}
		options = append(options, core.SessionProviderOption{
			ID:           cfg.ID,
			Label:        textutil.FirstNonEmpty(cfg.Name, cfg.ID),
			Type:         providers.NormalizeOptionalProviderType(cfg.Type),
			DefaultModel: strings.TrimSpace(cfg.Model),
			Configured:   true,
		})
	}
	return options
}

func (r *Registry) Normalize(providerID string, modelID string) (core.SessionProviderOption, string, error) {
	cfg, ok := r.resolveProvider(providerID)
	if !ok {
		if len(r.order) == 0 {
			if strings.TrimSpace(providerID) == "" && strings.TrimSpace(modelID) == "" {
				return core.SessionProviderOption{}, "", nil
			}
			return core.SessionProviderOption{}, "", ErrNoActiveProvider
		}
		return core.SessionProviderOption{}, "", fmt.Errorf("%w: %q", ErrProviderNotConfigured, strings.TrimSpace(providerID))
	}
	option := core.SessionProviderOption{
		ID:           cfg.ID,
		Label:        textutil.FirstNonEmpty(cfg.Name, cfg.ID),
		Type:         providers.NormalizeOptionalProviderType(cfg.Type),
		DefaultModel: strings.TrimSpace(cfg.Model),
		Configured:   true,
	}
	resolvedModel := strings.TrimSpace(modelID)
	if resolvedModel == "" {
		resolvedModel = strings.TrimSpace(cfg.Model)
	}
	resolvedModel = providers.NormalizeModelID(cfg.ID, cfg.Type, resolvedModel)
	if resolvedModel == "" {
		return core.SessionProviderOption{}, "", fmt.Errorf("provider %q has no model", cfg.ID)
	}
	return option, resolvedModel, nil
}

func (r *Registry) Models(ctx context.Context, providerID string) ([]string, error) {
	cfg, ok := r.resolveProvider(providerID)
	if !ok {
		if len(r.order) == 0 {
			return nil, ErrNoActiveProvider
		}
		return nil, fmt.Errorf("%w: %q", ErrProviderNotConfigured, strings.TrimSpace(providerID))
	}
	r.mu.Lock()
	last, listed := r.models[cfg.ID]
	r.mu.Unlock()
	if listed && time.Since(last.at) < modelsFresh {
		return slices.Clone(last.ids), nil
	}
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	models, err := discovery.Models(ctx, discovery.ModelDiscoveryInput{
		ID:      cfg.ID,
		Type:    cfg.Type,
		BaseURL: cfg.BaseURL,
		APIKey:  cfg.APIKey,
		Model:   cfg.Model,
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if last, ok := r.models[cfg.ID]; ok {
			return slices.Clone(last.ids), fmt.Errorf("%w; showing the list from %s", err, last.at.Format("15:04"))
		}
		return nil, err
	}
	r.models[cfg.ID] = modelListing{ids: slices.Clone(models), at: time.Now()}
	return models, nil
}

// ContextWindow is the window of a provider's model: the manual setting when
// the model is the one the provider is configured with, else the catalog.
func (r *Registry) ContextWindow(providerID string, modelID string) int {
	option, model, err := r.Normalize(providerID, modelID)
	if err != nil || option.ID == "" {
		return providers.ResolveContextWindowTokens(providerID, "", modelID)
	}
	cfg, _ := r.resolveProvider(option.ID)
	if cfg.ContextWindow > 0 && model == providers.NormalizeModelID(cfg.ID, cfg.Type, cfg.Model) {
		return cfg.ContextWindow
	}
	return providers.ResolveContextWindowTokens(cfg.ID, cfg.Type, model)
}

// Price is what a provider's model costs at at: the user's price for the
// model or for every model of the provider, else the listed or built-in one.
func (r *Registry) Price(providerID string, modelID string, at time.Time) (providers.ModelPrice, bool) {
	cfg, ok := r.resolveProvider(providerID)
	if !ok {
		return providers.ModelPrice{}, false
	}
	model := providers.NormalizeModelID(cfg.ID, cfg.Type, modelID)
	for id, rates := range cfg.Prices {
		if strings.EqualFold(strings.TrimSpace(id), model) {
			return providers.ModelPrice{Rates: rates}, true
		}
	}
	if rates, ok := cfg.Prices["*"]; ok {
		return providers.ModelPrice{Rates: rates}, true
	}
	return providers.ResolveModelPrice(cfg.ID, cfg.Type, model, at)
}

func (r *Registry) Resolve(ctx context.Context, providerID string, modelID string) (providers.Runtime, core.SessionProviderOption, string, error) {
	option, resolvedModel, err := r.Normalize(providerID, modelID)
	if err != nil {
		return nil, core.SessionProviderOption{}, "", err
	}
	if strings.TrimSpace(option.ID) == "" {
		return nil, core.SessionProviderOption{}, "", ErrNoActiveProvider
	}
	cfg, _ := r.resolveProvider(option.ID)
	cacheKey := option.ID + "\x00" + resolvedModel

	// Building a runtime does no I/O, so it happens under the lock: two
	// sessions resolving the same model share one runtime and its learned state.
	r.mu.Lock()
	defer r.mu.Unlock()
	if runtime, ok := r.runtimes[cacheKey]; ok {
		return runtime, option, resolvedModel, nil
	}
	runtime, err := providerfactory.NewRuntime(ctx, runtimeConfigWithModel(cfg, resolvedModel))
	if err != nil {
		return nil, core.SessionProviderOption{}, "", err
	}
	r.runtimes[cacheKey] = runtime
	return runtime, option, resolvedModel, nil
}

func (r *Registry) resolveProvider(providerID string) (ProviderSpec, bool) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		providerID = strings.TrimSpace(r.activeID)
	}
	return r.lookup(providerID)
}

func (r *Registry) lookup(providerID string) (ProviderSpec, bool) {
	cfg, ok := r.providers[providers.CanonicalProviderID(providerID)]
	return cfg, ok
}

func runtimeConfigWithModel(provider ProviderSpec, model string) providers.RuntimeConfig {
	return providers.RuntimeConfig{
		ProviderID:      provider.ID,
		Type:            provider.Type,
		APIKey:          provider.APIKey,
		BaseURL:         provider.BaseURL,
		Model:           model,
		MaxOutputTokens: provider.MaxOutputTokens,
		ReasoningEffort: provider.ReasoningEffort,
		ToolUseMode:     provider.ToolUseMode,
	}
}
