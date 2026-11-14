package api

import (
	"net/http"
	"strconv"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	limit, ok := queryInt(w, r, "limit", 50)
	if !ok {
		return
	}
	var messages []transcript.Message
	var err error
	if rawAfter := r.URL.Query().Get("after_seq"); rawAfter != "" {
		afterSeq, parseErr := strconv.ParseInt(rawAfter, 10, 64)
		if parseErr != nil {
			writeErrorMessage(w, http.StatusBadRequest, "invalid after_seq")
			return
		}
		messages, err = s.Core.ListMessagesAfter(r.Context(), sessionID, afterSeq, limit)
	} else {
		messages, err = s.Core.ListMessages(r.Context(), sessionID, limit)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, core.MessagesResponse{Messages: messages})
}

func (s *Server) handleMessageCreate(w http.ResponseWriter, r *http.Request) {
	var input core.HandleMessageInput
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Role = roleOf(r)
	result, err := s.Core.AcceptRun(r.Context(), input)
	if err != nil {
		writeAcceptRunError(w, result, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}
