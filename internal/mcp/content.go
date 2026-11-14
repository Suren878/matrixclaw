package mcp

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// ResultContent is a tool result as the model reads it: its text, and its
// images in a format models take; other media is summarized in the text.
func ResultContent(result *sdk.CallToolResult) (string, []transcript.ImagePart) {
	if result == nil {
		return "", nil
	}
	var images []transcript.ImagePart
	parts := make([]string, 0, len(result.Content)+1)
	for _, content := range result.Content {
		switch value := content.(type) {
		case *sdk.TextContent:
			if text := strings.TrimSpace(value.Text); text != "" {
				parts = append(parts, text)
			}
		case *sdk.ImageContent:
			if len(value.Data) > 0 && providers.IsSupportedImageMIMEType(value.MIMEType) {
				images = append(images, transcript.ImagePart{MIMEType: value.MIMEType, DataBase64: base64.StdEncoding.EncodeToString(value.Data), Size: int64(len(value.Data))})
				continue
			}
			parts = append(parts, mediaSummary("image", value.MIMEType, value.Data))
		case *sdk.AudioContent:
			parts = append(parts, mediaSummary("audio", value.MIMEType, value.Data))
		default:
			raw, err := json.Marshal(value)
			if err == nil && len(raw) > 0 && string(raw) != "null" {
				parts = append(parts, string(raw))
			}
		}
	}
	if result.StructuredContent != nil {
		raw, err := json.MarshalIndent(result.StructuredContent, "", "  ")
		if err == nil && len(raw) > 0 && string(raw) != "null" {
			parts = append(parts, string(raw))
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n")), images
}

// mediaSummary stands in for media the model is not shown; data is decoded.
func mediaSummary(kind string, mimeType string, data []byte) string {
	if len(data) == 0 {
		return "<" + kind + ">"
	}
	if strings.TrimSpace(mimeType) == "" {
		return "<" + kind + " bytes=" + itoa(len(data)) + ">"
	}
	return "<" + kind + " mime=" + strings.TrimSpace(mimeType) + " bytes=" + itoa(len(data)) + ">"
}

func itoa(value int) string {
	return strconv.Itoa(value)
}
