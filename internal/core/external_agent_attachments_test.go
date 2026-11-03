package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/Suren878/matrixclaw/internal/agent/context"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// localFiles reads attachments from dir, where storage paths lie flat.
type localFiles struct{ dir string }

func (f localFiles) ReadAttachment(context.Context, string, bool, int64) (agentcontext.AttachmentData, error) {
	return agentcontext.AttachmentData{}, agentcontext.ErrAttachmentUnavailable
}

func (f localFiles) LocalPath(path string, _ bool) string {
	return filepath.Join(f.dir, filepath.Base(path))
}

func TestExternalAgentGetsTheAttachedFilesByLocalPath(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"photo.jpg", "report.pdf"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := &Core{attachments: localFiles{dir: dir}}
	files, notes := c.externalAttachmentFiles(transcript.Message{Parts: []transcript.MessagePart{
		{Kind: transcript.MessagePartKindImage, Image: &transcript.ImagePart{StoragePath: "telegram/images/photo.jpg", MIMEType: "image/jpeg", Temporary: true}},
		{Kind: transcript.MessagePartKindFile, File: &transcript.FilePart{StoragePath: "telegram/files/report.pdf", Name: "report.pdf", MIMEType: "application/pdf", Temporary: true}},
		{Kind: transcript.MessagePartKindFile, File: &transcript.FilePart{StoragePath: "telegram/files/gone.txt", Name: "gone.txt", Temporary: true}},
	}})
	if len(files) != 2 || !files[0].Image || files[0].Path != filepath.Join(dir, "photo.jpg") || files[1].Image || files[1].Path != filepath.Join(dir, "report.pdf") {
		t.Fatalf("files = %+v, want the photo shown and the report as a file", files)
	}
	for _, want := range []string{filepath.Join(dir, "report.pdf") + " (report.pdf, application/pdf)", "- gone.txt: no longer available"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes = %q, want %q", notes, want)
		}
	}
}
