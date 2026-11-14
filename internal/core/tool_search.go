package core

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	agentcontext "github.com/Suren878/matrixclaw/internal/agent/context"
	"github.com/Suren878/matrixclaw/internal/tools"
)

const (
	toolSearchToolName = "tool_search"
	// DefaultToolSearchPercent is the share of the context window MCP tool
	// definitions may take before runs defer them.
	DefaultToolSearchPercent = 10
	toolSearchMatches        = 5
)

// ToolSearchExecutors returns tool_search, offered only to runs whose MCP
// tools are deferred.
func ToolSearchExecutors(app *Core) []tools.Executor {
	return []tools.Executor{toolSearchTool{app: app}}
}

type toolSearchTool struct {
	app *Core
}

func (toolSearchTool) Spec() tools.Spec {
	return tools.Spec{
		ID: toolSearchToolName,
		Description: "Load deferred MCP tools so you can call them. The tools listed below are available but their parameters are not shown until loaded. " +
			"Pass `names` to load the tools you need, or `query` to find up to 5 by words in their names and descriptions. " +
			"A loaded tool is called directly, by its name, for the rest of the run.",
		Effect:          tools.EffectReadOnly,
		Namespace:       "core.tool_search",
		Category:        tools.CategoryAutomation,
		InputJSONSchema: json.RawMessage(`{"type":"object","properties":{"names":{"type":"array","items":{"type":"string"},"description":"Exact tool names to load."},"query":{"type":"string","description":"Words to search tool names and descriptions for."}},"additionalProperties":false}`),
	}
}

type toolSearchArgs struct {
	Names []string `json:"names"`
	Query string   `json:"query"`
}

// Execute loads the named tools or the best matches of the query among the
// MCP tools the run's session may call.
func (t toolSearchTool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	var args toolSearchArgs
	if err := json.Unmarshal(call.Args, &args); err != nil || len(args.Names) == 0 && strings.TrimSpace(args.Query) == "" {
		return tools.Result{Content: "Pass names to load or a query to search.", Status: tools.ResultStatusError}, nil
	}
	scope, err := t.app.callScope(ctx, call.SessionID)
	if err != nil {
		return tools.Result{}, err
	}
	var candidates []tools.Spec
	for _, spec := range t.app.tools.List() {
		if _, err := t.app.checkToolCall(scope, spec.ID, call); spec.IsMCP() && err == nil {
			candidates = append(candidates, spec)
		}
	}
	found, missing := pickTools(candidates, args)
	if len(found) == 0 {
		return tools.Result{Content: "No deferred tool matches. Pick names from the list in this tool's description.", Status: tools.ResultStatusNeutral}, nil
	}
	var b strings.Builder
	b.WriteString("Loaded; call these directly now:\n")
	load := make([]string, 0, len(found))
	for _, spec := range found {
		b.WriteString("- " + spec.ID + ": " + oneLine(spec.Description) + "\n")
		load = append(load, spec.ID)
	}
	if len(missing) > 0 {
		b.WriteString("Not available: " + strings.Join(missing, ", ") + "\n")
	}
	return tools.Result{Content: b.String(), Load: load}, nil
}

// pickTools is the candidates args names, and those it does not find; or,
// for a query, the best matches by the words found in name and description.
func pickTools(candidates []tools.Spec, args toolSearchArgs) (found []tools.Spec, missing []string) {
	if len(args.Names) > 0 {
		for _, name := range args.Names {
			if i := slices.IndexFunc(candidates, func(spec tools.Spec) bool { return spec.ID == strings.TrimSpace(name) }); i >= 0 {
				found = append(found, candidates[i])
			} else {
				missing = append(missing, name)
			}
		}
		return found, missing
	}
	words := strings.Fields(strings.ToLower(args.Query))
	type scored struct {
		spec  tools.Spec
		score int
	}
	var matches []scored
	for _, spec := range candidates {
		id, description := strings.ToLower(spec.ID), strings.ToLower(spec.Description)
		score := 0
		for _, word := range words {
			if strings.Contains(id, word) {
				score += 2
			} else if strings.Contains(description, word) {
				score++
			}
		}
		if score > 0 {
			matches = append(matches, scored{spec, score})
		}
	}
	slices.SortStableFunc(matches, func(a, b scored) int { return cmp.Or(b.score-a.score, strings.Compare(a.spec.ID, b.spec.ID)) })
	for _, match := range matches[:min(len(matches), toolSearchMatches)] {
		found = append(found, match.spec)
	}
	return found, nil
}

// deferMCPTools defers the MCP tools of specs when their definitions take
// more than the tuned share of the run's window, listing them by name in
// tool_search's description; otherwise tool_search is left out.
func (c *Core) deferMCPTools(specs []tools.Spec, windowTokens int) []tools.Spec {
	search := slices.IndexFunc(specs, func(spec tools.Spec) bool { return spec.ID == toolSearchToolName })
	if search < 0 {
		return specs
	}
	tokens := 0
	for _, spec := range specs {
		if spec.IsMCP() {
			tokens += specTokens(spec)
		}
	}
	if tokens == 0 || windowTokens <= 0 || tokens*100 <= windowTokens*c.Tuning().ToolSearchPercent {
		return slices.Delete(specs, search, search+1)
	}
	var catalog strings.Builder
	catalog.WriteString("\n\nDeferred tools:\n")
	for i := range specs {
		if specs[i].IsMCP() {
			specs[i].Deferred = true
			catalog.WriteString(fmt.Sprintf("- %s: %s\n", specs[i].ID, oneLine(specs[i].Description)))
		}
	}
	specs[search].Description += strings.TrimRight(catalog.String(), "\n")
	return specs
}

// specTokens estimates what a tool's definition costs in a request.
func specTokens(spec tools.Spec) int {
	return agentcontext.EstimateTextTokens(spec.ID) + agentcontext.EstimateTextTokens(spec.Description) + agentcontext.EstimateTextTokens(string(spec.InputJSONSchema))
}

// oneLine is the first line of a description, at most 120 characters.
func oneLine(description string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(description), "\n")
	if runes := []rune(line); len(runes) > 120 {
		line = string(runes[:119]) + "…"
	}
	return line
}
