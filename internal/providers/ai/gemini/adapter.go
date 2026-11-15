package gemini

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/Suren878/matrixclaw/internal/providers"
)

const skipThoughtSignatureValidator = "skip_thought_signature_validator"

type Runtime struct {
	providers.RuntimeBase
	endpoint string
}

func New(_ context.Context, cfg providers.RuntimeConfig) (providers.Runtime, error) {
	base := providers.NewRuntimeBase(cfg, providers.TypeGemini, providers.DefaultGeminiModel)
	if err := base.RequireKeyAndURL("gemini"); err != nil {
		return nil, err
	}
	return &Runtime{
		RuntimeBase: base,
		endpoint:    strings.TrimRight(base.BaseURL, "/") + "/" + modelResource(base.Model) + ":streamGenerateContent?alt=sse",
	}, nil
}

func (r *Runtime) OutputLimits() (int64, int64) {
	return r.CatalogOutputLimits()
}

func ListModels(ctx context.Context, cfg providers.RuntimeConfig) ([]string, error) {
	base := providers.NewRuntimeBase(cfg, providers.TypeGemini, providers.DefaultGeminiModel)
	if err := base.RequireKeyAndURL("gemini"); err != nil {
		return nil, err
	}
	client, apiKey, baseURL := base.Client, base.APIKey, base.BaseURL

	var models []string
	pageToken := ""
	for {
		endpoint := strings.TrimRight(baseURL, "/") + "/models"
		if pageToken != "" {
			endpoint += "?" + url.Values{"pageToken": {pageToken}}.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("gemini: build models request: %w", err)
		}
		if apiKey != "" {
			req.Header.Set("x-goog-api-key", apiKey)
		}
		req.Header.Set("Accept", "application/json")

		res, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("gemini: models request failed: %w", err)
		}
		body, readErr := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("gemini: read models response: %w", readErr)
		}
		if res.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("model listing unavailable: %w", responseError(res, body))
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, responseError(res, body)
		}

		var payload geminiModelsResponse
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("gemini: decode models response: %w", err)
		}
		for _, item := range payload.Models {
			if supportsGenerateContent(item.SupportedGenerationMethods) {
				if name := strings.TrimSpace(item.Name); name != "" {
					metadata := providers.ModelMetadataRegistration{ContextWindow: item.InputTokenLimit, MaxOutputTokens: item.OutputTokenLimit}
					providers.RegisterModelMetadata(cfg.ProviderID, providers.NormalizeModelID(cfg.ProviderID, providers.TypeGemini, name), metadata)
					models = append(models, name)
				}
			}
		}
		pageToken = strings.TrimSpace(payload.NextPageToken)
		if pageToken == "" {
			break
		}
	}
	if len(models) == 0 {
		return nil, errors.New("gemini: no models available")
	}
	return models, nil
}

func (r *Runtime) Generate(ctx context.Context, request providers.Request) (providers.Response, error) {
	payload := r.generatePayload(request)
	if len(payload.Contents) == 0 {
		return providers.Response{}, errors.New("gemini: no messages")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return providers.Response{}, fmt.Errorf("gemini: marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return providers.Response{}, fmt.Errorf("gemini: build request: %w", err)
	}
	if r.APIKey != "" {
		httpReq.Header.Set("x-goog-api-key", r.APIKey)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	httpRes, err := r.Client.Do(httpReq)
	if err != nil {
		return providers.Response{}, fmt.Errorf("gemini: request failed: %w", err)
	}
	defer func() { _ = httpRes.Body.Close() }()
	if httpRes.StatusCode < 200 || httpRes.StatusCode >= 300 {
		resBody, err := io.ReadAll(httpRes.Body)
		if err != nil {
			return providers.Response{}, fmt.Errorf("gemini: read response: %w", err)
		}
		return providers.Response{}, responseError(httpRes, resBody)
	}
	return r.decodeStream(ctx, httpRes.Body)
}

func (r *Runtime) generatePayload(request providers.Request) generateContentRequest {
	payload := generateContentRequest{
		Contents: make([]geminiContent, 0, len(request.Messages)),
		GenerationConfig: &generationConfig{
			MaxOutputTokens: providers.ResolveMaxOutputTokens(request.MaxOutputTokens, r.MaxOutputTokens, r.ProviderID, providers.TypeGemini, r.Model),
		},
	}
	if systemPrompt := strings.TrimSpace(request.SystemPrompt); systemPrompt != "" {
		payload.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: systemPrompt}},
		}
	}

	toolNames := map[string]string{}
	messages := request.Messages
	if !functionResponseMedia(r.Model) {
		messages = providers.ToolImagesAfterResults(messages)
	}
	for _, message := range messages {
		content := encodeMessage(message, toolNames)
		if len(content.Parts) > 0 {
			payload.Contents = appendGeminiContent(payload.Contents, content)
		}
	}

	functions := encodeTools(request.Tools)
	if len(functions) > 0 {
		payload.Tools = []geminiTool{{FunctionDeclarations: functions}}
		if request.ToolChoice == providers.ToolChoiceNone {
			payload.ToolConfig = &geminiToolConfig{FunctionCallingConfig: geminiFunctionCallingConfig{Mode: "NONE"}}
		}
	}
	return payload
}

func encodeMessage(message providers.Message, toolNames map[string]string) geminiContent {
	if len(message.ToolCalls) > 0 {
		parts := make([]geminiPart, 0, len(message.ToolCalls)+1)
		if content := strings.TrimSpace(message.Content); content != "" {
			parts = append(parts, geminiPart{Text: content})
		}
		signature := thoughtSignature(message.Reasoning)
		if signature == "" {
			// Steps saved without a signature; Gemini documents this value for them.
			signature = skipThoughtSignatureValidator
		}
		for _, toolCall := range message.ToolCalls {
			name := strings.TrimSpace(toolCall.Name)
			if name == "" {
				continue
			}
			id := strings.TrimSpace(toolCall.ID)
			if id != "" {
				toolNames[id] = name
			}
			// Gemini signs the first function call of a step.
			parts = append(parts, geminiPart{
				FunctionCall: &geminiFunctionCall{
					Name: name,
					Args: rawObject(toolCall.Arguments),
				},
				ThoughtSignature: signature,
			})
			signature = ""
		}
		return geminiContent{Role: "model", Parts: parts}
	}

	if strings.EqualFold(strings.TrimSpace(message.Role), "tool") || strings.TrimSpace(message.ToolCallID) != "" {
		name := toolNames[strings.TrimSpace(message.ToolCallID)]
		if name == "" {
			name = strings.TrimSpace(message.ToolCallID)
		}
		if name == "" {
			name = "tool_result"
		}
		key := "content"
		if message.IsError {
			key = "error"
		}
		images, omitted := functionResponseImages(message.Images)
		return geminiContent{
			Role: "user",
			Parts: []geminiPart{{
				FunctionResponse: &geminiFunctionResponse{
					Name:     name,
					Response: map[string]any{key: strings.TrimSpace(strings.TrimSpace(message.Content) + "\n" + strings.Join(omitted, "\n"))},
					Parts:    images,
				},
			}},
		}
	}

	content := strings.TrimSpace(message.Content)
	if content == "" && len(message.Images) == 0 {
		return geminiContent{}
	}
	parts := make([]geminiPart, 0, 1+len(message.Images))
	if content != "" {
		parts = append(parts, geminiPart{Text: content})
	}
	for _, image := range message.Images {
		data := strings.TrimSpace(image.DataBase64)
		if data == "" {
			continue
		}
		parts = append(parts, geminiPart{InlineData: &geminiInlineData{
			MIMEType: image.MediaType(),
			Data:     data,
		}})
	}
	if len(parts) == 0 {
		return geminiContent{}
	}
	return geminiContent{
		Role:  normalizeGeminiRole(message.Role),
		Parts: parts,
	}
}

// functionResponseMedia reports a model whose function responses carry
// images: Gemini 3 and later.
func functionResponseMedia(model string) bool {
	model = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(model), "models/"))
	version, ok := strings.CutPrefix(model, "gemini-")
	return ok && version != "" && version[0] >= '3' && version[0] <= '9'
}

// functionResponseImages are a tool result's images as function response
// parts, and a note for each Gemini does not take there (only PNG, JPEG and
// WebP).
func functionResponseImages(images []providers.ImageContent) ([]geminiFunctionResponsePart, []string) {
	var parts []geminiFunctionResponsePart
	var omitted []string
	for _, image := range images {
		data := strings.TrimSpace(image.DataBase64)
		switch mediaType := image.MediaType(); {
		case data == "":
		case mediaType == "image/png" || mediaType == "image/jpeg" || mediaType == "image/webp":
			parts = append(parts, geminiFunctionResponsePart{InlineData: &geminiInlineData{MIMEType: mediaType, Data: data}})
		default:
			omitted = append(omitted, "[image omitted: Gemini takes PNG, JPEG and WebP in tool results, not "+mediaType+"]")
		}
	}
	return parts, omitted
}

// appendGeminiContent sends all function responses of one step in one content.
func appendGeminiContent(contents []geminiContent, next geminiContent) []geminiContent {
	if n := len(contents); n > 0 && functionResponsesOnly(contents[n-1]) && functionResponsesOnly(next) {
		contents[n-1].Parts = append(contents[n-1].Parts, next.Parts...)
		return contents
	}
	return append(contents, next)
}

func functionResponsesOnly(content geminiContent) bool {
	for _, part := range content.Parts {
		if part.FunctionResponse == nil {
			return false
		}
	}
	return len(content.Parts) > 0
}

func thoughtSignature(blocks []providers.ReasoningBlock) string {
	for _, block := range blocks {
		if block.Signature != "" {
			return block.Signature
		}
	}
	return ""
}

func encodeTools(tools []providers.ToolDefinition) []geminiFunctionDeclaration {
	out := make([]geminiFunctionDeclaration, 0, len(tools))
	for _, tool := range tools {
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			continue
		}
		out = append(out, geminiFunctionDeclaration{
			Name:        name,
			Description: strings.TrimSpace(tool.Description),
			Parameters:  geminiParameters(tool.InputSchema),
		})
	}
	return out
}

// decodeStream reads streamGenerateContent SSE. The stream has no terminal event,
// so a reply is complete only once a chunk carries finishReason or blocks the prompt.
func (r *Runtime) decodeStream(ctx context.Context, body io.Reader) (providers.Response, error) {
	var parts []geminiPart
	var usage geminiUsageMetadata
	finishReason, blockReason := "", ""
	err := providers.ScanSSE(ctx, body, func(event providers.SSEEvent) error {
		var chunk generateContentResponse
		if err := json.Unmarshal([]byte(event.Data), &chunk); err != nil {
			return fmt.Errorf("gemini: decode stream chunk: %w", err)
		}
		if chunk.Error != nil {
			return streamError(chunk.Error.Code, chunk.Error.Status, chunk.Error.Message)
		}
		if chunk.UsageMetadata != (geminiUsageMetadata{}) {
			usage = chunk.UsageMetadata
		}
		if chunk.PromptFeedback.BlockReason != "" {
			blockReason = chunk.PromptFeedback.BlockReason
		}
		if len(chunk.Candidates) == 0 {
			return nil
		}
		candidate := chunk.Candidates[0]
		for _, part := range candidate.Content.Parts {
			parts = append(parts, part)
			if err := streamPart(ctx, part); err != nil {
				return err
			}
		}
		if candidate.FinishReason != "" {
			finishReason = candidate.FinishReason
		}
		return nil
	})
	if err != nil {
		return providers.Response{}, err
	}
	if blockReason != "" {
		return r.reply(nil, providers.StopContentFilter, usage)
	}
	if finishReason == "" {
		return providers.Response{}, fmt.Errorf("gemini: %w", providers.ErrIncompleteResponse)
	}
	stop, err := geminiStopReason(finishReason)
	if err != nil {
		return providers.Response{}, err
	}
	return r.reply(parts, stop, usage)
}

// streamPart forwards a streamed part: its text, its thought summary, or the
// function it calls, which Gemini sends whole.
func streamPart(ctx context.Context, part geminiPart) error {
	switch {
	case part.FunctionCall != nil:
		return providers.StreamToolCall(ctx, strings.TrimSpace(part.FunctionCall.Name))
	case part.Thought:
		return providers.StreamReasoning(ctx, part.Text)
	default:
		return providers.StreamText(ctx, part.Text)
	}
}

// streamError reports a mid-stream error chunk, classified like the HTTP
// status it carries.
func streamError(code int, status string, message string) error {
	detail := strings.Join(strings.Fields(fmt.Sprintf("stream error %d %s %s", code, status, message)), " ")
	return providers.NewStreamError("gemini", code, status, detail)
}

func (r *Runtime) reply(parts []geminiPart, stop providers.StopReason, usage geminiUsageMetadata) (providers.Response, error) {
	var text strings.Builder
	var toolCalls []providers.ToolCall
	var reasoning []providers.ReasoningBlock
	// Gemini function calls have no protocol call ID. A run may invoke the
	// same function in the same output slot on several turns; give each
	// response its own namespace so later calls cannot overwrite old results.
	responseID := rand.Text()
	for i, part := range parts {
		if !part.Thought {
			text.WriteString(part.Text)
		}
		if part.FunctionCall != nil {
			if part.ThoughtSignature != "" && len(reasoning) == 0 {
				reasoning = []providers.ReasoningBlock{{Signature: part.ThoughtSignature}}
			}
			args := part.FunctionCall.Args
			if len(args) == 0 || string(args) == "null" {
				args = json.RawMessage(`{}`)
			}
			toolCalls = append(toolCalls, providers.ToolCall{
				ID:        fmt.Sprintf("gemini_%s_%d", responseID, i),
				Name:      strings.TrimSpace(part.FunctionCall.Name),
				Arguments: args,
			})
		}
	}
	if err := providers.CheckToolCalls("gemini", toolCalls); err != nil {
		return providers.Response{}, err
	}

	reply := text.String()
	stop = providers.ResolveStopReason(stop, len(toolCalls))
	if strings.TrimSpace(reply) == "" && len(toolCalls) == 0 && !stop.AllowsEmptyReply() {
		return providers.Response{}, fmt.Errorf("gemini: %w", providers.ErrEmptyResponse)
	}
	return providers.Response{
		Text:       reply,
		Model:      r.Model,
		Provider:   providers.TypeGemini,
		ToolCalls:  toolCalls,
		Reasoning:  reasoning,
		StopReason: stop,
		Usage:      geminiUsage(usage),
	}, nil
}

// geminiStopReason maps finishReason; a malformed or unexpected function call is
// a retryable generation failure, not a reply.
func geminiStopReason(reason string) (providers.StopReason, error) {
	switch reason {
	case "MAX_TOKENS":
		return providers.StopMaxTokens, nil
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "IMAGE_SAFETY":
		return providers.StopContentFilter, nil
	case "MALFORMED_FUNCTION_CALL", "UNEXPECTED_TOOL_CALL":
		return "", fmt.Errorf("gemini: %s: %w", strings.ToLower(reason), providers.ErrMalformedToolCall)
	default:
		return providers.StopEndTurn, nil
	}
}

func modelResource(model string) string {
	model = strings.Trim(strings.TrimSpace(model), "/")
	if strings.HasPrefix(model, "models/") {
		return model
	}
	return "models/" + model
}

func normalizeGeminiRole(role string) string {
	if strings.EqualFold(strings.TrimSpace(role), "assistant") {
		return "model"
	}
	return "user"
}

func rawObject(value json.RawMessage) json.RawMessage {
	if len(value) == 0 || strings.TrimSpace(string(value)) == "" {
		return json.RawMessage(`{}`)
	}
	var decoded map[string]any
	if err := json.Unmarshal(value, &decoded); err != nil || decoded == nil {
		return json.RawMessage(`{}`)
	}
	raw, err := json.Marshal(decoded)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

func supportsGenerateContent(methods []string) bool {
	if len(methods) == 0 {
		return true
	}
	for _, method := range methods {
		if strings.EqualFold(strings.TrimSpace(method), "generateContent") {
			return true
		}
	}
	return false
}

func geminiUsage(usage geminiUsageMetadata) providers.Usage {
	if usage.PromptTokenCount == 0 && usage.CandidatesTokenCount == 0 && usage.TotalTokenCount == 0 &&
		usage.CachedContentTokenCount == 0 && usage.ThoughtsTokenCount == 0 {
		return providers.Usage{}
	}
	raw, _ := json.Marshal(usage)
	return providers.Usage{
		PromptTokens:    usage.PromptTokenCount,
		OutputTokens:    usage.CandidatesTokenCount + usage.ThoughtsTokenCount,
		CacheReadTokens: usage.CachedContentTokenCount,
		ReasoningTokens: usage.ThoughtsTokenCount,
		ProviderRaw:     raw,
	}
}

// geminiErrorMessage is the error message of a response body, or the body itself.
// responseError classifies an error response by its status name; a quota
// error's RetryInfo becomes RetryAfter when the header names no wait.
func responseError(res *http.Response, body []byte) *providers.APIError {
	var envelope geminiErrorEnvelope
	message := strings.TrimSpace(string(body))
	if err := json.Unmarshal(body, &envelope); err == nil && strings.TrimSpace(envelope.Error.Message) != "" {
		message = strings.TrimSpace(envelope.Error.Message)
	}
	apiErr := providers.NewAPIError("gemini", res.StatusCode, envelope.Error.Status, message, res.Header)
	for _, detail := range envelope.Error.Details {
		if delay := providers.ParseRetryDelay(detail.RetryDelay); delay > 0 && apiErr.RetryAfter == 0 {
			apiErr.RetryAfter = delay
		}
	}
	return apiErr
}
