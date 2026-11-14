package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/permission"
	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/tools"
)

const toolName = "memory"

// NewTool is the memory tool: models list, read and search entries and
// suggest changes, which ask the user.
func NewTool(service *Service) tools.Executor {
	return &tool{service: service}
}

type tool struct {
	service *Service
}

func (t *tool) Spec() tools.Spec {
	return tools.Spec{
		ID:              toolName,
		Description:     "Persistent notes kept across runs. Every run starts with an index of them, one line per entry; read an entry in full when its line is not enough, and search when the index says more entries are not listed or you need a fact it may hold. Save durable facts that will matter again: the user's preferences, project conventions, build and test commands, decisions and their reasons. Do not save task progress, secrets, or what the repository's own docs already say. Give each new entry a description: one line saying what it holds, which the index shows. action is list (the default), read, search, add, replace or remove; list, read and search never ask. read, replace and remove need the entry's id. Changes ask for the user's approval unless the session's permission mode lets them run.",
		Effect:          tools.EffectMutation,
		Asks:            true,
		Namespace:       "core.memory",
		Category:        tools.CategoryAutomation,
		InputJSONSchema: toolSchema,
	}
}

type toolInput struct {
	Action      string `json:"action"`
	ID          string `json:"id"`
	Query       string `json:"query"`
	Scope       string `json:"scope"`
	Key         string `json:"key"`
	Description string `json:"description"`
	Content     string `json:"content"`
	WorkingDir  string `json:"working_dir"`
	Limit       int    `json:"limit"`
}

// readInput reads a memory call; no action is list and no directory the call's.
func readInput(call tools.Call) (toolInput, error) {
	var input toolInput
	args := call.Args
	if len(args) == 0 {
		args = []byte(`{}`)
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return input, tools.InvalidArgs(toolName, err)
	}
	input.Action = strings.ToLower(strings.TrimSpace(input.Action))
	if input.Action == "" {
		input.Action = "list"
	}
	if input.WorkingDir == "" {
		input.WorkingDir = call.WorkingDir
	}
	return input, nil
}

// PermissionSubject is the call's action, so rules (and the built-in
// "memory: list", "read" and "search") can let reading run while changes ask.
func (t *tool) PermissionSubject(call tools.Call) permission.Subject {
	input, err := readInput(call)
	if err != nil {
		return permission.Subject{}
	}
	return permission.Subject{Kind: permission.KindName, Value: input.Action}
}

// ReadsOnly reports whether the call only lists, reads or searches memory.
func (t *tool) ReadsOnly(call tools.Call) bool {
	input, err := readInput(call)
	return err == nil && (input.Action == "list" || input.Action == "read" || input.Action == "search")
}

func (t *tool) Preview(_ context.Context, call tools.Call) (tools.ApprovalRequest, error) {
	input, err := readInput(call)
	description := "Update Matrixclaw memory"
	switch input.Action {
	case "list":
		description = "List Matrixclaw memory"
	case "read":
		description = "Read Matrixclaw memory " + strings.TrimSpace(input.ID)
	case "search":
		description = "Search Matrixclaw memory"
	case "add":
		description = "Add Matrixclaw memory"
	case "replace":
		description = "Replace Matrixclaw memory " + strings.TrimSpace(input.ID)
	case "remove":
		description = "Remove Matrixclaw memory " + strings.TrimSpace(input.ID)
	}
	return tools.ApprovalRequest{Description: description, Params: input}, err
}

func (t *tool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	input, err := readInput(call)
	if err != nil {
		return tools.Result{}, err
	}
	switch input.Action {
	case "list", "search":
		if input.Action == "search" && strings.TrimSpace(input.Query) == "" {
			return errorResult(fmt.Errorf("%w: search needs a query", ErrInvalidInput)), nil
		}
		query := ""
		if input.Action == "search" {
			query = input.Query
		}
		entries, err := t.service.List(ctx, Filter{Scope: Scope(input.Scope), WorkingDir: input.WorkingDir, Query: query, Limit: input.Limit})
		if err != nil {
			return errorResult(err), nil
		}
		return tools.Result{Content: formatEntries(entries), Metadata: entries, Status: tools.ResultStatusSuccess}, nil
	case "read":
		entry, err := t.service.Read(ctx, input.ID)
		if err != nil {
			return errorResult(err), nil
		}
		return tools.Result{Content: formatEntry(entry), Metadata: entry, Status: tools.ResultStatusSuccess}, nil
	case "add":
		entry, err := t.service.Create(ctx, Entry{Scope: Scope(input.Scope), Key: input.Key, Description: input.Description, Content: input.Content, WorkingDir: input.WorkingDir})
		if err != nil {
			return errorResult(err), nil
		}
		return tools.Result{Content: "Memory added: " + entry.ID, Metadata: entry, Status: tools.ResultStatusSuccess}, nil
	case "replace":
		entry, err := t.service.Update(ctx, Entry{ID: input.ID, Scope: Scope(input.Scope), Key: input.Key, Description: input.Description, Content: input.Content, WorkingDir: input.WorkingDir})
		if err != nil {
			return errorResult(err), nil
		}
		return tools.Result{Content: "Memory replaced: " + entry.ID, Metadata: entry, Status: tools.ResultStatusSuccess}, nil
	case "remove":
		if err := t.service.Delete(ctx, input.ID); err != nil {
			return errorResult(err), nil
		}
		return tools.Result{Content: "Memory removed: " + strings.TrimSpace(input.ID), Status: tools.ResultStatusSuccess}, nil
	default:
		return tools.Result{
			Content: "Unsupported memory action. Use list, read, search, add, replace, or remove.",
			Status:  tools.ResultStatusError,
		}, nil
	}
}

func errorResult(err error) tools.Result {
	return tools.Result{Content: err.Error(), Status: tools.ResultStatusError}
}

// formatEntries lists entries by their index lines, each followed by the
// start of its content when the line shows its description.
func formatEntries(entries []Entry) string {
	if len(entries) == 0 {
		return "No memory entries."
	}
	lines := make([]string, 0, 2*len(entries)+1)
	lines = append(lines, "Memory entries:")
	for _, entry := range entries {
		lines = append(lines, indexLine(entry))
		if entry.Description != "" {
			lines = append(lines, "  "+textutil.Clip(strings.Join(strings.Fields(entry.Content), " "), 240, "..."))
		}
	}
	return strings.Join(lines, "\n")
}

func formatEntry(entry Entry) string {
	lines := []string{summaryLine(entry)}
	if entry.WorkingDir != "" {
		lines = append(lines, "Project: "+entry.WorkingDir)
	}
	lines = append(lines, "Updated: "+entry.UpdatedAt.Format(time.DateOnly), "", entry.Content)
	return strings.Join(lines, "\n")
}

var toolSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "action": {"type": "string", "enum": ["list", "read", "search", "add", "replace", "remove"], "description": "What to do; list when omitted."},
    "id": {"type": "string", "description": "The entry to read, replace or remove, as the index shows it."},
    "query": {"type": "string", "description": "For search: words to find in the entries' keys, descriptions and content."},
    "scope": {"type": "string", "enum": ["global", "user", "project"], "description": "user: about the user; project: only for runs in one working directory; global: everything else."},
    "key": {"type": "string", "description": "A short label for the entry."},
    "description": {"type": "string", "description": "For add and replace: one line of at most 200 characters saying what the entry holds, shown in the index."},
    "content": {"type": "string", "description": "The note itself, for add and replace: one self-contained fact or a few closely related ones."},
    "working_dir": {"type": "string", "description": "The project directory of a project entry; defaults to the current working directory."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 50, "description": "Maximum entries list and search return."}
  },
  "additionalProperties": false
}`)
