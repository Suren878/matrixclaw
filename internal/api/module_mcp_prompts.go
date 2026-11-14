package api

import (
	"net/http"

	"github.com/Suren878/matrixclaw/internal/setup"
)

func (s *Server) handleMCPPrompts(w http.ResponseWriter, r *http.Request) {
	prompts := []setup.MCPPrompt{}
	if s.Modules.MCP != nil {
		prompts = s.Modules.MCP.Prompts(r.Context())
	}
	writeJSON(w, http.StatusOK, setup.MCPPromptsResponse{Prompts: prompts})
}

func (s *Server) handleMCPPromptRender(w http.ResponseWriter, r *http.Request) {
	var request setup.MCPPromptRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if s.Modules.MCP == nil {
		writeError(w, withStatus(http.StatusServiceUnavailable, errMCPUnavailable))
		return
	}
	text, err := s.Modules.MCP.RenderPrompt(r.Context(), r.PathValue("id"), r.PathValue("name"), request.Arguments)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	writeJSON(w, http.StatusOK, setup.MCPPromptResponse{Text: text})
}
