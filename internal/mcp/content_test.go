package mcp

import (
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestImagesInAToolResultReachTheModelAndOtherMediaIsSummarized(t *testing.T) {
	content, images := ResultContent(&sdk.CallToolResult{Content: []sdk.Content{
		&sdk.TextContent{Text: "Screenshot of the page"},
		&sdk.ImageContent{MIMEType: "image/png", Data: []byte("png")},
		&sdk.AudioContent{MIMEType: "audio/wav", Data: []byte("wave")},
	}})
	if content != "Screenshot of the page\n\n<audio mime=audio/wav bytes=4>" {
		t.Fatalf("content = %q", content)
	}
	if len(images) != 1 || images[0].MIMEType != "image/png" || images[0].DataBase64 != "cG5n" {
		t.Fatalf("images = %+v", images)
	}
}
