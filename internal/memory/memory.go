// Package memory keeps the persistent notes native runs see at their start:
// entries the agent or the owner wrote and suggestions waiting for approval.
package memory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Suren878/matrixclaw/internal/ids"
	"github.com/Suren878/matrixclaw/internal/textutil"
)

// DefaultLimit is how many entries a listing or search holds.
const DefaultLimit = 20

// IndexBytes caps the memory index of a prompt; entries that do not fit are
// left out, the least recently used first.
const IndexBytes = 8 << 10

const (
	descriptionRunes = 200
	summaryRunes     = 150
)

// ErrInvalidInput reports an entry or filter memory refuses.
var ErrInvalidInput = errors.New("invalid memory input")

type Scope string

const (
	ScopeGlobal  Scope = "global"
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
)

// ParseScope reads a scope in any case; empty is global.
func ParseScope(value string) (Scope, error) {
	switch scope := Scope(strings.ToLower(strings.TrimSpace(value))); scope {
	case "":
		return ScopeGlobal, nil
	case ScopeGlobal, ScopeUser, ScopeProject:
		return scope, nil
	default:
		return "", fmt.Errorf("%w: unknown scope %q (use global, user or project)", ErrInvalidInput, value)
	}
}

type Entry struct {
	ID    string `json:"id"`
	Scope Scope  `json:"scope"`
	Key   string `json:"key,omitempty"`
	// Description is the one line the prompt's index shows for the entry.
	Description string `json:"description,omitempty"`
	Content     string `json:"content"`
	WorkingDir  string `json:"working_dir,omitempty"`
	// Pending marks a suggestion of a session review that waits for the
	// owner's approval; runs see only approved entries.
	Pending   bool      `json:"pending,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// UsedAt is when a run last read the entry in full.
	UsedAt time.Time `json:"used_at,omitzero"`
}

// Filter selects approved entries, or with Pending the suggestions. A
// WorkingDir keeps the entries of other scopes and the project entries of
// that directory or one above it; Query keeps those matching its words, best
// match first.
type Filter struct {
	Scope      Scope
	WorkingDir string
	Query      string
	Pending    bool
	Limit      int
}

type Store interface {
	CreateMemory(ctx context.Context, entry Entry) error
	UpdateMemory(ctx context.Context, entry Entry) error
	DeleteMemory(ctx context.Context, id string) error
	GetMemory(ctx context.Context, id string) (Entry, error)
	ListMemories(ctx context.Context, filter Filter) ([]Entry, error)
	// TouchMemory records that a run read the entry at at.
	TouchMemory(ctx context.Context, id string, at time.Time) error
}

// Service checks and stamps entries before the store keeps them.
type Service struct {
	store Store
	now   func() time.Time
}

// New keeps memory in store; a nil now is time.Now.
func New(store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}
}

func (s *Service) Create(ctx context.Context, entry Entry) (Entry, error) {
	scope, err := ParseScope(string(entry.Scope))
	if err != nil {
		return Entry{}, err
	}
	entry.Scope = scope
	entry.Key = strings.TrimSpace(entry.Key)
	entry.Content = strings.TrimSpace(entry.Content)
	entry.WorkingDir = scopedWorkingDir(entry.Scope, entry.WorkingDir)
	if entry.Description, err = cleanDescription(entry.Description); err != nil {
		return Entry{}, err
	}
	if entry.Content == "" {
		return Entry{}, fmt.Errorf("%w: memory content is required", ErrInvalidInput)
	}
	now := s.now().UTC()
	if entry.ID == "" {
		entry.ID = ids.New("memory")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = now
	}
	if entry.UpdatedAt.IsZero() {
		entry.UpdatedAt = now
	}
	if err := s.store.CreateMemory(ctx, entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Update replaces the fields entry sets of the entry with its ID.
func (s *Service) Update(ctx context.Context, entry Entry) (Entry, error) {
	id := strings.TrimSpace(entry.ID)
	if id == "" {
		return Entry{}, fmt.Errorf("%w: memory id is required", ErrInvalidInput)
	}
	var scope Scope
	if strings.TrimSpace(string(entry.Scope)) != "" {
		var err error
		if scope, err = ParseScope(string(entry.Scope)); err != nil {
			return Entry{}, err
		}
	}
	description, err := cleanDescription(entry.Description)
	if err != nil {
		return Entry{}, err
	}
	existing, err := s.store.GetMemory(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if scope != "" {
		existing.Scope = scope
	}
	if strings.TrimSpace(entry.Key) != "" {
		existing.Key = strings.TrimSpace(entry.Key)
	}
	if description != "" {
		existing.Description = description
	}
	if strings.TrimSpace(entry.Content) != "" {
		existing.Content = strings.TrimSpace(entry.Content)
	}
	if strings.TrimSpace(entry.WorkingDir) != "" || existing.Scope == ScopeProject {
		existing.WorkingDir = scopedWorkingDir(existing.Scope, entry.WorkingDir)
	}
	existing.UpdatedAt = s.now().UTC()
	if err := s.store.UpdateMemory(ctx, existing); err != nil {
		return Entry{}, err
	}
	return existing, nil
}

// Approve turns a suggested entry into one that runs see.
func (s *Service) Approve(ctx context.Context, id string) (Entry, error) {
	entry, err := s.store.GetMemory(ctx, strings.TrimSpace(id))
	if err != nil {
		return Entry{}, err
	}
	if !entry.Pending {
		return entry, nil
	}
	entry.Pending = false
	entry.UpdatedAt = s.now().UTC()
	if err := s.store.UpdateMemory(ctx, entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: memory id is required", ErrInvalidInput)
	}
	return s.store.DeleteMemory(ctx, id)
}

// Read is an approved entry in full for a run, recorded as used now.
func (s *Service) Read(ctx context.Context, id string) (Entry, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Entry{}, fmt.Errorf("%w: memory id is required", ErrInvalidInput)
	}
	entry, err := s.store.GetMemory(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if entry.Pending {
		return Entry{}, fmt.Errorf("%w: %s is a suggestion the owner has not approved", ErrInvalidInput, id)
	}
	entry.UsedAt = s.now().UTC()
	if err := s.store.TouchMemory(ctx, id, entry.UsedAt); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// List lists the entries filter selects, of every scope when it names none.
func (s *Service) List(ctx context.Context, filter Filter) ([]Entry, error) {
	if strings.TrimSpace(string(filter.Scope)) != "" {
		scope, err := ParseScope(string(filter.Scope))
		if err != nil {
			return nil, err
		}
		filter.Scope = scope
	}
	filter.WorkingDir = cleanDir(filter.WorkingDir)
	filter.Query = strings.TrimSpace(filter.Query)
	if filter.Limit <= 0 {
		filter.Limit = DefaultLimit
	}
	return s.store.ListMemories(ctx, filter)
}

// Index is the memory section of a run's prompt: one line per entry, Text
// empty without entries. IDs are the entries it lists, Built when it was read.
type Index struct {
	Text  string
	IDs   []string
	Built time.Time
}

// Index lists the entries a run in workingDir sees within IndexBytes: the
// project's entries first, then the most recently used or changed. They are
// listed in a fixed order, so the text changes only when the set does.
func (s *Service) Index(ctx context.Context, workingDir string) (Index, error) {
	built := s.now().UTC()
	entries, err := s.visible(ctx, workingDir)
	if err != nil {
		return Index{}, err
	}
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if pa, pb := a.Scope == ScopeProject, b.Scope == ScopeProject; pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return lastUse(b).Compare(lastUse(a))
	})
	const header = "Memory (one line per entry: id [scope/key] summary):"
	size := len(header)
	var listed []Entry
	for _, entry := range entries {
		line := indexLine(entry)
		if size+len(line)+1 > IndexBytes-120 {
			break
		}
		size += len(line) + 1
		listed = append(listed, entry)
	}
	if len(listed) == 0 {
		return Index{Built: built}, nil
	}
	slices.SortFunc(listed, func(a, b Entry) int {
		return cmp.Or(scopeRank(a.Scope)-scopeRank(b.Scope), a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
	})
	lines := []string{header}
	index := Index{Built: built}
	for _, entry := range listed {
		lines = append(lines, indexLine(entry))
		index.IDs = append(index.IDs, entry.ID)
	}
	if more := len(entries) - len(listed); more > 0 {
		lines = append(lines, fmt.Sprintf("- %d more entries are not listed; a memory search finds them.", more))
	}
	index.Text = strings.Join(lines, "\n")
	return index, nil
}

// Changes is the note on memory a run in workingDir sees that changed after
// index was built: entries added or changed, and listed ones removed. Empty
// when nothing changed.
func (s *Service) Changes(ctx context.Context, workingDir string, index Index) (string, error) {
	entries, err := s.visible(ctx, workingDir)
	if err != nil {
		return "", err
	}
	present := map[string]bool{}
	var lines []string
	size, more := 0, 0
	for _, entry := range entries {
		present[entry.ID] = true
		if !entry.UpdatedAt.After(index.Built) {
			continue
		}
		if line := indexLine(entry); size+len(line) < IndexBytes {
			size += len(line) + 1
			lines = append(lines, line)
		} else {
			more++
		}
	}
	if more > 0 {
		lines = append(lines, fmt.Sprintf("- %d more; a memory search finds them.", more))
	}
	var removed []string
	for _, id := range index.IDs {
		if !present[id] {
			removed = append(removed, id)
		}
	}
	if len(lines) == 0 && len(removed) == 0 {
		return "", nil
	}
	note := []string{"Memory changed during this run:"}
	if len(lines) > 0 {
		note = append(note, "Added or changed:")
		note = append(note, lines...)
	}
	if len(removed) > 0 {
		note = append(note, "Removed: "+strings.Join(removed, ", "))
	}
	return strings.Join(note, "\n"), nil
}

// visible is every approved entry a run in workingDir sees: the project
// entries of that directory or one above it and every other entry.
func (s *Service) visible(ctx context.Context, workingDir string) ([]Entry, error) {
	workingDir = cleanDir(workingDir)
	entries, err := s.store.ListMemories(ctx, Filter{WorkingDir: workingDir})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(entry Entry) bool {
		return entry.Scope == ScopeProject && workingDir == ""
	}), nil
}

// summaryLine is how an entry shows in the index and in listings: its id,
// scope, key and description, or its content cut short without one.
func summaryLine(entry Entry) string {
	label := string(cmp.Or(entry.Scope, ScopeGlobal))
	if entry.Key != "" {
		label += "/" + entry.Key
	}
	summary := cmp.Or(entry.Description, strings.Join(strings.Fields(entry.Content), " "))
	return fmt.Sprintf("%s [%s] %s", entry.ID, label, textutil.Clip(summary, summaryRunes, "..."))
}

func indexLine(entry Entry) string {
	return "- " + summaryLine(entry)
}

func lastUse(entry Entry) time.Time {
	if entry.UsedAt.After(entry.UpdatedAt) {
		return entry.UsedAt
	}
	return entry.UpdatedAt
}

func scopeRank(scope Scope) int {
	switch scope {
	case ScopeProject:
		return 0
	case ScopeUser:
		return 1
	default:
		return 2
	}
}

// cleanDescription is a description on one line, refused when too long.
func cleanDescription(description string) (string, error) {
	description = strings.Join(strings.Fields(description), " ")
	if utf8.RuneCountInString(description) > descriptionRunes {
		return "", fmt.Errorf("%w: a description is one line of at most %d characters", ErrInvalidInput, descriptionRunes)
	}
	return description, nil
}

// scopedWorkingDir is the directory a project entry is kept for; other
// scopes have none.
func scopedWorkingDir(scope Scope, workingDir string) string {
	if scope != ScopeProject {
		return ""
	}
	return cleanDir(workingDir)
}

func cleanDir(dir string) string {
	if dir = strings.TrimSpace(dir); dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}
