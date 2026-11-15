package providers

import (
	"encoding/base64"
	"net/http"
	"strings"
)

// IsSupportedImageMIMEType reports whether image data can be sent inline to every
// image-capable provider. Other image/* files (for example SVG) stay attachment
// references only.
func IsSupportedImageMIMEType(mimeType string) bool {
	switch bareMediaType(mimeType) {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

// ImageExtension is the file extension of an image of mimeType; PNG when
// the type is not a supported one.
func ImageExtension(mimeType string) string {
	switch bareMediaType(mimeType) {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}

// MediaType is the image's MIME type without parameters. When none is given
// it is read from the data's magic bytes, else image/jpeg.
func (img ImageContent) MediaType() string {
	if mediaType := bareMediaType(img.MIMEType); mediaType != "" {
		return mediaType
	}
	head := strings.TrimSpace(img.DataBase64)
	head = head[:min(len(head), 64)]
	raw, _ := base64.StdEncoding.DecodeString(head[:len(head)/4*4])
	if sniffed := http.DetectContentType(raw); IsSupportedImageMIMEType(sniffed) {
		return sniffed
	}
	return "image/jpeg"
}

// DataURL is the image as a data: URL.
func (img ImageContent) DataURL() string {
	return "data:" + img.MediaType() + ";base64," + strings.TrimSpace(img.DataBase64)
}

func bareMediaType(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = strings.TrimSpace(mimeType[:index])
	}
	return mimeType
}

// ToolImagesAfterResults moves the images of tool results into one user
// message after the results of their step, for APIs whose tool results carry
// text only. messages itself is not changed.
func ToolImagesAfterResults(messages []Message) []Message {
	out := make([]Message, 0, len(messages))
	var pending []ImageContent
	flush := func() {
		if len(pending) > 0 {
			out = append(out, Message{Role: "user", Content: "Images from the tool results above:", Images: pending})
			pending = nil
		}
	}
	for _, message := range messages {
		isResult := strings.EqualFold(strings.TrimSpace(message.Role), "tool")
		if !isResult {
			flush()
		}
		if isResult && len(message.Images) > 0 {
			pending = append(pending, message.Images...)
			message.Images = nil
		}
		out = append(out, message)
	}
	flush()
	return out
}
