package core_test

import (
	"context"
	"encoding/base64"
	"sync"
	"testing"

	agentcontext "github.com/Suren878/matrixclaw/internal/agent/context"
	"github.com/Suren878/matrixclaw/internal/core"
	localstorage "github.com/Suren878/matrixclaw/internal/modules/storage"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// memoryAttachments is temporary storage in memory.
type memoryAttachments struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (m *memoryAttachments) SaveTemporary(path string, content []byte, title string, _ []string, mimeType string) (localstorage.TempEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[path] = content
	return localstorage.TempEntry{Path: path, Title: title, MIMEType: mimeType, Size: int64(len(content))}, nil
}

func (m *memoryAttachments) ReadAttachment(_ context.Context, path string, temporary bool, _ int64) (agentcontext.AttachmentData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.files[path]
	if !ok || !temporary {
		return agentcontext.AttachmentData{}, agentcontext.ErrAttachmentUnavailable
	}
	return agentcontext.AttachmentData{Data: data, MIMEType: "image/png", Size: int64(len(data))}, nil
}

// screenshotTool returns a PNG inline, as an MCP server does.
type screenshotTool struct{ png []byte }

func (screenshotTool) Spec() tools.Spec { return recoveryToolSpec("screenshot", tools.EffectReadOnly) }
func (s screenshotTool) Execute(context.Context, tools.Call) (tools.Result, error) {
	return tools.Result{Content: "Took a screenshot.", Images: []transcript.ImagePart{{MIMEType: "image/png", DataBase64: base64.StdEncoding.EncodeToString(s.png), Size: int64(len(s.png))}}}, nil
}

func TestAToolImageIsKeptInStorageAndStillReachesTheModel(t *testing.T) {
	t.Parallel()
	png := []byte("\x89PNG\r\n\x1a\nscreenshot")
	attachments := &memoryAttachments{files: map[string][]byte{}}
	app, db, _, dir := permissionCore(t, core.Config{Attachments: attachments, ToolImages: attachments})
	app.SetTools(tools.NewRegistry(screenshotTool{png: png}))
	var sent []providers.ImageContent
	calls := 0
	app.SetSessionLLMs(recoveryLLMs{runtime: visionRuntime{generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		if calls++; calls == 1 {
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-shot", Name: "screenshot", Arguments: []byte(`{}`)}}}, nil
		}
		for _, message := range request.Messages {
			sent = append(sent, message.Images...)
		}
		return providers.Response{Text: "Done."}, nil
	})}})
	session := permissionSession(t, db, "session_shot", dir, core.PermissionModeDefault, "")
	run := acceptRun(t, db, session, "shot")

	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}

	if len(sent) != 1 || sent[0].DataBase64 != base64.StdEncoding.EncodeToString(png) {
		t.Fatalf("images sent = %+v", sent)
	}
	messages, err := db.ListMessages(context.Background(), session.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var stored []transcript.ImagePart
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Image != nil {
				stored = append(stored, *part.Image)
			}
		}
	}
	if len(stored) != 1 || stored[0].DataBase64 != "" || !stored[0].Temporary || string(attachments.files[stored[0].StoragePath]) != string(png) {
		t.Fatalf("stored images = %+v", stored)
	}
}
