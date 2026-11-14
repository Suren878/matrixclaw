package api

import (
	"net/http"
	"slices"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/setup"
)

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Setup.GetMCPConfig()
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeMCPConfigResponse(w, r, cfg)
}

// mcpConfigView is cfg as a client in role sees it: header values and the
// OAuth client secret masked, and for anyone but the owner the env values too.
func mcpConfigView(cfg setup.MCPConfig, role core.Role) setup.MCPConfig {
	cfg.Servers = slices.Clone(cfg.Servers)
	for i := range cfg.Servers {
		cfg.Servers[i].Headers = maskedValues(cfg.Servers[i].Headers)
		cfg.Servers[i].OAuthClientSecret = setup.MaskSecret(cfg.Servers[i].OAuthClientSecret)
		if role != core.RoleOwner {
			cfg.Servers[i].Env = maskedValues(cfg.Servers[i].Env)
		}
	}
	return cfg
}

// maskedValues keeps the names and hides the values.
func maskedValues(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	out := make(map[string]string, len(values))
	for name, value := range values {
		out[name] = setup.MaskSecret(value)
	}
	return out
}

func (s *Server) handleMCPUpdate(w http.ResponseWriter, r *http.Request) {
	var update setup.MCPConfigUpdate
	if !decodeJSON(w, r, &update) {
		return
	}
	cfg, err := s.Setup.UpdateMCPConfig(update)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	s.writeAppliedMCPConfig(w, r, cfg)
}

func (s *Server) handleMCPServerCreate(w http.ResponseWriter, r *http.Request) {
	var request setup.MCPServerCreateRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	cfg, err := s.Setup.CreateMCPServer(request.Server)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	s.writeAppliedMCPConfig(w, r, cfg)
}

func (s *Server) handleMCPServerUpdate(w http.ResponseWriter, r *http.Request) {
	serverID := r.PathValue("id")
	var update setup.MCPServerUpdate
	if !decodeJSON(w, r, &update) {
		return
	}
	cfg, err := s.Setup.UpdateMCPServer(serverID, update)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	s.writeAppliedMCPConfig(w, r, cfg)
}

func (s *Server) handleMCPServerDelete(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Setup.DeleteMCPServer(r.PathValue("id"))
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	s.writeAppliedMCPConfig(w, r, cfg)
}

func (s *Server) writeMCPConfigResponse(w http.ResponseWriter, r *http.Request, cfg setup.MCPConfig) {
	var signIn map[string]string
	if s.Modules.MCP != nil {
		signIn = s.Modules.MCP.SignInStates(cfg)
	}
	writeJSON(w, http.StatusOK, setup.MCPConfigResponse{
		SignIn:  signIn,
		Config:  mcpConfigView(cfg, roleOf(r)),
		Enabled: cfg.Enabled,
		Status:  setup.MCPConfigStatus(cfg),
	})
}

// writeAppliedMCPConfig applies an MCP edit to the running daemon and answers
// with the saved settings.
func (s *Server) writeAppliedMCPConfig(w http.ResponseWriter, r *http.Request, cfg setup.MCPConfig) {
	if !s.reload(w, r.Context()) {
		return
	}
	s.writeMCPConfigResponse(w, r, cfg)
}
