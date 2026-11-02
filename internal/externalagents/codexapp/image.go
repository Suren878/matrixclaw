package codexapp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Suren878/matrixclaw/internal/externalagents"
	"github.com/Suren878/matrixclaw/internal/procsup"
	"github.com/Suren878/matrixclaw/internal/textutil"
)

const (
	maxImageBytes    int64 = 50 << 20
	imageInstruction       = "Generate exactly one image with your image generation tool. " +
		"Do not create, change or delete files, and run no commands other than reading your imagegen skill. " +
		"When the image is done, reply with only the word done."
)

var _ externalagents.ImageGenerator = (*Runtime)(nil)

// GenerateImage runs one `codex exec` turn that draws with Codex's own image
// generation tool and returns the file Codex saves under
// $CODEX_HOME/generated_images/<thread id>/. Images go in with --image, so the
// turn can edit them.
func (r *Runtime) GenerateImage(ctx context.Context, req externalagents.ImageRequest) ([]byte, error) {
	if !r.enabled {
		return nil, errors.New("codex is disabled in /modules agents")
	}
	binary, _, err := r.binary.Probe(ctx)
	if err != nil {
		return nil, fmt.Errorf("codex binary not found: %w", err)
	}
	dir, err := os.MkdirTemp("", "matrixclaw-codex-image-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	prompt := imageInstruction
	if len(req.Images) > 0 {
		prompt += " Edit the first attached image; any others are references."
	}
	if size := strings.TrimSpace(req.Size); size != "" && size != "auto" {
		prompt += " Size: " + size + "."
	}
	prompt += "\n\nImage: " + strings.TrimSpace(req.Prompt)
	args := []string{"exec", "--json", "--skip-git-repo-check", "--sandbox", "read-only", "--cd", dir}
	for _, image := range req.Images {
		args = append(args, "--image", image)
	}
	args = append(args, "--", prompt)

	cmd := exec.CommandContext(ctx, binary, args...)
	procsup.Prepare(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	threadID, failure := readExecEvents(&stdout)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if threadID == "" {
		return nil, fmt.Errorf("codex exec: %s", textutil.FirstNonEmpty(failure, lastLine(stderr.String()), errorText(runErr), "no thread started"))
	}
	data, err := newestFile(filepath.Join(codexHome(), "generated_images", threadID))
	if err != nil {
		return nil, fmt.Errorf("codex drew no image: %s", textutil.FirstNonEmpty(failure, errorText(runErr), err.Error()))
	}
	return data, nil
}

// readExecEvents reads `codex exec --json` output: the thread id and the
// last failure it reports.
func readExecEvents(r io.Reader) (threadID string, failure string) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	for scanner.Scan() {
		var event struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
			Message  string `json:"message"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		switch event.Type {
		case "thread.started":
			threadID = event.ThreadID
		case "turn.failed":
			if event.Error != nil {
				failure = event.Error.Message
			}
		case "error":
			failure = event.Message
		}
	}
	return threadID, strings.TrimSpace(failure)
}

// newestFile reads the most recently written file in dir.
func newestFile(dir string) ([]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var newest os.FileInfo
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if newest == nil || info.ModTime().After(newest.ModTime()) {
			newest = info
		}
	}
	switch {
	case newest == nil:
		return nil, fmt.Errorf("%s holds no file", dir)
	case newest.Size() > maxImageBytes:
		return nil, fmt.Errorf("image is larger than %d bytes", maxImageBytes)
	}
	return os.ReadFile(filepath.Join(dir, newest.Name()))
}

// codexHome is where the Codex CLI keeps its state: $CODEX_HOME, else ~/.codex.
func codexHome() string {
	if home := strings.TrimSpace(os.Getenv("CODEX_HOME")); home != "" {
		return home
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
