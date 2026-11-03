package telegram

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/transcript"
)

// maxTelegramDownloadBytes is the largest file the Bot API lets a bot download.
const maxTelegramDownloadBytes int64 = 20 << 20

// telegramAttachment is one file a message carries, as Telegram describes it.
type telegramAttachment struct {
	fileID   string
	fileName string
	mimeType string
	fileSize int64
	// kind names it in messages to the user: "Photo", "Video", "File", ...
	kind string
	// folder is where it goes in temporary storage, under telegram/.
	folder string
	// image says to show it to the model; a photo or a picture sent as a file.
	image bool
	// note is text sent with it, for a sticker its emoji.
	note string
}

// messageAttachments are the files a message carries that go to the agent as
// files or pictures; voice, audio and locations go their own ways.
func messageAttachments(message *Message) []telegramAttachment {
	if message == nil {
		return nil
	}
	switch {
	case len(message.Photo) > 0:
		photo := largestPhoto(message.Photo)
		return []telegramAttachment{{fileID: photo.FileID, fileSize: photo.FileSize, kind: "Photo", folder: "images", image: true}}
	case message.Sticker != nil:
		return []telegramAttachment{stickerAttachment(*message.Sticker)}
	case message.Animation != nil:
		// A GIF also comes with a duplicate document, so it is looked at first.
		return []telegramAttachment{videoAttachment(*message.Animation, "GIF animation")}
	case message.VideoNote != nil:
		return []telegramAttachment{videoAttachment(*message.VideoNote, "Video note")}
	case message.Video != nil:
		return []telegramAttachment{videoAttachment(*message.Video, "Video")}
	case message.Document != nil:
		doc := message.Document
		mimeType := strings.ToLower(strings.TrimSpace(doc.MIMEType))
		switch {
		case strings.HasPrefix(mimeType, "audio/"):
			return nil
		case strings.HasPrefix(mimeType, "video/"):
			return []telegramAttachment{videoAttachment(Video{FileID: doc.FileID, FileName: doc.FileName, MIMEType: doc.MIMEType, FileSize: doc.FileSize}, "Video")}
		case strings.HasPrefix(mimeType, "image/"):
			return []telegramAttachment{{fileID: doc.FileID, fileName: doc.FileName, mimeType: doc.MIMEType, fileSize: doc.FileSize, kind: "Image", folder: "images", image: true}}
		}
		return []telegramAttachment{{fileID: doc.FileID, fileName: doc.FileName, mimeType: doc.MIMEType, fileSize: doc.FileSize, kind: "File", folder: "files"}}
	}
	return nil
}

func videoAttachment(video Video, kind string) telegramAttachment {
	return telegramAttachment{fileID: video.FileID, fileName: video.FileName, mimeType: cmp.Or(strings.TrimSpace(video.MIMEType), "video/mp4"), fileSize: video.FileSize, kind: kind, folder: "videos"}
}

// stickerAttachment is a still sticker as a picture; an animated or video one
// is a file the model can only know by its emoji.
func stickerAttachment(sticker Sticker) telegramAttachment {
	note := strings.TrimSpace("Sticker " + sticker.Emoji)
	if sticker.IsAnimated || sticker.IsVideo {
		return telegramAttachment{fileID: sticker.FileID, fileSize: sticker.FileSize, kind: "Sticker", folder: "stickers", note: note}
	}
	return telegramAttachment{fileID: sticker.FileID, mimeType: "image/webp", fileSize: sticker.FileSize, kind: "Sticker", folder: "stickers", image: true, note: note}
}

// downloadAttachments saves the attachments to temporary storage and returns
// them as message parts with the notes they come with. One that fails is
// told to the user and left out.
func (w *Worker) downloadAttachments(ctx context.Context, target chatTarget, attachments []telegramAttachment) ([]transcript.MessagePart, []string, error) {
	var parts []transcript.MessagePart
	var notes []string
	for _, attachment := range attachments {
		if attachment.note != "" {
			notes = append(notes, attachment.note)
		}
		if !attachment.image && attachment.kind == "Sticker" {
			continue
		}
		saved, err := w.downloadAttachment(ctx, target, attachment)
		if err != nil {
			return nil, nil, err
		}
		parts = append(parts, saved...)
	}
	return parts, notes, nil
}

func (w *Worker) downloadAttachment(ctx context.Context, target chatTarget, attachment telegramAttachment) ([]transcript.MessagePart, error) {
	upload, err := w.downloadTelegramUpload(ctx, target, telegramUploadRequest{
		fileID:               attachment.fileID,
		fileSize:             attachment.fileSize,
		fileName:             attachment.fileName,
		mimeType:             attachment.mimeType,
		maxBytes:             maxTelegramDownloadBytes,
		tooLargeFormat:       attachment.kind + " is too large: %d bytes. Telegram lets bots download files up to 20 MB.",
		lookupFailedFormat:   "Telegram " + strings.ToLower(attachment.kind) + " lookup failed: %v",
		downloadFailedFormat: "Telegram " + strings.ToLower(attachment.kind) + " download failed: %v",
		inferMIMEFromPath:    attachment.mimeType == "",
		fallbackMIME:         "application/octet-stream",
	})
	if upload == nil || err != nil {
		return nil, err
	}
	if !attachment.image {
		file, err := w.saveAttachment(ctx, target, attachment.folder, upload)
		if file == nil || err != nil {
			return nil, err
		}
		return []transcript.MessagePart{filePart(*file)}, nil
	}
	fitted, fitErr := fitImage(upload.content)
	if errors.Is(fitErr, errImageFormat) {
		// HEIC, SVG and the like: the agent gets the file to handle with tools.
		file, err := w.saveAttachment(ctx, target, "files", upload)
		if file == nil || err != nil {
			return nil, err
		}
		return []transcript.MessagePart{filePart(*file)}, nil
	}
	if fitErr != nil {
		return nil, w.sendText(ctx, target, fmt.Sprintf("Image could not be processed: %v", fitErr))
	}
	if !fitted.changed {
		upload.mimeType = fitted.mimeType
		image, err := w.saveAttachment(ctx, target, attachment.folder, upload)
		if image == nil || err != nil {
			return nil, err
		}
		return []transcript.MessagePart{imagePart(*image)}, nil
	}
	// A converted or scaled-down picture is shown; the original is kept for
	// tools, at full size and in its own format.
	original, err := w.saveAttachment(ctx, target, "files", upload)
	if original == nil || err != nil {
		return nil, err
	}
	shown, err := w.saveAttachment(ctx, target, attachment.folder, &telegramUpload{
		content:  fitted.content,
		name:     strings.TrimSuffix(upload.name, filepath.Ext(upload.name)) + fittedImageExt(fitted.mimeType),
		mimeType: fitted.mimeType,
	})
	if shown == nil || err != nil {
		return nil, err
	}
	return []transcript.MessagePart{imagePart(*shown), filePart(*original)}, nil
}

func fittedImageExt(mimeType string) string {
	if mimeType == fittedImageMIMEPNG {
		return ".png"
	}
	return ".jpg"
}

func (w *Worker) saveAttachment(ctx context.Context, target chatTarget, folder string, upload *telegramUpload) (*savedTelegramUpload, error) {
	tempPath := fmt.Sprintf("telegram/%s/chat%d-%d-%s", folder, target.chatID, time.Now().UnixNano(), safeStorageFileName(upload.name))
	return w.saveTemporaryTelegramUpload(ctx, target, tempPath, upload, []string{"telegram", "temporary", folder})
}

func imagePart(saved savedTelegramUpload) transcript.MessagePart {
	return transcript.MessagePart{Kind: transcript.MessagePartKindImage, Image: &transcript.ImagePart{
		MIMEType:    saved.MIMEType,
		Name:        saved.Title,
		StoragePath: saved.Path,
		Temporary:   true,
		Size:        saved.Size,
	}}
}

func filePart(saved savedTelegramUpload) transcript.MessagePart {
	return transcript.MessagePart{Kind: transcript.MessagePartKindFile, File: &transcript.FilePart{
		MIMEType:    saved.MIMEType,
		Name:        saved.Title,
		StoragePath: saved.Path,
		Temporary:   true,
		Size:        saved.Size,
	}}
}

// handleAlbum sends the photos and files sent together as one message, with
// the caption one of them carries.
func (w *Worker) handleAlbum(ctx context.Context, messages []*Message) error {
	if !w.allowMessage(messages[0]) {
		return nil
	}
	var caption string
	var attachments []telegramAttachment
	for _, message := range messages {
		if w.markMessageSeen(message) {
			continue
		}
		caption = cmp.Or(caption, strings.TrimSpace(message.Caption))
		attachments = append(attachments, messageAttachments(message)...)
	}
	if len(attachments) == 0 {
		return nil
	}
	return w.sendAttachmentsMessage(ctx, targetFromMessage(messages[0]), caption, attachments)
}

// sendAttachmentsMessage sends text with the attachments of one message or an
// album. Pictures without a word get asked about; files speak for themselves.
func (w *Worker) sendAttachmentsMessage(ctx context.Context, target chatTarget, text string, attachments []telegramAttachment) error {
	parts, notes, err := w.downloadAttachments(ctx, target, attachments)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(strings.Join(append([]string{strings.TrimSpace(text)}, notes...), "\n"))
	if len(parts) == 0 {
		if text == "" || len(notes) == 0 {
			return nil
		}
		return w.sendUserMessage(ctx, target, text)
	}
	if text == "" && onlyPictures(attachments) {
		text = "Describe this image."
		if len(attachments) > 1 {
			text = "Describe these images."
		}
	}
	if text != "" {
		parts = append([]transcript.MessagePart{{Kind: transcript.MessagePartKindText, Text: &transcript.TextPart{Text: text}}}, parts...)
	}
	return w.sendUserMessageParts(ctx, target, text, parts)
}

func onlyPictures(attachments []telegramAttachment) bool {
	for _, attachment := range attachments {
		if !attachment.image {
			return false
		}
	}
	return true
}
