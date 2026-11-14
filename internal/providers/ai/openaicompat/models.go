package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/Suren878/matrixclaw/internal/providers"
)

func ListModels(ctx context.Context, cfg providers.RuntimeConfig) ([]string, error) {
	base := providers.NewRuntimeBase(cfg, providers.TypeOpenAICompat, "")
	client, apiKey, baseURL := base.Client, base.APIKey, base.BaseURL
	policy := providers.PolicyForProvider(cfg.ProviderID, providers.TypeOpenAICompat)
	if baseURL == "" {
		return nil, errors.New("openaicompat: base url is required")
	}
	modelsURL := strings.TrimRight(baseURL, "/") + "/models"
	if apiKey == "" && !policy.PublicModelCatalog && !providers.IsLoopbackURL(baseURL) {
		return nil, errors.New("openaicompat: api key is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("openaicompat: build models request: %w", err)
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	req.Header.Set("Accept", "application/json")
	chatOptions := providers.ResolveOpenAIChatOptions(cfg.ProviderID, baseURL, base.Model)
	applyDefaultHeaders(req, chatOptions.Headers)

	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openaicompat: models request failed: %w", err)
	}
	defer func() { _ = res.Body.Close() }()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("openaicompat: read models response: %w", err)
	}

	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("model listing unavailable: %w", responseError(res, body))
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, responseError(res, body)
	}

	var payload struct {
		Data []struct {
			ID                        string   `json:"id"`
			ContextLength             int      `json:"context_length"`
			ContextWindow             int      `json:"context_window"`
			ContextSize               int      `json:"context_size"`
			MaxContextLength          int      `json:"max_context_length"`
			MaxPositionEmbeddings     int      `json:"max_position_embeddings"`
			MaxModelLen               int      `json:"max_model_len"`
			MaxInputTokens            int      `json:"max_input_tokens"`
			MaxSequenceLength         int      `json:"max_sequence_length"`
			MaxSeqLen                 int      `json:"max_seq_len"`
			NCtxTrain                 int      `json:"n_ctx_train"`
			NCtx                      int      `json:"n_ctx"`
			CtxSize                   int      `json:"ctx_size"`
			MaxTokens                 int      `json:"max_tokens"`
			SupportedParameters       []string `json:"supported_parameters"`
			SupportedReasoningEfforts []string `json:"supported_reasoning_efforts"`
			ReasoningEfforts          []string `json:"reasoning_efforts"`
			InputModalities           []string `json:"input_modalities"`
			SupportedInputModalities  []string `json:"supported_input_modalities"`
			Modalities                []string `json:"modalities"`
			Architecture              struct {
				InputModalities []string `json:"input_modalities"`
			} `json:"architecture"`
			TopProvider struct {
				MaxCompletionTokens int `json:"max_completion_tokens"`
			} `json:"top_provider"`
			Pricing *listedPricing `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("openaicompat: decode models response: %w", err)
	}

	models := make([]string, 0, len(payload.Data))
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			contextWindow := modelContextWindowTokens(
				item.ContextLength,
				item.ContextWindow,
				item.ContextSize,
				item.MaxContextLength,
				item.MaxPositionEmbeddings,
				item.MaxModelLen,
				item.MaxInputTokens,
				item.MaxSequenceLength,
				item.MaxSeqLen,
				item.NCtxTrain,
				item.NCtx,
				item.CtxSize,
				item.MaxTokens,
			)
			metadata := providers.ModelMetadataRegistration{
				ContextWindow:       contextWindow,
				MaxOutputTokens:     item.TopProvider.MaxCompletionTokens,
				SupportedParameters: item.SupportedParameters,
				ReasoningEfforts:    firstStringSlice(item.SupportedReasoningEfforts, item.ReasoningEfforts),
				ImageInput: modelModalitiesImageInput(firstStringSlice(
					item.InputModalities,
					item.SupportedInputModalities,
					item.Architecture.InputModalities,
					item.Modalities,
				)),
				Price: item.Pricing.price(),
			}
			if len(item.SupportedParameters) > 0 {
				toolCalling := modelParametersSupportTools(item.SupportedParameters)
				reasoningEffort := modelParametersSupportReasoning(item.SupportedParameters)
				metadata.ToolCalling = &toolCalling
				metadata.ReasoningEffort = &reasoningEffort
			}
			providers.RegisterModelMetadata(cfg.ProviderID, id, metadata)
			models = append(models, id)
		}
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("openaicompat: no models available")
	}
	if baseURL != "" {
		registerLocalContextWindows(ctx, cfg, client, baseURL, apiKey, models)
	}
	return models, nil
}

func modelModalitiesImageInput(values []string) *bool {
	if len(values) == 0 {
		return nil
	}
	supported := false
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "image", "images", "vision":
			supported = true
		}
	}
	return &supported
}

func modelParametersSupportTools(values []string) bool {
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "tools", "tool_choice", "function_call", "functions", "parallel_tool_calls":
			return true
		}
	}
	return false
}

func modelParametersSupportReasoning(values []string) bool {
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "reasoning_effort", "reasoning", "include_reasoning", "thinking", "reasoning_content":
			return true
		}
	}
	return false
}

func firstStringSlice(values ...[]string) []string {
	for _, value := range values {
		if len(value) > 0 {
			return value
		}
	}
	return nil
}

func modelContextWindowTokens(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// listedPricing is a listing's price in USD per token, as OpenRouter reports
// it: decimal strings, with overrides from a prompt size or for UTC hours
// (HHMM). A negative or missing prompt or completion price is unknown.
type listedPricing struct {
	listedRates
	Overrides []struct {
		listedRates
		MinPromptTokens int64 `json:"min_prompt_tokens"`
		UTCStart        *int  `json:"utc_start"`
		UTCEnd          *int  `json:"utc_end"`
	} `json:"overrides"`
}

type listedRates struct {
	Prompt          string `json:"prompt"`
	Completion      string `json:"completion"`
	InputCacheRead  string `json:"input_cache_read"`
	InputCacheWrite string `json:"input_cache_write"`
}

func (p *listedPricing) price() *providers.ModelPrice {
	if p == nil {
		return nil
	}
	base, ok := p.rates()
	if !ok {
		return nil
	}
	price := providers.ModelPrice{Rates: base}
	for _, listed := range p.Overrides {
		rates, ok := listed.rates()
		if !ok {
			return nil
		}
		override := providers.PriceOverride{Rates: rates, MinPromptTokens: listed.MinPromptTokens}
		if listed.UTCStart != nil && listed.UTCEnd != nil {
			override.UTCStart, override.UTCEnd = hhmmMinutes(*listed.UTCStart), hhmmMinutes(*listed.UTCEnd)
		}
		price.Overrides = append(price.Overrides, override)
	}
	return &price
}

// rates converts per-token prices to per-million rates; a cache price the
// listing leaves out is the input price.
func (r listedRates) rates() (providers.Rates, bool) {
	input, inputOK := perMillion(r.Prompt)
	output, outputOK := perMillion(r.Completion)
	if !inputOK || !outputOK {
		return providers.Rates{}, false
	}
	cachedInput, ok := perMillion(r.InputCacheRead)
	if !ok {
		cachedInput = input
	}
	cacheWrite, ok := perMillion(r.InputCacheWrite)
	if !ok {
		cacheWrite = input
	}
	return providers.Rates{Input: input, CachedInput: cachedInput, CacheWrite: cacheWrite, Output: output}, true
}

func perMillion(perToken string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(perToken), 64)
	if err != nil || value < 0 || math.IsInf(value, 0) || math.IsNaN(value) {
		return 0, false
	}
	return math.Round(value*1e15) / 1e9, true
}

func hhmmMinutes(hhmm int) int {
	return hhmm/100*60 + hhmm%100
}
