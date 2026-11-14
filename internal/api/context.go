package api

import (
	"net/http"
	"strconv"

	"github.com/Suren878/matrixclaw/internal/core"
)

func (s *Server) handleSessionContext(w http.ResponseWriter, r *http.Request) {
	report, err := s.Core.SessionContext(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, core.SessionContextResponse{Context: report})
}

func (s *Server) handleSessionUsage(w http.ResponseWriter, r *http.Request) {
	report, err := s.Core.Usage(r.Context(), core.UsageFilter{SessionID: r.PathValue("id")})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, core.UsageResponse{Usage: report})
}

// handleUsage reports every session's usage over the last ?days= days (7 when absent).
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	days := 7
	if value := r.URL.Query().Get("days"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			writeErrorMessage(w, http.StatusBadRequest, "days must be a number")
			return
		}
		days = parsed
	}
	report, err := s.Core.DaemonUsage(r.Context(), days)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, core.UsageResponse{Usage: report})
}

func (s *Server) handleSessionCompact(w http.ResponseWriter, r *http.Request) {
	result, err := s.Core.CompactSession(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, core.SessionCompactResponse{Compact: result})
}

func (s *Server) handleSessionClear(w http.ResponseWriter, r *http.Request) {
	message, err := s.Core.ClearContext(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, core.MessageResponse{Message: message})
}
