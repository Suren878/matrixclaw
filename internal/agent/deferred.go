package agent

import (
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// offerTools fixes the run's tool definitions: the specs that are not
// deferred, then the deferred ones the window's results loaded, in the order
// they were loaded, so a resumed run and the session's next run send the
// tools its last request sent.
func (r *run) offerTools(specs []tools.Spec, window []transcript.Message) {
	var offered []tools.Spec
	if specs != nil {
		offered = make([]tools.Spec, 0, len(specs))
	}
	for _, spec := range specs {
		if !spec.Deferred {
			offered = append(offered, spec)
			continue
		}
		if r.deferred == nil {
			r.deferred = map[string]providers.ToolDefinition{}
		}
		r.deferred[spec.ID] = toolDefinitions([]tools.Spec{spec})[0]
	}
	r.tools = toolDefinitions(offered)
	for _, message := range window {
		for _, part := range message.Parts {
			if part.ToolResult != nil {
				r.loadTools(part.ToolResult.Load)
			}
		}
	}
}

// loadTools appends the definitions of the named deferred tools not loaded
// yet. Appending changes the requests' tool list once, at its end; nothing
// before it moves.
func (r *run) loadTools(names []string) {
	for _, name := range names {
		if definition, ok := r.deferred[name]; ok {
			delete(r.deferred, name)
			r.tools = append(r.tools, definition)
		}
	}
}
