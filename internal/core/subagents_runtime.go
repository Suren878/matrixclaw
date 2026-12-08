package core

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/transcript"
)

var subagentAgentNamePool = []string{"Neo", "Trinity", "Morpheus", "Niobe", "Seraph", "Oracle", "Link", "Switch", "Apoc", "Tank", "Dozer", "Mouse"}

// createSubagentSession creates a child's hidden session; a read-only external
// child never asks for approval and runs in its runtime's read-only sandbox.
func (c *Core) createSubagentSession(ctx context.Context, parent Session, runtime SubagentRuntime, providerID string, model string, workingDir string, displayName string, readonly bool) (Session, error) {
	title := "Subagent: " + truncateForTitle(cmp.Or(displayName, "Task"), 64)
	switch runtime {
	case SubagentRuntimeCodex, SubagentRuntimeClaude:
		agentID := string(runtime)
		canonical, ok := c.ResolveExternalAgentID(agentID)
		if !ok {
			return Session{}, fmt.Errorf("%w: external agent %q is not configured", ErrExecutionUnavailable, agentID)
		}
		return c.CreateSession(ctx, CreateSessionInput{
			Title:           title,
			Kind:            SessionKindExternalAgent,
			ParentSessionID: parent.ID,
			Hidden:          true,
			WorkingDir:      workingDir,
			ModelID:         model,
			PermissionMode:  PermissionModeFullAuto,
			ExternalAgentID: canonical,
			Readonly:        readonly,
		})
	default:
		return c.CreateSession(ctx, CreateSessionInput{
			Title:           title,
			Kind:            SessionKindAssistant,
			ParentSessionID: parent.ID,
			Hidden:          true,
			WorkingDir:      workingDir,
			ProviderID:      providerID,
			ModelID:         model,
			PermissionMode:  parent.PermissionMode,
		})
	}
}

// assignSubagentAgentName picks a name no child of the parent has, nor any of
// the children it is starting.
func (c *Core) assignSubagentAgentName(ctx context.Context, parentSessionID string, starting map[string]bool) (string, error) {
	tasks, err := c.store.ListTasks(ctx, TaskFilter{SessionID: parentSessionID, Kind: TaskKindSubagent})
	if err != nil {
		return "", err
	}
	used := make(map[string]struct{}, len(tasks)+len(starting))
	for name := range starting {
		used[strings.ToLower(name)] = struct{}{}
	}
	for _, task := range tasks {
		name := task.AgentName
		if name == "" {
			continue
		}
		used[strings.ToLower(name)] = struct{}{}
	}
	for cycle := 1; ; cycle++ {
		for _, base := range subagentAgentNamePool {
			name := base
			if cycle > 1 {
				name = fmt.Sprintf("%s-%d", base, cycle)
			}
			if _, ok := used[strings.ToLower(name)]; !ok {
				return name, nil
			}
		}
	}
}

func subagentTaskAgentName(task Task) string {
	if name := strings.Join(strings.Fields(task.AgentName), " "); name != "" {
		return name
	}
	if name := strings.Join(strings.Fields(task.Description), " "); name != "" {
		return name
	}
	if id := task.ID; id != "" {
		return id
	}
	return "subagent"
}

func (c *Core) createSubagentRun(ctx context.Context, session Session, prompt string) (Run, error) {
	result, err := c.createAcceptedRun(ctx, session, newRun{Text: prompt, Parts: transcript.NormalizeMessageParts(prompt, nil)})
	return result.Run, err
}

// subagentRunSummary is what an ended child's run tells its parent, and
// whether the child failed.
func (c *Core) subagentRunSummary(ctx context.Context, run Run) (string, bool) {
	if run.Status == RunStatusFailed || run.Status == RunStatusCanceled {
		if text := strings.TrimSpace(run.Error); text != "" {
			return "Subagent failed: " + text, true
		}
		return "Subagent failed with status " + string(run.Status) + ".", true
	}
	messages, err := c.store.ListRunMessages(ctx, run.SessionID, run.ID)
	if err != nil {
		return "Subagent failed: " + err.Error(), true
	}
	summary := transcript.RunReply(messages, run.ID)
	if run.StopReason.Continuable() {
		if summary == "" {
			summary = "none"
		}
		return "Subagent stopped early (" + strings.ReplaceAll(string(run.StopReason), "_", " ") + "); partial result: " + summary, false
	}
	if summary != "" {
		return summary, false
	}
	return "Subagent completed without a text summary.", false
}

func isSubagentSession(session Session) bool {
	return session.ParentSessionID != "" || session.Hidden
}

// subagentModel is the provider and model a native child runs on. The call's
// provider wins over its type's; the model is the call's, else the type's
// when the call keeps the type's provider, else the provider's default, and
// on the parent's own provider the parent's model. A run that answers a
// reply-once address keeps its children on its own provider.
func (c *Core) subagentModel(ctx context.Context, parent Session, input AgentInput, profile AgentProfile) (string, string, error) {
	providerID := cmp.Or(input.Provider, profile.Provider)
	model := input.Model
	if model == "" && (input.Provider == "" || strings.EqualFold(input.Provider, profile.Provider)) {
		model = profile.Model
	}
	llms := c.sessionLLMs()
	if llms == nil {
		return cmp.Or(providerID, parent.ProviderID), cmp.Or(model, parent.ModelID), nil
	}
	own, _, err := llms.Normalize(parent.ProviderID, parent.ModelID)
	if err != nil {
		return "", "", err
	}
	option, normalized, err := llms.Normalize(cmp.Or(providerID, own.ID), model)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w; providers: %s", ErrInvalidInput, err, strings.Join(providerIDs(llms.Providers()), ", "))
	}
	if option.ID != own.ID && c.runRepliesOnce(ctx, input.ParentRunID) {
		return "", "", fmt.Errorf("%w: children of this run use its own provider %s", ErrInvalidInput, own.ID)
	}
	switch {
	case model == "" && option.ID == own.ID:
		return own.ID, parent.ModelID, nil
	case model == "", strings.EqualFold(normalized, option.DefaultModel), option.ID == own.ID && strings.EqualFold(normalized, parent.ModelID):
		return option.ID, normalized, nil
	}
	return c.listedModel(ctx, llms, option.ID, normalized)
}

// listedModel is the model of providerID that model names: one it lists in
// any case, or the only one whose name contains model ("gemma"). A name that
// fits several is refused with those, one that fits none with the listing;
// without a listing the provider judges the name itself.
func (c *Core) listedModel(ctx context.Context, llms SessionLLMRegistry, providerID string, model string) (string, string, error) {
	listed, _ := llms.Models(ctx, providerID)
	if len(listed) == 0 {
		return providerID, model, nil
	}
	var partial []string
	for _, id := range listed {
		if strings.EqualFold(id, model) {
			return providerID, id, nil
		}
		if strings.Contains(strings.ToLower(id), strings.ToLower(model)) {
			partial = append(partial, id)
		}
	}
	switch len(partial) {
	case 1:
		return providerID, partial[0], nil
	case 0:
	default:
		return "", "", fmt.Errorf("%w: model %q fits several models of provider %s: %s; name one", ErrInvalidInput, model, providerID, strings.Join(partial, ", "))
	}
	return "", "", fmt.Errorf("%w: provider %s has no single model %q; its models: %s", ErrInvalidInput, providerID, model, strings.Join(listed, ", "))
}

func providerIDs(options []SessionProviderOption) []string {
	ids := make([]string, 0, len(options))
	for _, option := range options {
		ids = append(ids, option.ID)
	}
	return ids
}
