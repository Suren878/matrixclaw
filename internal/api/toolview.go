package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/aymanbagabas/go-udiff"

	"github.com/Suren878/matrixclaw/internal/toolview"
)

const toolViewJSONBodyLimitBytes int64 = 8 << 20

// toolViewRequest names tool calls to present: a call's input and, once it
// ran, its result's metadata. An approval sends its params as both.
type toolViewRequest struct {
	Calls []struct {
		Name     string          `json:"name"`
		Input    string          `json:"input"`
		Metadata json.RawMessage `json:"metadata,omitempty"`
	} `json:"calls"`
}

type toolViewResponse struct {
	Calls []toolViewCall `json:"calls"`
}

// toolViewCall is toolview.Describe of a call and, for a file-changing tool,
// toolview.FileChangeOf with each file's change as diff hunks.
type toolViewCall struct {
	Title      string          `json:"title"`
	Verb       string          `json:"verb"`
	Detail     string          `json:"detail,omitempty"`
	Params     []toolViewParam `json:"params,omitempty"`
	Known      bool            `json:"known"`
	FileChange *toolViewChange `json:"file_change,omitempty"`
}

type toolViewParam struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type toolViewChange struct {
	Paths     []string       `json:"paths"`
	Edits     int            `json:"edits,omitempty"`
	Done      bool           `json:"done"`
	Additions int            `json:"additions"`
	Removals  int            `json:"removals"`
	Files     []toolViewFile `json:"files,omitempty"`
}

type toolViewFile struct {
	Path      string         `json:"path"`
	MovedFrom string         `json:"moved_from,omitempty"`
	Additions int            `json:"additions"`
	Removals  int            `json:"removals"`
	Hunks     []toolViewHunk `json:"hunks"`
}

type toolViewHunk struct {
	FromLine int            `json:"from_line"`
	ToLine   int            `json:"to_line"`
	Lines    []toolViewLine `json:"lines"`
}

// toolViewLine is one diff line; Kind is equal, insert or delete.
type toolViewLine struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// handleToolView presents tool calls the way the terminal and Telegram do, so
// clients outside Go need no copy of internal/toolview.
func (s *Server) handleToolView(w http.ResponseWriter, r *http.Request) {
	var req toolViewRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	response := toolViewResponse{Calls: make([]toolViewCall, 0, len(req.Calls))}
	for _, call := range req.Calls {
		described := toolview.Describe(call.Name, call.Input)
		view := toolViewCall{Title: described.Title, Verb: described.Verb, Detail: described.Detail, Known: described.Known}
		for _, param := range described.Params {
			view.Params = append(view.Params, toolViewParam{Key: param.Key, Value: param.Value})
		}
		if change, ok := toolview.FileChangeOf(call.Name, call.Input, string(call.Metadata)); ok {
			view.FileChange = fileChangeView(change)
		}
		response.Calls = append(response.Calls, view)
	}
	writeJSON(w, http.StatusOK, response)
}

func fileChangeView(change toolview.FileChange) *toolViewChange {
	view := &toolViewChange{Paths: change.Paths, Edits: change.Edits, Done: change.Done, Additions: change.Additions, Removals: change.Removals}
	for _, file := range change.Files {
		diff, err := udiff.ToUnifiedDiff(file.Path, file.Path, file.OldContent, udiff.Lines(file.OldContent, file.NewContent), udiff.DefaultContextLines)
		hunks := []toolViewHunk{}
		if err == nil {
			for _, hunk := range diff.Hunks {
				lines := make([]toolViewLine, 0, len(hunk.Lines))
				for _, line := range hunk.Lines {
					lines = append(lines, toolViewLine{Kind: line.Kind.String(), Text: strings.TrimSuffix(line.Content, "\n")})
				}
				hunks = append(hunks, toolViewHunk{FromLine: hunk.FromLine, ToLine: hunk.ToLine, Lines: lines})
			}
		}
		view.Files = append(view.Files, toolViewFile{Path: file.Path, MovedFrom: file.MovedFrom, Additions: file.Additions, Removals: file.Removals, Hunks: hunks})
	}
	return view
}
