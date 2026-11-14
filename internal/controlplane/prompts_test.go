package controlplane

import (
	"net/http"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/setup"
)

func TestAnMCPPromptIsFilledAndSentAsTheUsersMessage(t *testing.T) {
	var sent []core.HandleMessageInput
	var rendered setup.MCPPromptRequest
	daemon := newFakeDaemon(t).
		on("GET /v1/modules/mcp/prompts", func(*http.Request) any {
			return setup.MCPPromptsResponse{Prompts: []setup.MCPPrompt{{Server: "docs", Name: "review", Arguments: []setup.MCPPromptArgument{{Name: "topic", Required: true}, {Name: "tone"}}}}}
		}).
		on("POST /v1/modules/mcp/{id}/prompts/{name}", func(r *http.Request) any {
			rendered = decode[setup.MCPPromptRequest](r)
			return setup.MCPPromptResponse{Text: "Review " + rendered.Arguments["topic"]}
		}).
		on("POST /v1/messages", func(r *http.Request) any {
			sent = append(sent, decode[core.HandleMessageInput](r))
			return core.AcceptRunResult{SessionID: "s1"}
		})

	list := daemon.run("/prompts")
	if ids := pickerItemIDs(list); len(ids) != 1 || ids[0] != "docs/review" {
		t.Fatalf("prompts = %v", ids)
	}
	form := screenOf[FormData](t, daemon.run(screenOf[PickerData](t, list).Items[0].Command))
	refused := screenOf[FormData](t, daemon.run(form.SubmitCommand))
	if refused.Error == "" || len(sent) != 0 {
		t.Fatalf("sent without the required argument: %+v", refused)
	}
	filled := screenOf[FormData](t, daemon.answer(daemon.run(form.Fields[0].EditCommand), "the cache"))
	result := daemon.run(filled.SubmitCommand)

	if len(sent) != 1 || sent[0].Text != "Review the cache" || sent[0].SessionID != "s1" || !result.ReloadSnapshot {
		t.Fatalf("sent = %+v, result = %+v", sent, result)
	}
	if rendered.Arguments["topic"] != "the cache" {
		t.Fatalf("rendered with %+v", rendered)
	}
}
