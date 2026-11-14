package agentcontext

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

const maxProviderImageBytes int64 = 8 * 1024 * 1024

// errImageTooLarge is an image over maxProviderImageBytes; the model is told
// instead of the run failing.
var errImageTooLarge = errors.New("image is too large")

// Identity is the Provider and Model a runtime stamps on its replies; signed or
// encrypted reasoning is replayed only to the same pair.
type Identity struct {
	Provider string
	Model    string
}

// Conversation converts history into provider messages, pairing every tool call
// with its result; signed reasoning is kept only for target. Stored images come
// from images.
func Conversation(ctx context.Context, history []transcript.Message, images *ImageCache, allowImageInput bool, target Identity) ([]providers.Message, error) {
	images.begin()
	entries, err := convertProviderConversationHistory(ctx, history, images, allowImageInput, target)
	images.sweep()
	if err != nil {
		return nil, err
	}
	toolResults := collectProviderToolResults(entries)
	deferred := deferredToolCallIDs(history)

	conversation := make([]providers.Message, 0, len(entries))
	for i := 0; i < len(entries); i++ {
		if isToolStepStart(entries[i]) {
			step, next := collectToolStep(entries, i)
			if len(step.ToolCalls) > 0 {
				conversation = append(conversation, step)
				conversation = appendProviderToolResults(conversation, step.ToolCalls, toolResults, deferred)
				i = next - 1
				continue
			}
		}
		for _, providerMessage := range entries[i].messages {
			if !isPairedToolResultMessage(providerMessage) {
				conversation = append(conversation, providerMessage)
			}
		}
	}
	return conversation, nil
}

type providerConversationEntry struct {
	source   transcript.Message
	messages []providers.Message
}

// isToolStepStart: a model response that called tools starts with its saved
// reply (finish reason tool_calls) or, for calls journaled without such a
// reply, with its first call.
func isToolStepStart(entry providerConversationEntry) bool {
	return isToolStepReply(entry.source) || (len(entry.messages) == 1 && len(entry.messages[0].ToolCalls) > 0)
}

func isToolStepReply(message transcript.Message) bool {
	if message.Role != transcript.MessageRoleAssistant {
		return false
	}
	for _, part := range message.Parts {
		if part.Finish != nil && part.Finish.Reason == transcript.FinishReasonToolCalls {
			return true
		}
	}
	return false
}

// collectToolStep merges one model response (its reply, reasoning and every call
// it made) into one assistant message; results are paired after it in call order.
// Without a reply, a step ends at its first result, so separate responses stay apart.
func collectToolStep(entries []providerConversationEntry, start int) (providers.Message, int) {
	step := providers.Message{Role: string(transcript.MessageRoleAssistant)}
	var parts []transcript.MessagePart
	hasReply := isToolStepReply(entries[start].source)
	i := start
collect:
	for ; i < len(entries); i++ {
		entry := entries[i]
		switch {
		case i == start:
			if len(entry.messages) == 1 {
				step.Content = entry.messages[0].Content
				step.Images = entry.messages[0].Images
				step.ToolCalls = append(step.ToolCalls, entry.messages[0].ToolCalls...)
			}
		case hasReply && len(entry.messages) == 1 && isPairedToolResultMessage(entry.messages[0]):
			continue
		case len(entry.messages) == 1 && isAdditionalBatchableToolCallMessage(entry.messages[0]):
			step.ToolCalls = append(step.ToolCalls, entry.messages[0].ToolCalls...)
		default:
			break collect
		}
		parts = append(parts, entry.source.Parts...)
	}
	step.ReasoningContent = messageReasoningContent(parts)
	step.Reasoning = messageReasoningBlocks(parts)
	return step, i
}

func convertProviderConversationHistory(ctx context.Context, history []transcript.Message, images *ImageCache, allowImageInput bool, target Identity) ([]providerConversationEntry, error) {
	entries := make([]providerConversationEntry, 0, len(history))
	for _, message := range history {
		if transcript.HasFinishReason(message, transcript.FinishReasonDaemonRestart) {
			continue
		}
		message = withoutForeignSignedReasoning(message, target)
		providerMessages, err := toProviderMessages(ctx, message, images, allowImageInput)
		if err != nil {
			return nil, err
		}
		entries = append(entries, providerConversationEntry{source: message, messages: providerMessages})
	}
	return entries, nil
}

func collectProviderToolResults(entries []providerConversationEntry) map[string]providers.Message {
	toolResults := make(map[string]providers.Message)
	for _, entry := range entries {
		for _, providerMessage := range entry.messages {
			if !isPairedToolResultMessage(providerMessage) {
				continue
			}
			toolCallID := strings.TrimSpace(providerMessage.ToolCallID)
			if _, exists := toolResults[toolCallID]; exists {
				continue
			}
			toolResults[toolCallID] = providerMessage
		}
	}
	return toolResults
}

func isPairedToolResultMessage(message providers.Message) bool {
	return strings.TrimSpace(message.Role) == string(transcript.MessageRoleTool) && strings.TrimSpace(message.ToolCallID) != ""
}

func isToolCallOnlyProviderMessage(message providers.Message) bool {
	return len(message.ToolCalls) > 0 && strings.TrimSpace(message.Content) == ""
}

func isAdditionalBatchableToolCallMessage(message providers.Message) bool {
	return strings.TrimSpace(message.Role) == string(transcript.MessageRoleAssistant) && isToolCallOnlyProviderMessage(message)
}

// deferredToolCallIDs lists the calls held back behind an approval barrier.
func deferredToolCallIDs(history []transcript.Message) map[string]bool {
	deferred := map[string]bool{}
	for _, message := range history {
		for _, part := range message.Parts {
			if part.ToolCall != nil && part.ToolCall.Deferred {
				deferred[strings.TrimSpace(part.ToolCall.ID)] = true
			}
		}
	}
	return deferred
}

// appendProviderToolResults pairs each call with its result; a call left without
// one gets a closing error: one held back behind a barrier never ran.
func appendProviderToolResults(conversation []providers.Message, toolCalls []providers.ToolCall, toolResults map[string]providers.Message, deferred map[string]bool) []providers.Message {
	for _, toolCall := range toolCalls {
		toolCallID := strings.TrimSpace(toolCall.ID)
		if toolCallID == "" {
			continue
		}
		if toolResult, ok := toolResults[toolCallID]; ok {
			conversation = append(conversation, toolResult)
			delete(toolResults, toolCallID)
			continue
		}
		content := "Tool execution failed before completion."
		if deferred[toolCallID] {
			content = "Not run: the run was canceled."
		}
		conversation = append(conversation, providers.Message{Role: string(transcript.MessageRoleTool), ToolCallID: toolCallID, Content: content, IsError: true})
	}
	return conversation
}

// engineNoteMessage is the user text the model reads for an engine note; other
// system rows never reach the model.
func engineNoteMessage(message transcript.Message) (providers.Message, bool) {
	content := strings.TrimSpace(message.Content)
	if !message.Origin.IsEngine() || content == "" {
		return providers.Message{}, false
	}
	return providers.Message{Role: string(transcript.MessageRoleUser), Content: content}, true
}

// TextOnlyConversation renders history as plain text for models without tool calling.
func TextOnlyConversation(history []transcript.Message) []providers.Message {
	conversation := make([]providers.Message, 0, len(history))
	for _, message := range history {
		if transcript.HasFinishReason(message, transcript.FinishReasonDaemonRestart) {
			continue
		}
		if message.Role == transcript.MessageRoleSystem {
			if note, ok := engineNoteMessage(message); ok {
				conversation = append(conversation, note)
			}
			continue
		}
		role := string(message.Role)
		content := textOnlyProviderContent(message)
		if strings.TrimSpace(content) == "" {
			continue
		}
		if message.Role == transcript.MessageRoleTool {
			role = string(transcript.MessageRoleUser)
		}
		conversation = append(conversation, providers.Message{
			Role:    role,
			Content: content,
		})
	}
	return conversation
}

func textOnlyProviderContent(message transcript.Message) string {
	var values []string
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value != "" {
			values = append(values, value)
		}
	}

	hasToolPart := false
	for _, part := range message.Parts {
		if part.ToolCall != nil || part.ToolResult != nil {
			hasToolPart = true
			break
		}
	}
	if !hasToolPart {
		if message.Role == transcript.MessageRoleTool {
			if content := strings.TrimSpace(message.Content); content != "" {
				add("Previous tool result:\n" + content)
			}
		} else {
			add(message.Content)
		}
		if strings.TrimSpace(message.Content) == "" {
			for _, part := range message.Parts {
				if part.Text != nil {
					add(part.Text.Text)
				}
				if part.Image != nil {
					add("Attached image: " + imagePartLabel(*part.Image))
				}
				if part.File != nil {
					add("Attached file: " + filePartLabel(*part.File))
				}
			}
		}
		return strings.Join(values, "\n\n")
	}

	if message.Role != transcript.MessageRoleTool {
		add(message.Content)
	}
	for _, part := range message.Parts {
		if part.ToolCall != nil {
			add(formatToolCallAsText(*part.ToolCall))
		}
		if part.ToolResult != nil {
			add(formatToolResultAsText(*part.ToolResult, message.Content))
		}
	}
	return strings.Join(values, "\n\n")
}

func formatToolCallAsText(part transcript.ToolCallPart) string {
	name := strings.TrimSpace(part.Name)
	if name == "" {
		name = "unknown"
	}
	input := strings.TrimSpace(part.Input)
	if input == "" {
		return "Previous tool call: " + name
	}
	return "Previous tool call: " + name + "\nInput:\n" + input
}

func formatToolResultAsText(part transcript.ToolResultPart, fallbackContent string) string {
	name := strings.TrimSpace(part.Name)
	if name == "" {
		name = "unknown"
	}
	content := strings.TrimSpace(part.Content)
	if content == "" {
		content = strings.TrimSpace(fallbackContent)
	}
	if content == "" {
		content = "(empty result)"
	}
	return "Previous tool result from " + name + ":\n" + content
}

func toProviderMessages(ctx context.Context, message transcript.Message, images *ImageCache, allowImageInput bool) ([]providers.Message, error) {
	if message.Role == transcript.MessageRoleSystem {
		if note, ok := engineNoteMessage(message); ok {
			return []providers.Message{note}, nil
		}
		return nil, nil
	}
	if len(message.Parts) == 0 {
		if strings.TrimSpace(message.Content) == "" {
			return nil, nil
		}
		return []providers.Message{{Role: string(message.Role), Content: message.Content}}, nil
	}
	calls := toolCalls(message.Parts)
	if result, ok := toolResultMessage(message); ok && len(calls) == 0 {
		content, sent, err := attachedContent(ctx, message, result.Content, images, allowImageInput)
		if err != nil {
			return nil, err
		}
		result.Content, result.Images = content, sent
		return []providers.Message{result}, nil
	}
	content, sent, err := attachedContent(ctx, message, message.Content, images, allowImageInput)
	if err != nil {
		return nil, err
	}
	if len(calls) == 0 && strings.TrimSpace(content) == "" && len(sent) == 0 {
		return nil, nil
	}
	return []providers.Message{{
		Role:             string(message.Role),
		Content:          content,
		ReasoningContent: messageReasoningContent(message.Parts),
		Reasoning:        messageReasoningBlocks(message.Parts),
		Images:           sent,
		ToolCalls:        calls,
	}}, nil
}

// attachedContent is text with references to the message's images and files
// and notes on the images not sent, and the images the model receives.
func attachedContent(ctx context.Context, message transcript.Message, text string, images *ImageCache, allowImageInput bool) (string, []providers.ImageContent, error) {
	var attached []transcript.ImagePart
	var files []transcript.FilePart
	var sent []providers.ImageContent
	var warnings []string
	for _, part := range message.Parts {
		if part.File != nil {
			files = append(files, *part.File)
			continue
		}
		if part.Image == nil {
			continue
		}
		imagePart := *part.Image
		attached = append(attached, imagePart)
		// A format no provider takes is not read: an expired temporary SVG in the
		// history must not fail every later run.
		if strings.TrimSpace(imagePart.MIMEType) != "" && !providers.IsSupportedImageMIMEType(imagePart.MIMEType) {
			continue
		}
		if !allowImageInput {
			warnings = append(warnings, unsupportedModelImageWarning(imagePart))
			continue
		}
		image, err := images.content(ctx, imagePart)
		if errors.Is(err, ErrAttachmentUnavailable) {
			warnings = append(warnings, unavailableImageWarning(imagePart))
			continue
		}
		if errors.Is(err, errImageTooLarge) {
			warnings = append(warnings, "- "+imagePartLabel(imagePart)+": too large to show to you; tools that take its path can still use it")
			continue
		}
		if err != nil {
			return "", nil, err
		}
		if strings.TrimSpace(image.DataBase64) != "" && providers.IsSupportedImageMIMEType(image.MIMEType) {
			sent = append(sent, image)
		}
	}
	content := messageContentWithAttachmentRefs(text, attached, files)
	return messageContentWithAttachmentWarnings(content, warnings), sent, nil
}

func toolCalls(parts []transcript.MessagePart) []providers.ToolCall {
	var calls []providers.ToolCall
	for _, part := range parts {
		if part.ToolCall != nil {
			calls = append(calls, providers.ToolCall{
				ID:        strings.TrimSpace(part.ToolCall.ID),
				Name:      strings.TrimSpace(part.ToolCall.Name),
				Arguments: []byte(strings.TrimSpace(part.ToolCall.Input)),
			})
		}
	}
	return calls
}

// toolResultMessage is the message's first tool result as the model reads it.
func toolResultMessage(message transcript.Message) (providers.Message, bool) {
	for _, part := range message.Parts {
		if part.ToolResult == nil {
			continue
		}
		content := part.ToolResult.Content
		if strings.TrimSpace(content) == "" {
			content = message.Content
		}
		if strings.TrimSpace(content) == "" {
			content = "(empty result)"
		}
		return providers.Message{
			Role:       string(message.Role),
			Content:    content,
			ToolCallID: strings.TrimSpace(part.ToolResult.ToolCallID),
			IsError:    part.ToolResult.IsError(),
		}, true
	}
	return providers.Message{}, false
}

func unsupportedModelImageWarning(part transcript.ImagePart) string {
	return "Image attachment " + imagePartLabel(part) + " is not shown to you because the selected model does not support image input; the file is still in storage, and tools that take its path can use it."
}

func messageReasoningContent(parts []transcript.MessagePart) *string {
	var values []string
	for _, part := range parts {
		if part.Reasoning == nil || isSignedReasoning(*part.Reasoning) {
			continue
		}
		values = append(values, part.Reasoning.Text)
	}
	if len(values) == 0 {
		return nil
	}
	value := strings.Join(values, "\n")
	return &value
}

// messageReasoningBlocks returns reasoning the provider signed or encrypted; it
// goes back unchanged, unlike plain reasoning_content text.
func messageReasoningBlocks(parts []transcript.MessagePart) []providers.ReasoningBlock {
	var blocks []providers.ReasoningBlock
	for _, part := range parts {
		if part.Reasoning != nil && isSignedReasoning(*part.Reasoning) {
			blocks = append(blocks, providers.ReasoningBlock{Text: part.Reasoning.Text, Signature: part.Reasoning.Signature, RedactedData: part.Reasoning.RedactedData})
		}
	}
	return blocks
}

func isSignedReasoning(part transcript.ReasoningPart) bool {
	return part.Signature != "" || part.RedactedData != ""
}

// withoutForeignSignedReasoning drops signed or encrypted reasoning another
// provider or model produced; the target would reject it. Plain text stays.
func withoutForeignSignedReasoning(message transcript.Message, target Identity) transcript.Message {
	if strings.TrimSpace(message.Provider) == strings.TrimSpace(target.Provider) && strings.TrimSpace(message.Model) == strings.TrimSpace(target.Model) {
		return message
	}
	return withoutSignedReasoning(message)
}

// WithoutSignedReasoning drops the signed or encrypted reasoning of messages up
// to throughSeq, which was signed over a history since edited; plain reasoning
// stays. messages itself is not changed.
func WithoutSignedReasoning(messages []transcript.Message, throughSeq int64) []transcript.Message {
	if throughSeq == 0 {
		return messages
	}
	out := make([]transcript.Message, len(messages))
	for i, message := range messages {
		if message.Seq <= throughSeq {
			message = withoutSignedReasoning(message)
		}
		out[i] = message
	}
	return out
}

func withoutSignedReasoning(message transcript.Message) transcript.Message {
	parts := make([]transcript.MessagePart, 0, len(message.Parts))
	for _, part := range message.Parts {
		if part.Reasoning == nil || !isSignedReasoning(*part.Reasoning) {
			parts = append(parts, part)
		}
	}
	message.Parts = parts
	return message
}

func imagePartLabel(part transcript.ImagePart) string {
	name := strings.TrimSpace(part.Name)
	mimeType := strings.TrimSpace(part.MIMEType)
	storagePath := strings.TrimSpace(part.StoragePath)
	if storagePath != "" {
		location := "storage_path=" + storagePath
		if part.Temporary {
			location = "temp_path=" + storagePath
		}
		if name != "" && mimeType != "" {
			return name + " (" + mimeType + ", " + location + ")"
		}
		if name != "" {
			return name + " (" + location + ")"
		}
		if mimeType != "" {
			return mimeType + " (" + location + ")"
		}
		return location
	}
	switch {
	case name != "" && mimeType != "":
		return name + " (" + mimeType + ")"
	case name != "":
		return name
	case mimeType != "":
		return mimeType
	default:
		return "image"
	}
}

func filePartLabel(part transcript.FilePart) string {
	return imagePartLabel(transcript.ImagePart{Name: part.Name, MIMEType: part.MIMEType, StoragePath: part.StoragePath, Temporary: part.Temporary})
}

// ImageCache keeps the images one run's requests sent, read and encoded once
// instead of for every request; a build forgets the images it no longer sends.
// A nil cache reads nothing, so only inline images can be sent.
type ImageCache struct {
	reader  AttachmentReader
	encoded map[imageKey]encodedImage
	sent    map[imageKey]bool
}

type imageKey struct {
	path      string
	temporary bool
}

type encodedImage struct {
	data AttachmentData
	b64  string
	err  error
}

// NewImageCache returns an empty cache over reader.
func NewImageCache(reader AttachmentReader) *ImageCache {
	return &ImageCache{reader: reader, encoded: map[imageKey]encodedImage{}, sent: map[imageKey]bool{}}
}

func (c *ImageCache) begin() {
	if c != nil {
		c.sent = map[imageKey]bool{}
	}
}

// sweep forgets the images the build that just ended did not send.
func (c *ImageCache) sweep() {
	if c == nil {
		return
	}
	for key := range c.encoded {
		if !c.sent[key] {
			delete(c.encoded, key)
		}
	}
}

// content is part as a provider image, its data read from storage unless the
// part carries it inline; an unavailable attachment stays unavailable.
func (c *ImageCache) content(ctx context.Context, part transcript.ImagePart) (providers.ImageContent, error) {
	image := providers.ImageContent{
		MIMEType:    strings.TrimSpace(part.MIMEType),
		DataBase64:  strings.TrimSpace(part.DataBase64),
		Name:        strings.TrimSpace(part.Name),
		StoragePath: strings.TrimSpace(part.StoragePath),
		Temporary:   part.Temporary,
		Size:        part.Size,
	}
	if image.DataBase64 != "" || image.StoragePath == "" {
		return image, nil
	}
	if c == nil || c.reader == nil {
		return image, fmt.Errorf("read image attachment %s: attachment storage is not configured", image.StoragePath)
	}
	key := imageKey{path: image.StoragePath, temporary: image.Temporary}
	encoded, ok := c.encoded[key]
	if !ok {
		encoded = c.read(ctx, key)
		if encoded.err != nil && !errors.Is(encoded.err, ErrAttachmentUnavailable) && !errors.Is(encoded.err, errImageTooLarge) {
			return image, encoded.err
		}
		c.encoded[key] = encoded
	}
	c.sent[key] = true
	if encoded.err != nil {
		return image, encoded.err
	}
	image.MIMEType = cmp.Or(image.MIMEType, strings.TrimSpace(encoded.data.MIMEType))
	image.Name = cmp.Or(image.Name, strings.TrimSpace(encoded.data.Name))
	image.Size = cmp.Or(image.Size, encoded.data.Size)
	image.DataBase64 = encoded.b64
	return image, nil
}

func (c *ImageCache) read(ctx context.Context, key imageKey) encodedImage {
	data, err := c.reader.ReadAttachment(ctx, key.path, key.temporary, maxProviderImageBytes)
	if err != nil {
		return encodedImage{err: fmt.Errorf("read image attachment %s: %w", key.path, err)}
	}
	if int64(len(data.Data)) > maxProviderImageBytes {
		return encodedImage{err: fmt.Errorf("read image attachment %s: %w: %d bytes exceeds %d", key.path, errImageTooLarge, len(data.Data), maxProviderImageBytes)}
	}
	b64 := base64.StdEncoding.EncodeToString(data.Data)
	data.Data = nil
	return encodedImage{data: data, b64: b64}
}

func messageContentWithAttachmentRefs(content string, images []transcript.ImagePart, files []transcript.FilePart) string {
	content = strings.TrimSpace(content)
	var refs []string
	for _, image := range images {
		if ref := attachmentRef("image", image.StoragePath, image.Temporary, image.Name, image.MIMEType, image.Size); ref != "" {
			refs = append(refs, ref)
		}
	}
	for _, file := range files {
		if ref := attachmentRef("file", file.StoragePath, file.Temporary, file.Name, file.MIMEType, file.Size); ref != "" {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return content
	}
	header := "Attached files:"
	if len(files) > 0 {
		header = "Attached files (storage_read reads text, PDF, Word, Excel and PowerPoint files by these paths; other tools that take a storage path accept them too):"
	}
	block := header + "\n" + strings.Join(refs, "\n")
	if content == "" {
		return block
	}
	return content + "\n\n" + block
}

func attachmentRef(kind string, path string, temporary bool, name string, mimeType string, size int64) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	key := "storage_path"
	if temporary {
		key = "temp_path"
	}
	fields := []string{key + "=" + quoteAttachmentValue(path)}
	if name = strings.TrimSpace(name); name != "" {
		fields = append(fields, "name="+quoteAttachmentValue(name))
	}
	if mimeType = strings.TrimSpace(mimeType); mimeType != "" {
		fields = append(fields, "mime_type="+quoteAttachmentValue(mimeType))
	}
	if size > 0 {
		fields = append(fields, fmt.Sprintf("size=%d", size))
	}
	return "- kind=" + kind + " " + strings.Join(fields, " ")
}

func unavailableImageWarning(image transcript.ImagePart) string {
	return "- " + imagePartLabel(image) + ": file is no longer available in storage"
}

func messageContentWithAttachmentWarnings(content string, warnings []string) string {
	if len(warnings) == 0 {
		return strings.TrimSpace(content)
	}
	block := "Attachment notes:\n" + strings.Join(warnings, "\n")
	if content = strings.TrimSpace(content); content == "" {
		return block
	}
	return content + "\n\n" + block
}

func quoteAttachmentValue(value string) string {
	return fmt.Sprintf("%q", strings.TrimSpace(value))
}
