package storage

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/Suren878/matrixclaw/internal/tools"
)

type saveStore interface {
	Save(rawPath string, content string, title string, tags []string, mimeType string) (Entry, error)
}

type readStore interface {
	ReadBytes(rawPath string, maxBytes int64) (Entry, []byte, error)
	ReadTemporaryBytes(rawPath string) (TempEntry, []byte, error)
	LocalPath(rawPath string, temporary bool) string
}

type listStore interface {
	List(prefix string, query string, limit int) ([]Entry, error)
}

type updateMetadataStore interface {
	UpdateMetadata(rawPath string, title string, tags []string, mimeType string) (Entry, error)
}

type deleteStore interface {
	Delete(rawPath string) (Entry, error)
}

type saveTemporaryStore interface {
	CopyTemporary(rawPath string, destPath string) (Entry, error)
}

type saveTool struct {
	store saveStore
}

type readTool struct {
	store readStore
}

type listTool struct {
	store listStore
}

type updateMetadataTool struct {
	store updateMetadataStore
}

type deleteTool struct {
	store deleteStore
}

type saveTemporaryTool struct {
	store saveTemporaryStore
}

func NewSaveTool(store saveStore) tools.Executor {
	return &saveTool{store: store}
}

func NewReadTool(store readStore) tools.Executor {
	return &readTool{store: store}
}

func NewListTool(store listStore) tools.Executor {
	return &listTool{store: store}
}

func NewUpdateMetadataTool(store updateMetadataStore) tools.Executor {
	return &updateMetadataTool{store: store}
}

func NewDeleteTool(store deleteStore) tools.Executor {
	return &deleteTool{store: store}
}

func NewSaveTemporaryTool(store saveTemporaryStore) tools.Executor {
	return &saveTemporaryTool{store: store}
}

func (t *saveTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "storage_save",
		Description: "Save text or document content into matrixclaw local storage. Use for user documents, generated notes, contracts, IDs, and reusable project files.",
		Effect:      tools.EffectMutation,
		Namespace:   "module.storage",
		Category:    tools.CategoryStorage,
		InputJSONSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Relative storage path, for example docs/contract.txt"},
    "content": {"type": "string"},
    "title": {"type": "string"},
    "tags": {"type": "array", "items": {"type": "string"}},
    "mime_type": {"type": "string"}
  },
  "required": ["path", "content"],
  "additionalProperties": false
}`),
	}
}

func (t *saveTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	if t == nil || t.store == nil {
		return tools.Result{Content: "Local storage is not configured.", Status: tools.ResultStatusError}, nil
	}
	var input struct {
		Path     string   `json:"path"`
		Content  string   `json:"content"`
		Title    string   `json:"title"`
		Tags     []string `json:"tags"`
		MIMEType string   `json:"mime_type"`
	}
	if err := json.Unmarshal(call.Args, &input); err != nil {
		return tools.Result{Content: "Invalid storage_save arguments.", Status: tools.ResultStatusError}, nil
	}
	entry, err := t.store.Save(input.Path, input.Content, input.Title, input.Tags, input.MIMEType)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage save failed: %s", err), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{
		Content:  fmt.Sprintf("Saved to storage: %s", entry.Path),
		Metadata: entry,
		Status:   tools.ResultStatusSuccess,
	}, nil
}

func (t *readTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "storage_read",
		Description: "Read a file from matrixclaw storage by its storage path: a saved file, or a temporary one such as an attachment's temp_path. Text comes as it is; PDF, Word (.docx), Excel (.xlsx), PowerPoint (.pptx) and OpenDocument files come as their text, and a zip archive as its file list. Pictures, audio, video and other binary files are not read: the result gives their local path for shell tools.",
		Effect:      tools.EffectReadOnly,
		Namespace:   "module.storage",
		Category:    tools.CategoryStorage,
		InputJSONSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string"},
    "max_bytes": {"type": "integer", "minimum": 1, "description": "Return at most this many bytes of text"}
  },
  "required": ["path"],
  "additionalProperties": false
}`),
	}
}

func (t *readTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	if t == nil || t.store == nil {
		return tools.Result{Content: "Local storage is not configured.", Status: tools.ResultStatusError}, nil
	}
	var input struct {
		Path     string `json:"path"`
		MaxBytes int64  `json:"max_bytes"`
	}
	if err := json.Unmarshal(call.Args, &input); err != nil {
		return tools.Result{Content: "Invalid storage_read arguments.", Status: tools.ResultStatusError}, nil
	}
	file, err := t.read(input.Path)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage read failed: %s", err), Status: tools.ResultStatusError}, nil
	}
	name := file.entry.Path
	if path.Ext(name) == "" {
		name = file.entry.Title
	}
	text, format, err := DocumentText(name, file.entry.MIMEType, file.data)
	if errors.Is(err, errNotText) {
		return tools.Result{
			Content:  fmt.Sprintf("%s is a binary file (%s, %d bytes) with no text to read. Its local path for shell tools: %s", file.entry.Path, cmp.Or(file.entry.MIMEType, "unknown type"), file.entry.Size, t.store.LocalPath(file.entry.Path, file.temporary)),
			Metadata: file.entry,
			Status:   tools.ResultStatusNeutral,
		}, nil
	}
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage read failed: %s: %s", file.entry.Path, err), Metadata: file.entry, Status: tools.ResultStatusError}, nil
	}
	if input.MaxBytes > 0 && int64(len(text)) > input.MaxBytes {
		text = strings.ToValidUTF8(text[:input.MaxBytes], "") + fmt.Sprintf("\n[cut at %d of %d bytes]", input.MaxBytes, len(text))
	}
	attrs := fmt.Sprintf("path=%q", file.entry.Path)
	if file.temporary {
		attrs += " temporary=\"true\""
	}
	if format != "text" {
		attrs += fmt.Sprintf(" read_as=%q", format)
	}
	return tools.Result{
		Content:  fmt.Sprintf("<storage %s>\n%s\n</storage>", attrs, strings.TrimRight(text, "\n")),
		Metadata: file.entry,
		MIMEType: file.entry.MIMEType,
		Status:   tools.ResultStatusSuccess,
	}, nil
}

type storedFile struct {
	entry     Entry
	data      []byte
	temporary bool
}

// read finds path among the temporary files, attachments mostly, then among
// the saved ones; a "temporary/" prefix names a temporary file.
func (t *readTool) read(raw string) (storedFile, error) {
	raw = strings.TrimSpace(raw)
	trimmed, explicit := strings.CutPrefix(strings.TrimPrefix(raw, "/"), tempDirName+"/")
	temp, data, err := t.store.ReadTemporaryBytes(trimmed)
	if err == nil {
		return storedFile{entry: Entry{Path: temp.Path, Title: temp.Title, Tags: temp.Tags, MIMEType: temp.MIMEType, Size: temp.Size, CreatedAt: temp.CreatedAt}, data: data, temporary: true}, nil
	}
	if explicit || !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrInvalidPath) {
		return storedFile{}, err
	}
	entry, data, err := t.store.ReadBytes(raw, 0)
	if err != nil {
		return storedFile{}, err
	}
	return storedFile{entry: entry, data: data}, nil
}

func (t *listTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "storage_list",
		Description: "List matrixclaw local storage files. Filter by prefix or query over path, title, and tags.",
		Effect:      tools.EffectReadOnly,
		Namespace:   "module.storage",
		Category:    tools.CategoryStorage,
		InputJSONSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "prefix": {"type": "string"},
    "query": {"type": "string"},
    "limit": {"type": "integer", "minimum": 1, "maximum": 200}
  },
  "additionalProperties": false
}`),
	}
}

func (t *listTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	if t == nil || t.store == nil {
		return tools.Result{Content: "Local storage is not configured.", Status: tools.ResultStatusError}, nil
	}
	var input struct {
		Prefix string `json:"prefix"`
		Query  string `json:"query"`
		Limit  int    `json:"limit"`
	}
	if len(call.Args) > 0 {
		if err := json.Unmarshal(call.Args, &input); err != nil {
			return tools.Result{Content: "Invalid storage_list arguments.", Status: tools.ResultStatusError}, nil
		}
	}
	entries, err := t.store.List(input.Prefix, input.Query, input.Limit)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage list failed: %s", err), Status: tools.ResultStatusError}, nil
	}
	if len(entries) == 0 {
		return tools.Result{Content: "Storage is empty.", Metadata: entries, Status: tools.ResultStatusSuccess}, nil
	}
	var out strings.Builder
	for _, entry := range entries {
		_, _ = fmt.Fprintf(&out, "- %s", entry.Path)
		if entry.Title != "" {
			_, _ = fmt.Fprintf(&out, " — %s", entry.Title)
		}
		if len(entry.Tags) > 0 {
			_, _ = fmt.Fprintf(&out, " [%s]", strings.Join(entry.Tags, ", "))
		}
		_, _ = fmt.Fprintf(&out, " (%d bytes)\n", entry.Size)
	}
	return tools.Result{
		Content:  strings.TrimRight(out.String(), "\n"),
		Metadata: entries,
		Status:   tools.ResultStatusSuccess,
	}, nil
}

func (t *updateMetadataTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "storage_update_metadata",
		Description: "Update title, tags, and MIME type for a file in matrixclaw local storage.",
		Effect:      tools.EffectMutation,
		Namespace:   "module.storage",
		Category:    tools.CategoryStorage,
		InputJSONSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string"},
    "title": {"type": "string"},
    "tags": {"type": "array", "items": {"type": "string"}},
    "mime_type": {"type": "string"}
  },
  "required": ["path"],
  "additionalProperties": false
}`),
	}
}

func (t *updateMetadataTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	if t == nil || t.store == nil {
		return tools.Result{Content: "Local storage is not configured.", Status: tools.ResultStatusError}, nil
	}
	var input struct {
		Path     string   `json:"path"`
		Title    string   `json:"title"`
		Tags     []string `json:"tags"`
		MIMEType string   `json:"mime_type"`
	}
	if err := json.Unmarshal(call.Args, &input); err != nil {
		return tools.Result{Content: "Invalid storage_update_metadata arguments.", Status: tools.ResultStatusError}, nil
	}
	entry, err := t.store.UpdateMetadata(input.Path, input.Title, input.Tags, input.MIMEType)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage metadata update failed: %s", err), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{
		Content:  fmt.Sprintf("Storage metadata updated: %s", entry.Path),
		Metadata: entry,
		Status:   tools.ResultStatusSuccess,
	}, nil
}

func (t *deleteTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "storage_delete",
		Description: "Delete a file from matrixclaw local storage. Ask for approval before deleting user documents.",
		Effect:      tools.EffectMutation,
		Asks:        true,
		Namespace:   "module.storage",
		Category:    tools.CategoryStorage,
		InputJSONSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string"}
  },
  "required": ["path"],
  "additionalProperties": false
}`),
	}
}

// deletePath reads the storage path a storage_delete call names.
func deletePath(call tools.Call) (string, error) {
	var input struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(call.Args, &input); err != nil {
		return "", errors.New("invalid storage_delete arguments")
	}
	return strings.TrimSpace(input.Path), nil
}

func (t *deleteTool) Preview(_ context.Context, call tools.Call) (tools.ApprovalRequest, error) {
	path, err := deletePath(call)
	return tools.ApprovalRequest{Description: "Delete storage file " + path, Path: path, Params: map[string]string{"path": path}}, err
}

func (t *deleteTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	if t == nil || t.store == nil {
		return tools.Result{Content: "Local storage is not configured.", Status: tools.ResultStatusError}, nil
	}
	path, err := deletePath(call)
	if err != nil {
		return tools.Result{Content: err.Error(), Status: tools.ResultStatusError}, nil
	}
	entry, err := t.store.Delete(path)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage delete failed: %s", err), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{
		Content:  fmt.Sprintf("Deleted from storage: %s", entry.Path),
		Metadata: entry,
		Status:   tools.ResultStatusSuccess,
	}, nil
}

func (t *saveTemporaryTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "storage_save_temp",
		Description: "Copy a temporary upload or attachment into permanent matrixclaw local storage. Use when the user asks to keep an uploaded image or file.",
		Effect:      tools.EffectMutation,
		Namespace:   "module.storage",
		Category:    tools.CategoryStorage,
		InputJSONSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "temp_path": {"type": "string", "description": "Temporary storage path shown in the message attachment metadata"},
    "dest_path": {"type": "string", "description": "Permanent relative storage path, for example documents/photo.jpg"}
  },
  "required": ["temp_path", "dest_path"],
  "additionalProperties": false
}`),
	}
}

func (t *saveTemporaryTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	if t == nil || t.store == nil {
		return tools.Result{Content: "Local storage is not configured.", Status: tools.ResultStatusError}, nil
	}
	var input struct {
		TempPath string `json:"temp_path"`
		DestPath string `json:"dest_path"`
	}
	if err := json.Unmarshal(call.Args, &input); err != nil {
		return tools.Result{Content: "Invalid storage_save_temp arguments.", Status: tools.ResultStatusError}, nil
	}
	entry, err := t.store.CopyTemporary(input.TempPath, input.DestPath)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("Storage temporary save failed: %s", err), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{
		Content:  fmt.Sprintf("Saved temporary file to storage: %s", entry.Path),
		Metadata: entry,
		MIMEType: entry.MIMEType,
		Status:   tools.ResultStatusSuccess,
	}, nil
}
