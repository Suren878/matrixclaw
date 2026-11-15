package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
)

func TestToolViewPresentsCallsAndTheirFileChangesAsDiffHunks(t *testing.T) {
	server, _ := newAPITestServer(t)
	body := `{"calls":[
		{"name":"bash","input":"{\"command\":\"go   test ./...\"}"},
		{"name":"edit","input":"{\"file_path\":\"a.go\"}","metadata":{"file_path":"a.go","old_content":"one\ntwo\n","new_content":"one\n2\n","additions":1,"removals":1}},
		{"name":"write","input":"{\"file_path\":\"b.txt\"}"}
	]}`
	got := serveAs(server, core.RoleGuest, "POST", "/v1/toolview", body)
	if got.Code != http.StatusOK {
		t.Fatalf("status %d %s", got.Code, got.Body.String())
	}
	var response toolViewResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil || len(response.Calls) != 3 {
		t.Fatalf("response %s: %v", got.Body.String(), err)
	}
	bash, edit, write := response.Calls[0], response.Calls[1], response.Calls[2]
	if bash.Title != "Run" || bash.Detail != "go test ./..." || bash.FileChange != nil {
		t.Fatalf("bash view = %+v", bash)
	}
	change := edit.FileChange
	if edit.Title != "Edit" || change == nil || !change.Done || change.Additions != 1 || len(change.Files) != 1 {
		t.Fatalf("edit view = %+v", edit)
	}
	hunks := change.Files[0].Hunks
	if len(hunks) != 1 || hunks[0].FromLine != 1 {
		t.Fatalf("hunks = %+v", hunks)
	}
	var lines []string
	for _, line := range hunks[0].Lines {
		lines = append(lines, line.Kind+":"+line.Text)
	}
	if want := []string{"equal:one", "delete:two", "insert:2"}; len(lines) != 3 || lines[0] != want[0] || lines[1] != want[1] || lines[2] != want[2] {
		t.Fatalf("diff lines = %q, want %q", lines, want)
	}
	if write.FileChange == nil || write.FileChange.Done || write.FileChange.Paths[0] != "b.txt" {
		t.Fatalf("a write that has not run: %+v", write.FileChange)
	}
}

func TestToolViewShowsAnApprovalsPreviewFromItsParams(t *testing.T) {
	server, _ := newAPITestServer(t)
	params := `{"files":[{"file_path":"c.go","new_content":"package c\n","additions":1}]}`
	body := `{"calls":[{"name":"apply_patch","input":` + quote(params) + `,"metadata":` + params + `}]}`
	got := serveAs(server, core.RoleOwner, "POST", "/v1/toolview", body)
	var response toolViewResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil || len(response.Calls) != 1 {
		t.Fatalf("status %d %s: %v", got.Code, got.Body.String(), err)
	}
	change := response.Calls[0].FileChange
	if change == nil || !change.Done || len(change.Files) != 1 || change.Files[0].Path != "c.go" || change.Files[0].Hunks[0].Lines[0].Kind != "insert" {
		t.Fatalf("patch preview = %+v", change)
	}
}

func quote(s string) string {
	out, _ := json.Marshal(s)
	return string(out)
}
