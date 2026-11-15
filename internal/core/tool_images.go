package core

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	localstorage "github.com/Suren878/matrixclaw/internal/modules/storage"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// ToolImageStore keeps the images tool results return in temporary storage,
// where attached images lie too.
type ToolImageStore interface {
	SaveTemporary(path string, content []byte, title string, tags []string, mimeType string) (localstorage.TempEntry, error)
}

// keepToolImages moves the inline images of a tool result to temporary
// storage, so the transcript refers to them by path; an image that cannot be
// kept is dropped with a line in the result saying so.
func (c *Core) keepToolImages(call tools.Call, toolName string, result tools.Result) tools.Result {
	if len(result.Images) == 0 {
		return result
	}
	images := make([]transcript.ImagePart, 0, len(result.Images))
	var dropped []string
	for i, image := range result.Images {
		if image.DataBase64 == "" {
			images = append(images, image)
			continue
		}
		kept, err := c.keepToolImage(call, toolName, i, image)
		if err != nil {
			dropped = append(dropped, fmt.Sprintf("An image the tool returned was not kept: %v.", err))
			continue
		}
		images = append(images, kept)
	}
	result.Images = images
	if len(dropped) > 0 {
		result.Content = strings.TrimSpace(result.Content + "\n\n" + strings.Join(dropped, "\n"))
	}
	return result
}

func (c *Core) keepToolImage(call tools.Call, toolName string, index int, image transcript.ImagePart) (transcript.ImagePart, error) {
	if c.toolImages == nil {
		return transcript.ImagePart{}, errors.New("attachment storage is not configured")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(image.DataBase64))
	if err != nil {
		return transcript.ImagePart{}, fmt.Errorf("decode image: %w", err)
	}
	path := fmt.Sprintf("tool-images/%s/%s-%d%s", call.SessionID, c.newID("img"), index+1, providers.ImageExtension(image.MIMEType))
	title := strings.TrimSpace(image.Name)
	if title == "" {
		title = fmt.Sprintf("%s image %d", toolName, index+1)
	}
	entry, err := c.toolImages.SaveTemporary(path, data, title, []string{"tool", toolName}, image.MIMEType)
	if err != nil {
		return transcript.ImagePart{}, err
	}
	return transcript.ImagePart{MIMEType: image.MIMEType, Name: entry.Title, StoragePath: entry.Path, Temporary: true, Size: entry.Size}, nil
}
