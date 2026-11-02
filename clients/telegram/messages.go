package telegram

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/controlplane"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/daemonclient"
	voicemodule "github.com/Suren878/matrixclaw/internal/modules/voice"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

const maxTelegramAudioBytes int64 = 25 << 20

// maxTelegramVideoBytes is the largest file the Bot API lets a bot download.
const maxTelegramVideoBytes int64 = 20 << 20

func (w *Worker) handleTextMessage(ctx context.Context, message *Message) error {
	if message == nil || !w.allowMessage(message) {
		return nil
	}
	if w.markMessageSeen(message) {
		return nil
	}
	if len(message.Photo) > 0 {
		return w.handlePhotoMessage(ctx, message)
	}
	if video, kind := messageVideo(message); video != nil {
		return w.handleVideoMessage(ctx, message, *video, kind)
	}
	if message.Document != nil {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(message.Document.MIMEType)), "image/") {
			return w.handleDocumentImageMessage(ctx, message)
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(message.Document.MIMEType)), "audio/") {
			return w.handleDocumentAudioMessage(ctx, message)
		}
		return w.handleDocumentMessage(ctx, message)
	}
	if message.Voice != nil {
		return w.handleVoiceMessage(ctx, message)
	}
	if message.Audio != nil {
		return w.handleAudioMessage(ctx, message)
	}
	if message.Location != nil {
		return w.handleLocationMessage(ctx, message)
	}
	if strings.TrimSpace(message.Text) == "" {
		return nil
	}
	if isInlinePlaceholderMessage(message) {
		return nil
	}

	target := targetFromMessage(message)
	text := strings.TrimSpace(message.Text)
	if handled, err := w.handleTextToSpeechCommand(ctx, target, text); handled || err != nil {
		return err
	}
	if handled, err := w.handlePendingPrompt(ctx, target, text); handled || err != nil {
		return err
	}
	if controlplane.RestartRequested(text) {
		return w.dispatchRestartCommandAndEdit(target, 0)
	}
	if isCancelRunCommand(text) && target.isChat() {
		return w.cancelSessionRun(ctx, target)
	}
	if _, _, ok := controlplane.Parse(text); ok {
		result, err := w.dispatcher(target).Handle(ctx, text)
		if err != nil {
			return w.sendText(ctx, target, fmt.Sprintf("Command failed: %v", err))
		}
		return w.renderCommandResult(ctx, target, result)
	}
	if textNeedsTelegramLocation(text) {
		if location, ok := w.freshTelegramLocation(target); ok {
			w.sendLocationLookupChatAction(ctx, target)
			return w.sendUserMessage(ctx, target, w.telegramTextWithLocationContext(ctx, text, location, true))
		}
		return w.requestTelegramLocation(ctx, target, text)
	}
	return w.sendUserMessage(ctx, target, text)
}

func (w *Worker) markMessageSeen(message *Message) bool {
	key := telegramMessageDedupKey(message)
	if key == "" {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.messages.put(key, struct{}{})
}

func telegramMessageDedupKey(message *Message) string {
	if message == nil || message.MessageID == 0 || message.Chat.ID == 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d", message.Chat.ID, message.MessageID)
}

func isInlinePlaceholderMessage(message *Message) bool {
	if message == nil {
		return false
	}
	return hasInlineCallbackMarkup(message.ReplyMarkup)
}

func hasInlineCallbackMarkup(markup *InlineKeyboardMarkup) bool {
	if markup == nil {
		return false
	}
	for _, row := range markup.InlineKeyboard {
		for _, button := range row {
			if strings.HasPrefix(strings.TrimSpace(button.CallbackData), inlineCallbackPrefix) {
				return true
			}
		}
	}
	return false
}

func (w *Worker) handleTextToSpeechCommand(ctx context.Context, target chatTarget, text string) (bool, error) {
	command, args, ok := splitTelegramCommand(text)
	if !ok || command != "tts" {
		return false, nil
	}
	if args == "" {
		return true, w.sendText(ctx, target, "Usage: /tts text to speak")
	}
	return true, w.sendSpeech(ctx, target, args)
}

func (w *Worker) handlePhotoMessage(ctx context.Context, message *Message) error {
	target := targetFromMessage(message)
	photo := largestPhoto(message.Photo)
	upload, err := w.downloadTelegramUpload(ctx, target, telegramUploadRequest{
		fileID:               photo.FileID,
		fileSize:             photo.FileSize,
		maxBytes:             maxTelegramImageBytes,
		tooLargeFormat:       "Image is too large: %d bytes",
		lookupFailedFormat:   "Telegram image lookup failed: %v",
		downloadFailedFormat: "Telegram image download failed: %v",
		inferMIMEFromPath:    true,
		fallbackMIME:         "image/jpeg",
	})
	if upload == nil || err != nil {
		return err
	}
	return w.sendImageMessage(ctx, target, strings.TrimSpace(message.Caption), upload.content, upload.name, upload.mimeType)
}

func (w *Worker) handleDocumentImageMessage(ctx context.Context, message *Message) error {
	target := targetFromMessage(message)
	doc := message.Document
	if doc == nil {
		return nil
	}
	if !providers.IsSupportedImageMIMEType(doc.MIMEType) {
		return w.handleStoredDocumentMessage(ctx, message, true)
	}
	upload, err := w.downloadTelegramUpload(ctx, target, telegramUploadRequest{
		fileID:               doc.FileID,
		fileSize:             doc.FileSize,
		fileName:             doc.FileName,
		mimeType:             doc.MIMEType,
		maxBytes:             maxTelegramImageBytes,
		tooLargeFormat:       "Image is too large: %d bytes",
		lookupFailedFormat:   "Telegram image lookup failed: %v",
		downloadFailedFormat: "Telegram image download failed: %v",
	})
	if upload == nil || err != nil {
		return err
	}
	return w.sendImageMessage(ctx, target, strings.TrimSpace(message.Caption), upload.content, upload.name, upload.mimeType)
}

func (w *Worker) handleDocumentMessage(ctx context.Context, message *Message) error {
	return w.handleStoredDocumentMessage(ctx, message, false)
}

func (w *Worker) handleStoredDocumentMessage(ctx context.Context, message *Message, unsupportedImage bool) error {
	target := targetFromMessage(message)
	doc := message.Document
	if doc == nil {
		return nil
	}
	upload, err := w.downloadTelegramUpload(ctx, target, telegramUploadRequest{
		fileID:               doc.FileID,
		fileSize:             doc.FileSize,
		fileName:             doc.FileName,
		mimeType:             doc.MIMEType,
		maxBytes:             maxTelegramStorageUploadBytes,
		tooLargeFormat:       "File is too large for storage upload: %d bytes",
		lookupFailedFormat:   "Telegram file lookup failed: %v",
		downloadFailedFormat: "Telegram file download failed: %v",
	})
	if upload == nil || err != nil {
		return err
	}
	tempPath := fmt.Sprintf("telegram/files/chat%d-%d-%s", target.chatID, time.Now().UnixNano(), safeStorageFileName(upload.name))
	entry, err := w.saveTemporaryTelegramUpload(ctx, target, tempPath, upload, []string{"telegram", "temporary"})
	if entry == nil || err != nil {
		return err
	}
	notice := fmt.Sprintf("Temporary file saved: %s\nUse /modules -> Storage -> Temporary Files to save it permanently or delete it.", entry.Path)
	if unsupportedImage {
		name := strings.TrimSpace(doc.FileName)
		if name == "" {
			name = "this file"
		}
		mimeType := strings.TrimSpace(doc.MIMEType)
		if mimeType == "" {
			mimeType = "unknown image format"
		}
		notice = fmt.Sprintf("I can't open %s as an image (%s). Supported image formats: JPEG, PNG, GIF, and WebP.\n%s", name, mimeType, notice)
	}
	return w.sendText(ctx, target, notice)
}

// messageVideo is the video a message carries and what to call it. A GIF also
// comes with a duplicate document, so videos are looked at before documents.
func messageVideo(message *Message) (*Video, string) {
	switch {
	case message.Animation != nil:
		return message.Animation, "GIF animation"
	case message.VideoNote != nil:
		return message.VideoNote, "Video note"
	case message.Video != nil:
		return message.Video, "Video"
	case message.Document != nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(message.Document.MIMEType)), "video/"):
		doc := message.Document
		return &Video{FileID: doc.FileID, FileName: doc.FileName, MIMEType: doc.MIMEType, FileSize: doc.FileSize}, "Video"
	}
	return nil, ""
}

// handleVideoMessage saves the video to temporary storage and sends the caption
// to the agent with a note naming the file, since chat models cannot watch it.
func (w *Worker) handleVideoMessage(ctx context.Context, message *Message, video Video, kind string) error {
	target := targetFromMessage(message)
	upload, err := w.downloadTelegramUpload(ctx, target, telegramUploadRequest{
		fileID:               video.FileID,
		fileSize:             video.FileSize,
		fileName:             video.FileName,
		mimeType:             video.MIMEType,
		maxBytes:             maxTelegramVideoBytes,
		tooLargeFormat:       "Video is too large: %d bytes. Telegram lets bots download files up to 20 MB.",
		lookupFailedFormat:   "Telegram video lookup failed: %v",
		downloadFailedFormat: "Telegram video download failed: %v",
		inferMIMEFromPath:    video.MIMEType == "",
		fallbackMIME:         "video/mp4",
	})
	if upload == nil || err != nil {
		return err
	}
	tempPath := fmt.Sprintf("telegram/videos/chat%d-%d-%s", target.chatID, time.Now().UnixNano(), safeStorageFileName(upload.name))
	entry, err := w.saveTemporaryTelegramUpload(ctx, target, tempPath, upload, []string{"telegram", "temporary", "video"})
	if entry == nil || err != nil {
		return err
	}
	details := fmt.Sprintf("%s, %d bytes", entry.MIMEType, entry.Size)
	if video.Duration > 0 {
		details += fmt.Sprintf(", %d s", video.Duration)
	}
	note := fmt.Sprintf("%s attached: %s (%s), saved in temporary storage. You cannot watch it, but tools that take a storage path can use it.", kind, entry.Path, details)
	return w.sendUserMessage(ctx, target, strings.TrimSpace(strings.TrimSpace(message.Caption)+"\n\n"+note))
}

func (w *Worker) handleVoiceMessage(ctx context.Context, message *Message) error {
	if message == nil || message.Voice == nil {
		return nil
	}
	voice := message.Voice
	return w.handleTelegramAudioUpload(ctx, message, telegramUploadRequest{
		fileID:               voice.FileID,
		fileSize:             voice.FileSize,
		maxBytes:             maxTelegramAudioBytes,
		tooLargeFormat:       "Voice message is too large: %d bytes",
		lookupFailedFormat:   "Telegram voice lookup failed: %v",
		downloadFailedFormat: "Telegram voice download failed: %v",
		inferMIMEFromPath:    true,
		fallbackMIME:         textutil.FirstNonEmpty(voice.MIMEType, "audio/ogg"),
	})
}

func (w *Worker) handleAudioMessage(ctx context.Context, message *Message) error {
	if message == nil || message.Audio == nil {
		return nil
	}
	audio := message.Audio
	return w.handleTelegramAudioUpload(ctx, message, telegramUploadRequest{
		fileID:               audio.FileID,
		fileSize:             audio.FileSize,
		fileName:             audio.FileName,
		mimeType:             audio.MIMEType,
		maxBytes:             maxTelegramAudioBytes,
		tooLargeFormat:       "Audio file is too large: %d bytes",
		lookupFailedFormat:   "Telegram audio lookup failed: %v",
		downloadFailedFormat: "Telegram audio download failed: %v",
		inferMIMEFromPath:    audio.MIMEType == "",
		fallbackMIME:         "audio/mpeg",
	})
}

func (w *Worker) handleDocumentAudioMessage(ctx context.Context, message *Message) error {
	target := targetFromMessage(message)
	doc := message.Document
	if doc == nil {
		return nil
	}
	upload, err := w.downloadTelegramUpload(ctx, target, telegramUploadRequest{
		fileID:               doc.FileID,
		fileSize:             doc.FileSize,
		fileName:             doc.FileName,
		mimeType:             doc.MIMEType,
		maxBytes:             maxTelegramAudioBytes,
		tooLargeFormat:       "Audio file is too large: %d bytes",
		lookupFailedFormat:   "Telegram audio lookup failed: %v",
		downloadFailedFormat: "Telegram audio download failed: %v",
	})
	if upload == nil || err != nil {
		return err
	}
	return w.transcribeAndSendUserMessage(ctx, target, upload)
}

func (w *Worker) handleLocationMessage(ctx context.Context, message *Message) error {
	if message == nil || message.Location == nil {
		return nil
	}
	target := targetFromMessage(message)
	w.rememberTelegramLocation(target, *message.Location)
	if pending, ok := w.takePendingLocationRequest(target); ok {
		w.sendLocationLookupChatAction(ctx, target)
		return w.sendUserMessage(ctx, target, w.telegramTextWithLocationContext(ctx, pending.Text, *message.Location, textNeedsTelegramLocation(pending.Text)))
	}
	w.sendLocationLookupChatAction(ctx, target)
	return w.sendUserMessage(ctx, target, w.telegramTextWithLocationContext(ctx, "", *message.Location, false))
}

func (w *Worker) sendLocationLookupChatAction(ctx context.Context, target chatTarget) {
	w.sendTypingChatAction(ctx, target, "location lookup")
}

func (w *Worker) sendTypingChatAction(ctx context.Context, target chatTarget, label string) {
	if target.chatID == 0 {
		return
	}
	if err := w.api.SendChatAction(ctx, SendChatActionRequest{
		ChatID: target.chatID,
		Action: "typing",
	}); err != nil && ctx.Err() == nil {
		log.Printf("telegram: %s typing indicator failed: %v", label, err)
	}
}

func (w *Worker) handleTelegramAudioUpload(ctx context.Context, message *Message, req telegramUploadRequest) error {
	target := targetFromMessage(message)
	upload, err := w.downloadTelegramUpload(ctx, target, req)
	if upload == nil || err != nil {
		return err
	}
	return w.transcribeAndSendUserMessage(ctx, target, upload)
}

func (w *Worker) transcribeAndSendUserMessage(ctx context.Context, target chatTarget, upload *telegramUpload) error {
	if upload == nil || len(upload.content) == 0 {
		return nil
	}
	w.sendTypingChatAction(ctx, target, "speech to text")
	result, err := w.daemon(target.externalKey).SpeechToText(ctx, voicemodule.NewSpeechToTextRequest(upload.content, upload.name, upload.mimeType))
	if err != nil {
		return w.sendText(ctx, target, fmt.Sprintf("Speech to text failed: %v", err))
	}
	text := strings.TrimSpace(result.Text)
	if text == "" {
		return w.sendText(ctx, target, "Speech to text returned empty text.")
	}
	if err := w.sendText(ctx, target, "Transcribed: "+text); err != nil {
		return err
	}
	return w.sendUserMessage(ctx, target, text)
}

func (w *Worker) sendSpeech(ctx context.Context, target chatTarget, text string) error {
	if target.isGuest() {
		return w.sendText(ctx, target, "Guest mode supports text answers only.")
	}
	if err := w.api.SendChatAction(ctx, SendChatActionRequest{
		ChatID: target.chatID,
		Action: "upload_voice",
	}); err != nil {
		log.Printf("telegram: upload_voice indicator failed: %v", err)
	}
	response, err := w.daemon(target.externalKey).TextToSpeech(ctx, voicemodule.TextToSpeechRequest{Text: text})
	if err != nil {
		return w.sendText(ctx, target, fmt.Sprintf("Text to speech failed: %v", err))
	}
	if _, err := w.sendGeneratedSpeech(ctx, target, response); err != nil {
		return err
	}
	return nil
}

func (w *Worker) sendGeneratedSpeech(ctx context.Context, target chatTarget, response voicemodule.TextToSpeechResponse) (SentMessage, error) {
	payload, err := generatedSpeechPayload(response)
	if err != nil {
		return SentMessage{}, w.sendText(ctx, target, err.Error())
	}
	var sent SentMessage
	if useTelegramVoiceUpload(payload.fileName, payload.mimeType) {
		req := SendVoiceRequest{
			ChatID:   target.chatID,
			Voice:    payload.content,
			FileName: payload.fileName,
			MIMEType: payload.mimeType,
		}
		sent, err = w.api.SendVoice(ctx, req)
	} else {
		req := SendAudioRequest{
			ChatID:   target.chatID,
			Audio:    payload.content,
			FileName: payload.fileName,
			MIMEType: payload.mimeType,
		}
		sent, err = w.api.SendAudio(ctx, req)
	}
	if err != nil {
		log.Printf("telegram: send generated speech failed chat=%d file=%s mime=%s bytes=%d: %v", target.chatID, payload.fileName, payload.mimeType, len(payload.content), err)
		return SentMessage{}, err
	}
	log.Printf("telegram: sent generated speech chat=%d message=%d file=%s mime=%s bytes=%d", target.chatID, sent.MessageID, payload.fileName, payload.mimeType, len(payload.content))
	w.saveGeneratedSpeechToStorage(ctx, target, response, payload.content)
	return sent, nil
}

type telegramSpeechPayload struct {
	content  []byte
	fileName string
	mimeType string
}

func generatedSpeechPayload(response voicemodule.TextToSpeechResponse) (telegramSpeechPayload, error) {
	content, err := response.ContentBytes()
	if err != nil {
		return telegramSpeechPayload{}, fmt.Errorf("text to speech returned invalid audio: %w", err)
	}
	if len(content) == 0 {
		return telegramSpeechPayload{}, fmt.Errorf("text to speech returned empty audio")
	}
	if int64(len(content)) > maxTelegramAudioBytes {
		return telegramSpeechPayload{}, fmt.Errorf("generated audio is too large: %d bytes", len(content))
	}
	return telegramSpeechPayload{
		content:  content,
		fileName: textutil.FirstNonEmpty(response.FileName, "matrixclaw-tts.mp3"),
		mimeType: textutil.FirstNonEmpty(response.MIMEType, "audio/mpeg"),
	}, nil
}

func (w *Worker) editInlineGeneratedSpeech(ctx context.Context, target chatTarget, uploadTarget chatTarget, response voicemodule.TextToSpeechResponse, caption string) (SentMessage, error) {
	inlineMessageID := strings.TrimSpace(target.inlineMessageID)
	if inlineMessageID == "" {
		return SentMessage{}, fmt.Errorf("inline text to speech delivery missing inline_message_id")
	}
	if uploadTarget.chatID == 0 {
		return SentMessage{}, fmt.Errorf("inline text to speech delivery missing private upload chat")
	}
	payload, err := generatedSpeechPayload(response)
	if err != nil {
		return SentMessage{}, err
	}
	if useTelegramVoiceUpload(payload.fileName, payload.mimeType) {
		return SentMessage{}, fmt.Errorf("inline text to speech delivery requires MP3/M4A audio, got %s", payload.mimeType)
	}
	sent, err := w.api.SendAudio(ctx, SendAudioRequest{
		ChatID:              uploadTarget.chatID,
		Audio:               payload.content,
		FileName:            payload.fileName,
		MIMEType:            payload.mimeType,
		DisableNotification: true,
	})
	if err != nil {
		log.Printf("telegram: inline speech upload failed chat=%d file=%s mime=%s bytes=%d: %v", uploadTarget.chatID, payload.fileName, payload.mimeType, len(payload.content), err)
		return SentMessage{}, err
	}
	if sent.MessageID > 0 {
		defer func() {
			if err := w.api.DeleteMessage(ctx, DeleteMessageRequest{ChatID: uploadTarget.chatID, MessageID: sent.MessageID}); err != nil {
				log.Printf("telegram: inline speech upload cleanup failed chat=%d message=%d: %v", uploadTarget.chatID, sent.MessageID, err)
			}
		}()
	}
	fileID := ""
	if sent.Audio != nil {
		fileID = strings.TrimSpace(sent.Audio.FileID)
	}
	if fileID == "" {
		return SentMessage{}, fmt.Errorf("telegram sendAudio did not return audio file_id")
	}
	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(payload.fileName), filepath.Ext(payload.fileName)))
	if title == "" || title == "." {
		title = "Matrixclaw TTS"
	}
	if err := w.editTelegramMessageMedia(ctx, EditMessageMediaRequest{
		InlineMessageID: inlineMessageID,
		Media: InputMediaAudio{
			Type:    "audio",
			Media:   fileID,
			Caption: telegramDocumentCaption(caption),
			Title:   title,
		},
	}); err != nil {
		log.Printf("telegram: inline speech media edit failed inline_message_id=%s file=%s mime=%s bytes=%d: %v", inlineMessageID, payload.fileName, payload.mimeType, len(payload.content), err)
		return SentMessage{}, err
	}
	log.Printf("telegram: edited inline message with generated speech inline_message_id=%s file=%s mime=%s bytes=%d", inlineMessageID, payload.fileName, payload.mimeType, len(payload.content))
	w.saveGeneratedSpeechToStorage(ctx, uploadTarget, response, payload.content)
	return SentMessage{Audio: &Audio{FileID: fileID}}, nil
}

func useTelegramVoiceUpload(fileName string, mimeType string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	name := strings.ToLower(strings.TrimSpace(fileName))
	return strings.Contains(mimeType, "ogg") || strings.Contains(mimeType, "opus") || strings.HasSuffix(name, ".ogg") || strings.HasSuffix(name, ".opus")
}

func (w *Worker) saveGeneratedSpeechToStorage(ctx context.Context, target chatTarget, response voicemodule.TextToSpeechResponse, content []byte) {
	name := safeStorageFileName(textutil.FirstNonEmpty(response.FileName, "matrixclaw-tts.mp3"))
	if name == "" {
		name = "matrixclaw-tts.mp3"
	}
	mimeType := textutil.FirstNonEmpty(response.MIMEType, "audio/mpeg")
	storagePath := fmt.Sprintf("telegram/audio/chat%d-%d-%s", target.chatID, time.Now().UnixNano(), name)
	if _, err := w.daemon(target.externalKey).SaveStorageFile(ctx, storagePath, content, name, []string{"telegram", "generated", "audio", "tts"}, mimeType); err != nil {
		log.Printf("telegram: save generated speech to storage failed: %v", err)
	}
}

func (w *Worker) sendUserMessage(ctx context.Context, target chatTarget, text string) error {
	return w.sendUserMessageParts(ctx, target, text, nil)
}

func (w *Worker) sendImageMessage(ctx context.Context, target chatTarget, caption string, content []byte, name string, mimeType string) error {
	if len(content) > maxTelegramImageBytes {
		return w.sendText(ctx, target, fmt.Sprintf("Image is too large: %d bytes", len(content)))
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "image/jpeg"
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "image"
	}
	tempPath := fmt.Sprintf("telegram/images/chat%d-%d-%s", target.chatID, time.Now().UnixNano(), safeStorageFileName(name))
	entry, err := w.saveTemporaryTelegramUpload(ctx, target, tempPath, &telegramUpload{
		content:  content,
		name:     name,
		mimeType: mimeType,
	}, []string{"telegram", "temporary", "image"})
	if entry == nil || err != nil {
		return err
	}
	text := strings.TrimSpace(caption)
	if text == "" {
		text = "Describe this image."
	}
	parts := []transcript.MessagePart{
		{Kind: transcript.MessagePartKindText, Text: &transcript.TextPart{Text: text}},
		{Kind: transcript.MessagePartKindImage, Image: &transcript.ImagePart{
			MIMEType:    entry.MIMEType,
			Name:        entry.Title,
			StoragePath: entry.Path,
			Temporary:   true,
			Size:        entry.Size,
		}},
	}
	return w.sendUserMessageParts(ctx, target, text, parts)
}

type telegramUploadRequest struct {
	fileID               string
	fileSize             int64
	fileName             string
	mimeType             string
	maxBytes             int64
	tooLargeFormat       string
	lookupFailedFormat   string
	downloadFailedFormat string
	inferMIMEFromPath    bool
	fallbackMIME         string
}

type telegramUpload struct {
	content  []byte
	name     string
	mimeType string
}

type savedTelegramUpload struct {
	Path     string
	Title    string
	MIMEType string
	Size     int64
}

func (w *Worker) downloadTelegramUpload(ctx context.Context, target chatTarget, req telegramUploadRequest) (*telegramUpload, error) {
	fileID := strings.TrimSpace(req.fileID)
	if fileID == "" {
		return nil, nil
	}
	if req.maxBytes > 0 && req.fileSize > req.maxBytes {
		return nil, w.sendText(ctx, target, fmt.Sprintf(req.tooLargeFormat, req.fileSize))
	}
	file, err := w.api.GetFile(ctx, req.fileID)
	if err != nil {
		return nil, w.sendText(ctx, target, fmt.Sprintf(req.lookupFailedFormat, err))
	}
	if req.maxBytes > 0 && file.FileSize > req.maxBytes {
		return nil, w.sendText(ctx, target, fmt.Sprintf(req.tooLargeFormat, file.FileSize))
	}
	content, err := w.api.DownloadFile(ctx, file.FilePath)
	if err != nil {
		return nil, w.sendText(ctx, target, fmt.Sprintf(req.downloadFailedFormat, err))
	}
	if req.maxBytes > 0 && int64(len(content)) > req.maxBytes {
		return nil, w.sendText(ctx, target, fmt.Sprintf(req.tooLargeFormat, len(content)))
	}
	name := strings.TrimSpace(req.fileName)
	if name == "" {
		name = filepath.Base(file.FilePath)
	}
	mimeType := req.mimeType
	if req.inferMIMEFromPath {
		mimeType = mimeTypeFromPath(file.FilePath, req.fallbackMIME)
	}
	return &telegramUpload{
		content:  content,
		name:     name,
		mimeType: mimeType,
	}, nil
}

func (w *Worker) saveTemporaryTelegramUpload(ctx context.Context, target chatTarget, tempPath string, upload *telegramUpload, tags []string) (*savedTelegramUpload, error) {
	entry, err := w.daemon(target.externalKey).SaveTemporaryStorageFile(ctx, tempPath, upload.content, upload.name, tags, upload.mimeType)
	if err != nil {
		return nil, w.sendText(ctx, target, fmt.Sprintf("Storage upload failed: %v", err))
	}
	return &savedTelegramUpload{
		Path:     entry.Path,
		Title:    entry.Title,
		MIMEType: entry.MIMEType,
		Size:     entry.Size,
	}, nil
}

func (w *Worker) sendUserMessageParts(ctx context.Context, target chatTarget, text string, parts []transcript.MessagePart) error {
	daemon := w.daemonFor(target, target.externalKey)
	if target.isChat() {
		w.sendTypingChatAction(ctx, target, "message")
	}

	result, err := daemon.Send(ctx, core.HandleMessageInput{
		Text:            text,
		Parts:           parts,
		DeliveryAddress: encodeDeliveryAddress(deliveryAddressFromTarget(target, 0)),
		ReplyOnce:       target.repliesOnce(),
	})
	if err != nil {
		if daemonclient.IsAPIStatus(err, http.StatusConflict) {
			return w.handleSessionSelectionRequired(ctx, target)
		}
		if daemonclient.IsAPIStatus(err, http.StatusForbidden) {
			return w.sendText(ctx, target, "Only the owner can use a session that runs tools without asking (external agent or full_auto). Choose or create another session.")
		}
		return w.sendText(ctx, target, fmt.Sprintf("Request failed: %v", err))
	}
	runID := result.Run.ID
	if result.Status == core.AcceptRunStatusSteered && result.Input != nil {
		// The running task reads the message; its answer is delivered here too.
		if err := w.sendText(ctx, target, "Sent to the running task."); err != nil {
			return err
		}
		runID = result.Input.TargetRunID
	}
	if err := w.deliverPendingRun(ctx, target, result.SessionID, runID); err != nil && ctx.Err() == nil {
		log.Printf("telegram: run delivery lookup failed: %v", err)
	}
	return nil
}

func largestPhoto(photos []PhotoSize) PhotoSize {
	var best PhotoSize
	bestArea := -1
	for _, photo := range photos {
		area := photo.Width * photo.Height
		if area > bestArea {
			best = photo
			bestArea = area
		}
	}
	return best
}

func mimeTypeFromPath(path string, fallback string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return fallback
	}
}

func telegramLocationPrompt(location Location) string {
	text := fmt.Sprintf(
		"User shared a Telegram location.\nLatitude: %.6f\nLongitude: %.6f\nMap: https://maps.google.com/?q=%.6f,%.6f",
		location.Latitude,
		location.Longitude,
		location.Latitude,
		location.Longitude,
	)
	if location.HorizontalAccuracy > 0 {
		text += fmt.Sprintf("\nHorizontal accuracy: %.0f meters", location.HorizontalAccuracy)
	} else {
		text += "\nHorizontal accuracy: not provided by Telegram"
	}
	if location.LivePeriod > 0 {
		text += fmt.Sprintf("\nLive period: %d seconds", location.LivePeriod)
	}
	text += "\nLocation guidance: Treat the latitude/longitude as authoritative. Do not substitute a different district, street, or city unless a reverse-geocoding or map source verifies it for these exact coordinates. If local search results are not clearly tied to these coordinates, say that reliable nearby results were not found instead of guessing."
	return text
}

func splitTelegramCommand(text string) (string, string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	text = strings.TrimPrefix(text, "/")
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return "", "", false
	}
	command := parts[0]
	if idx := strings.IndexByte(command, '@'); idx >= 0 {
		command = command[:idx]
	}
	args := ""
	if len(parts) > 1 {
		args = strings.TrimSpace(text[len(parts[0]):])
	}
	return strings.ToLower(strings.TrimSpace(command)), args, true
}

func (w *Worker) handleSessionSelectionRequired(ctx context.Context, target chatTarget) error {
	daemon := w.daemon(target.externalKey)
	sessions, err := daemon.ListSessions(ctx)
	if err != nil {
		return w.sendText(ctx, target, fmt.Sprintf("Load sessions failed: %v", err))
	}
	if len(sessions) == 0 {
		result, err := w.dispatcher(target).Handle(ctx, controlplane.CommandText(controlplane.CommandNewSession))
		if err != nil {
			return w.sendText(ctx, target, fmt.Sprintf("Create session failed: %v", err))
		}
		return w.renderCommandResult(ctx, target, withSessionSelectionPrompt(result))
	}
	result, err := w.dispatcher(target).Handle(ctx, controlplane.CommandText(controlplane.CommandSessions))
	if err != nil {
		return w.sendText(ctx, target, fmt.Sprintf("Load sessions failed: %v", err))
	}
	return w.renderCommandResult(ctx, target, withSessionSelectionPrompt(result))
}

func withSessionSelectionPrompt(result controlplane.Result) controlplane.Result {
	message := "Choose a session or create a new one, then send your message again."
	picker, ok := result.Screen.(controlplane.PickerData)
	if !ok {
		result.Screen = controlplane.TextData{Text: message}
		return result
	}
	picker.Title = message + "\n\n" + textutil.FirstNonEmpty(picker.Title, "Sessions")
	result.Screen = picker
	return result
}
