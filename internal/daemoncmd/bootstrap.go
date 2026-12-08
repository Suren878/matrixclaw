package daemoncmd

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/sessionllm"
	"github.com/Suren878/matrixclaw/internal/setup"
	"github.com/Suren878/matrixclaw/internal/textutil"
)

const (
	defaultDaemonAddr = "127.0.0.1:8080"
)

var ErrSetupRequired = errors.New("setup is required before starting the daemon")

type bootstrapConfig struct {
	Addr         string
	DBPath       string
	SessionLLMs  core.SessionLLMRegistry
	Assistant    core.AssistantProfile
	SetupService *setup.Service
	SetupPath    string
	Timezone     string
	APIToken     string
	Telegram     telegramClientBootstrap
	// Setup is setup.json as loaded.
	Setup  setup.Config
	Tuning core.Tuning
}

func loadBootstrap() (bootstrapConfig, error) {
	cfg := bootstrapConfig{
		Addr:   defaultDaemonAddr,
		DBPath: setup.DefaultDBPath(),
	}

	service, err := setup.NewDefaultService()
	if err != nil {
		return bootstrapConfig{}, fmt.Errorf("resolve setup service: %w", err)
	}
	cfg.SetupPath = service.Path()
	cfg.SetupService = service

	if err := service.Upgrade(); err != nil {
		return bootstrapConfig{}, fmt.Errorf("upgrade setup config %s: %w", service.Path(), err)
	}
	setupCfg, err := service.Load()
	switch {
	case errors.Is(err, setup.ErrConfigNotFound):
		return bootstrapConfig{}, fmt.Errorf("%w: run `matrixclaw setup` first (%s)", ErrSetupRequired, service.Path())
	case err != nil:
		return bootstrapConfig{}, fmt.Errorf("load setup config %s: %w", service.Path(), err)
	default:
		if strings.TrimSpace(setupCfg.Daemon.APIToken) == "" {
			setupCfg, err = service.EnsureDaemonAPIToken()
			if err != nil {
				return bootstrapConfig{}, fmt.Errorf("initialize daemon api token %s: %w", service.Path(), err)
			}
		}
		if addr := strings.TrimSpace(setupCfg.Daemon.HTTPAddr); addr != "" {
			cfg.Addr = addr
		}
		if dbPath := strings.TrimSpace(setupCfg.Daemon.DBPath); dbPath != "" {
			cfg.DBPath = dbPath
		}
		cfg.Timezone = strings.TrimSpace(setupCfg.Daemon.Timezone)
		cfg.APIToken = strings.TrimSpace(setupCfg.Daemon.APIToken)

		budgets, err := runBudgetsFromConfig(setupCfg.Daemon.Budgets)
		if err != nil {
			return bootstrapConfig{}, fmt.Errorf("load setup config %s: %w", service.Path(), err)
		}
		cfg.Tuning = core.Tuning{
			Budgets:           budgets,
			CompactProvider:   setupCfg.Daemon.CompactModel.Provider,
			CompactModel:      setupCfg.Daemon.CompactModel.Model,
			Fallbacks:         fallbackModelsFromSetup(setupCfg.FallbackModels),
			WindowCap:         setupCfg.Daemon.ContextWindowCap,
			ModelConcurrency:  setupCfg.Daemon.ModelConcurrency,
			ProviderSlots:     providerConcurrencyFromSetup(setupCfg),
			BackgroundTasks:   setupCfg.Daemon.BackgroundTasks,
			BackgroundAgents:  setupCfg.Daemon.BackgroundAgents,
			ToolSearchPercent: setupCfg.Modules.MCP.ToolSearchPercent,
			Spend:             core.SpendLimits{Session: setupCfg.Daemon.Spend.Session, Day: setupCfg.Daemon.Spend.Day},
		}

		if err := setup.ImportDaemonEnvironmentFile(service.Path(), setupCfg); err != nil {
			return bootstrapConfig{}, fmt.Errorf("load setup daemon environment %s: %w", setup.DaemonEnvironmentFilePath(service.Path()), err)
		}

		if activeProvider, ok := setupCfg.ActiveProvider(); ok {
			if runtimeProvider, ok := activeProvider.Runtime(); !ok {
				log.Printf("matrixclawd: %s API key is missing, runs fail until api_key or %s is set", runtimeProvider.Name, textutil.FirstNonEmpty(runtimeProvider.APIKeyEnv, "the provider API key environment variable"))
			}
		}

		cfg.SessionLLMs = sessionllm.New(setupCfg.ActiveProviderID, sessionProviderSpecsFromSetup(setupCfg))
		cfg.Assistant = core.AssistantProfile{
			Name:               setupCfg.Assistant.NameOrDefault(),
			SystemPrompt:       setupCfg.Assistant.SystemPrompt,
			CustomInstructions: setupCfg.Assistant.CustomInstructions,
		}
		telegramClient, err := telegramBootstrapFromSetup(setupCfg.Clients.Telegram)
		if err != nil {
			return bootstrapConfig{}, fmt.Errorf("load setup config %s: %w", service.Path(), err)
		}
		cfg.Telegram = telegramClient
		cfg.Setup = setupCfg
	}

	if addr := strings.TrimSpace(os.Getenv("MATRIXCLAW_HTTP_ADDR")); addr != "" {
		cfg.Addr = addr
	}
	if dbPath := strings.TrimSpace(os.Getenv("MATRIXCLAW_DB_PATH")); dbPath != "" {
		cfg.DBPath = setup.ExpandHome(dbPath)
	}
	if timezone := strings.TrimSpace(os.Getenv("MATRIXCLAW_TIMEZONE")); timezone != "" {
		cfg.Timezone = timezone
	}
	if token := strings.TrimSpace(os.Getenv("MATRIXCLAW_API_TOKEN")); token != "" {
		cfg.APIToken = token
	}
	if strings.TrimSpace(cfg.Timezone) == "" {
		cfg.Timezone = "UTC"
	}
	if !allowRemoteHTTP() && !isLoopbackHTTPAddr(cfg.Addr) {
		return bootstrapConfig{}, fmt.Errorf("refusing to bind daemon API to non-loopback address %q without MATRIXCLAW_ALLOW_REMOTE_HTTP=1", cfg.Addr)
	}
	if !isLoopbackHTTPAddr(cfg.Addr) && strings.TrimSpace(cfg.APIToken) == "" {
		return bootstrapConfig{}, fmt.Errorf("refusing to bind daemon API to non-loopback address %q without MATRIXCLAW_API_TOKEN or setup api_token", cfg.Addr)
	}

	return cfg, nil
}

func sessionProviderSpecsFromSetup(cfg setup.Config) []sessionllm.ProviderSpec {
	specs := make([]sessionllm.ProviderSpec, 0, len(cfg.Providers))
	for _, provider := range cfg.Providers {
		runtimeProvider, _ := provider.Runtime()
		specs = append(specs, sessionllm.ProviderSpec{
			ID:              runtimeProvider.ID,
			Name:            runtimeProvider.Name,
			Type:            runtimeProvider.Type,
			APIKey:          runtimeProvider.APIKey,
			BaseURL:         runtimeProvider.BaseURL,
			Model:           runtimeProvider.Model,
			ContextWindow:   runtimeProvider.ContextWindow,
			MaxOutputTokens: runtimeProvider.MaxOutputTokens,
			ReasoningEffort: runtimeProvider.ReasoningEffort,
			ToolUseMode:     runtimeProvider.ToolUseMode,
			Prices:          providerPrices(runtimeProvider.Prices),
		})
	}
	return specs
}

// providerConcurrencyFromSetup is the request limit of each provider that
// sets its own, keyed as sessions name the provider.
func providerConcurrencyFromSetup(cfg setup.Config) map[string]int {
	var limits map[string]int
	for _, provider := range cfg.Providers {
		if provider.Concurrency <= 0 {
			continue
		}
		runtimeProvider, _ := provider.Runtime()
		if limits == nil {
			limits = map[string]int{}
		}
		limits[runtimeProvider.ID] = provider.Concurrency
	}
	return limits
}

func providerPrices(prices map[string]setup.PriceConfig) map[string]providers.Rates {
	if len(prices) == 0 {
		return nil
	}
	rates := make(map[string]providers.Rates, len(prices))
	for model, price := range prices {
		rates[model] = price.Rates()
	}
	return rates
}

func allowRemoteHTTP() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MATRIXCLAW_ALLOW_REMOTE_HTTP"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isLoopbackHTTPAddr(addr string) bool {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return false
	}
	if strings.Contains(addr, "://") {
		parsed, err := url.Parse(addr)
		if err != nil {
			return false
		}
		addr = parsed.Host
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func fallbackModelsFromSetup(refs []setup.ModelRef) []core.ModelRef {
	out := make([]core.ModelRef, 0, len(refs))
	for _, ref := range refs {
		out = append(out, core.ModelRef{Provider: ref.Provider, Model: ref.Model})
	}
	return out
}
