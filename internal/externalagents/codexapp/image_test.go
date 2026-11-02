package codexapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/externalagents"
)

// fakeCodex writes a `codex` script that saves an image the way Codex does
// and records its arguments; fail makes it report a failed turn instead.
func fakeCodex(t *testing.T, fail bool) (binary string, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	t.Setenv("CODEX_HOME", home)
	argsFile = filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" > ` + argsFile + `
echo '{"type":"thread.started","thread_id":"t1"}'
`
	if fail {
		script += `echo '{"type":"turn.failed","error":{"message":"image generation is not available for this account"}}'
`
	} else {
		script += `mkdir -p ` + home + `/generated_images/t1
printf 'PNGDATA' > ` + home + `/generated_images/t1/exec-1.png
echo '{"type":"turn.completed"}'
`
	}
	binary = filepath.Join(dir, "codex")
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binary, argsFile
}

func TestGenerateImageReadsTheFileCodexSaved(t *testing.T) {
	binary, argsFile := fakeCodex(t, false)
	runtime := NewRuntime(RuntimeOptions{Path: binary, Enabled: true})

	data, err := runtime.GenerateImage(context.Background(), externalagents.ImageRequest{Prompt: "a fox", Size: "1024x1024", Images: []string{"/tmp/photo.jpg"}})
	if err != nil || string(data) != "PNGDATA" {
		t.Fatalf("data=%q err=%v", data, err)
	}
	args, _ := os.ReadFile(argsFile)
	for _, want := range []string{"exec\n--json\n", "--sandbox\nread-only\n", "--image\n/tmp/photo.jpg\n--\n", "Edit the first attached image", "Size: 1024x1024.", "Image: a fox"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("codex args = %q, want %q", args, want)
		}
	}
}

func TestGenerateImageReportsTheFailedTurn(t *testing.T) {
	binary, _ := fakeCodex(t, true)
	runtime := NewRuntime(RuntimeOptions{Path: binary, Enabled: true})
	if _, err := runtime.GenerateImage(context.Background(), externalagents.ImageRequest{Prompt: "a fox"}); err == nil || !strings.Contains(err.Error(), "not available for this account") {
		t.Fatalf("err = %v", err)
	}
	if _, err := NewRuntime(RuntimeOptions{Path: binary}).GenerateImage(context.Background(), externalagents.ImageRequest{Prompt: "a fox"}); err == nil {
		t.Fatal("a disabled Codex generated an image")
	}
}
