// Package remote serves the controlplane's commands and screens over HTTP for
// clients not written in Go, such as the web client: GET /v1/commands lists
// the commands, POST runs a command line or answers a prompt and answers with
// the screen to show.
package remote

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Suren878/matrixclaw/internal/controlplane"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/daemonclient"
)

// Request runs Line, or answers the prompt whose Submit command it names with
// Answer, for the client binding Client and ExternalKey.
type Request struct {
	Client      string `json:"client"`
	ExternalKey string `json:"external_key"`
	Line        string `json:"line,omitempty"`
	Submit      string `json:"submit,omitempty"`
	Answer      string `json:"answer,omitempty"`
}

// Response is the command's screen, if any, and whether the client reloads
// its snapshot.
type Response struct {
	Screen         *Screen `json:"screen,omitempty"`
	ReloadSnapshot bool    `json:"reload_snapshot"`
}

// Command is one command a user may type.
type Command struct {
	Command string `json:"command"`
	Title   string `json:"title"`
}

// Screen is one controlplane.Screen; Kind names the field that holds it.
type Screen struct {
	Kind    string                    `json:"kind"`
	Text    *controlplane.TextData    `json:"text,omitempty"`
	Picker  *controlplane.PickerData  `json:"picker,omitempty"`
	Form    *controlplane.FormData    `json:"form,omitempty"`
	Prompt  *controlplane.PromptData  `json:"prompt,omitempty"`
	Confirm *controlplane.ConfirmData `json:"confirm,omitempty"`
	Info    *controlplane.InfoData    `json:"info,omitempty"`
}

const (
	requestLimit = 1 << 20
	// keptFor is how long an idle caller's dispatcher, with its open forms,
	// is kept; at most keptMax callers are kept.
	keptFor = 30 * time.Minute
	keptMax = 64
)

// Handler serves /v1/commands. Every request a command makes goes
// through api with the caller's own credentials and host, so it meets the
// policy of the route it reaches as if the caller had sent it.
func Handler(api http.Handler) http.Handler {
	return &server{api: api, kept: map[[32]byte]*kept{}, now: time.Now}
}

type server struct {
	api  http.Handler
	mu   sync.Mutex
	kept map[[32]byte]*kept
	now  func() time.Time
}

type kept struct {
	dispatcher *controlplane.Dispatcher
	used       time.Time
}

// caller is what an inner request copies from the request that ran the command.
type caller struct {
	authorization string
	role          string
	host          string
}

type callerKey struct{}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		commands := []Command{}
		for _, spec := range controlplane.Catalog() {
			if spec.Public || spec.Menu {
				commands = append(commands, Command{Command: spec.Command, Title: spec.Title})
			}
		}
		writeJSON(w, http.StatusOK, map[string][]Command{"commands": commands})
		return
	}
	var req Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, requestLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Client, req.ExternalKey = strings.TrimSpace(req.Client), strings.TrimSpace(req.ExternalKey)
	if req.Client == "" {
		writeError(w, http.StatusBadRequest, "client is required")
		return
	}
	if (strings.TrimSpace(req.Line) == "") == (strings.TrimSpace(req.Submit) == "") {
		writeError(w, http.StatusBadRequest, "send either line or submit")
		return
	}
	from := caller{authorization: r.Header.Get("Authorization"), role: r.Header.Get(core.RoleHeader), host: r.Host}
	dispatcher := s.dispatcher(req, from)
	ctx := context.WithValue(r.Context(), callerKey{}, from)
	var result controlplane.Result
	var err error
	if req.Line != "" {
		result, err = dispatcher.Handle(ctx, req.Line)
	} else {
		result, err = dispatcher.Answer(ctx, req.Submit, req.Answer)
	}
	if err != nil {
		var apiErr *daemonclient.APIError
		if errors.As(err, &apiErr) {
			writeError(w, apiErr.StatusCode, apiErr.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, Response{Screen: screenOf(result.Screen), ReloadSnapshot: result.ReloadSnapshot})
}

// dispatcher is the caller's dispatcher for the binding, kept with its forms
// while the caller uses it; callers with other credentials never share one.
func (s *server) dispatcher(req Request, from caller) *controlplane.Dispatcher {
	key := sha256.Sum256([]byte(req.Client + "\x00" + req.ExternalKey + "\x00" + from.authorization + "\x00" + from.role))
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, entry := range s.kept {
		if now.Sub(entry.used) > keptFor {
			delete(s.kept, k)
		}
	}
	if entry, ok := s.kept[key]; ok {
		entry.used = now
		return entry.dispatcher
	}
	if len(s.kept) >= keptMax {
		var oldest [32]byte
		var oldestUsed time.Time
		for k, entry := range s.kept {
			if oldestUsed.IsZero() || entry.used.Before(oldestUsed) {
				oldest, oldestUsed = k, entry.used
			}
		}
		delete(s.kept, oldest)
	}
	client := daemonclient.New("http://matrixclawd", req.Client, req.ExternalKey)
	client.Role = core.Role(from.role)
	client.HTTPClient = &http.Client{Transport: inProcess{api: s.api}}
	dispatcher := controlplane.New(client, "")
	s.kept[key] = &kept{dispatcher: dispatcher, used: now}
	return dispatcher
}

func screenOf(screen controlplane.Screen) *Screen {
	switch screen := screen.(type) {
	case controlplane.TextData:
		if strings.TrimSpace(screen.Text) == "" {
			return nil
		}
		return &Screen{Kind: "text", Text: &screen}
	case controlplane.PickerData:
		return &Screen{Kind: "picker", Picker: &screen}
	case controlplane.FormData:
		return &Screen{Kind: "form", Form: &screen}
	case controlplane.PromptData:
		return &Screen{Kind: "prompt", Prompt: &screen}
	case controlplane.ConfirmData:
		return &Screen{Kind: "confirm", Confirm: &screen}
	case controlplane.InfoData:
		return &Screen{Kind: "info", Info: &screen}
	default:
		return nil
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, core.ErrorResponse{Error: message})
}
