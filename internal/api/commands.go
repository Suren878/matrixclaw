package api

import "net/http"

// handleCommands lists the slash commands, or runs one or answers a prompt,
// through the controlplane (Deps.Commands); without one it answers 404.
func (s *Server) handleCommands(w http.ResponseWriter, r *http.Request) {
	if s.commands == nil {
		writeNotFound(w)
		return
	}
	s.commands.ServeHTTP(w, r)
}
