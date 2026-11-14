package api

import (
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strings"

	mcpbridge "github.com/Suren878/matrixclaw/internal/mcp"
	"github.com/Suren878/matrixclaw/internal/setup"
)

// mcpOAuthCallbackPath is where an authorization server sends the browser;
// it carries no API token, so the auth check lets it through.
const mcpOAuthCallbackPath = "/v1/mcp/oauth/callback"

// errMCPSignInUnavailable answers sign-in routes of an API without the module.
var errMCPSignInUnavailable = errors.New("mcp sign-in is not available")

func (s *Server) handleMCPSignIn(w http.ResponseWriter, r *http.Request) {
	if s.Modules.MCP == nil {
		writeError(w, withStatus(http.StatusServiceUnavailable, errMCPSignInUnavailable))
		return
	}
	cfg, err := s.Setup.Load()
	if err != nil {
		writeError(w, err)
		return
	}
	redirect := mcpRedirectURL(cfg.Daemon.HTTPAddr, r.Host)
	address, err := s.Modules.MCP.BeginSignIn(r.Context(), cfg, r.PathValue("id"), redirect)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	writeJSON(w, http.StatusOK, setup.MCPSignInResponse{URL: address, RedirectURL: redirect})
}

func (s *Server) handleMCPSignInComplete(w http.ResponseWriter, r *http.Request) {
	var request setup.MCPSignInCompleteRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if s.Modules.MCP == nil {
		writeError(w, withStatus(http.StatusServiceUnavailable, errMCPSignInUnavailable))
		return
	}
	callback, err := mcpbridge.ParseCallback(request.CallbackURL)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	serverID, err := s.Modules.MCP.CompleteSignIn(r.Context(), callback)
	if err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	if !s.reload(w, r.Context()) {
		return
	}
	writeJSON(w, http.StatusOK, setup.MCPSignInCompleteResponse{ServerID: serverID})
}

// handleMCPOAuthCallback is the redirect target of a sign-in whose browser
// runs on this machine; the sign-in's random state is what authorizes it.
func (s *Server) handleMCPOAuthCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if s.Modules.MCP == nil {
		writeCallbackPage(w, http.StatusServiceUnavailable, errMCPSignInUnavailable.Error())
		return
	}
	serverID, err := s.Modules.MCP.CompleteSignIn(r.Context(), r.URL.Query())
	if err != nil {
		writeCallbackPage(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Reload(r.Context()); err != nil {
		writeCallbackPage(w, http.StatusInternalServerError, "Signed in to "+serverID+", but the daemon could not reconnect it: "+err.Error())
		return
	}
	writeCallbackPage(w, http.StatusOK, "Signed in to "+serverID+". You can close this tab.")
}

func writeCallbackPage(w http.ResponseWriter, status int, text string) {
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<!doctype html><title>MatrixClaw</title><p>%s</p>\n", html.EscapeString(text))
}

func (s *Server) handleMCPSignOut(w http.ResponseWriter, r *http.Request) {
	if s.Modules.MCP == nil {
		writeError(w, withStatus(http.StatusServiceUnavailable, errMCPSignInUnavailable))
		return
	}
	cfg, err := s.Setup.Load()
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.Modules.MCP.SignOut(r.Context(), cfg, r.PathValue("id")); err != nil {
		writeError(w, withStatus(http.StatusBadRequest, err))
		return
	}
	s.writeAppliedMCPConfig(w, r, cfg.Modules.MCP)
}

// mcpRedirectURL is the callback on the daemon's own port (its configured
// address, else the one the request reached) at a loopback address, as OAuth
// asks of native clients.
func mcpRedirectURL(httpAddr, requestHost string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(httpAddr))
	if err != nil || port == "" || port == "0" {
		host, port, _ = net.SplitHostPort(requestHost)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + mcpOAuthCallbackPath
}
