package mcp

import (
	"context"
	"fmt"
	"log"

	"github.com/Suren878/matrixclaw/internal/setup"
)

// Prompts are the prompts of the connected servers that serve them, by
// server id; a server that fails to list them is left out.
func (m *Module) Prompts(ctx context.Context) []setup.MCPPrompt {
	out := []setup.MCPPrompt{}
	for _, conn := range m.connectedServers() {
		if !conn.session.ServesPrompts() {
			continue
		}
		prompts, err := conn.session.Prompts(ctx)
		if err != nil {
			log.Printf("mcp: %v", err)
			continue
		}
		for _, prompt := range prompts {
			listed := setup.MCPPrompt{Server: conn.config.ID, Name: prompt.Name, Title: prompt.Title, Description: prompt.Description}
			for _, arg := range prompt.Arguments {
				listed.Arguments = append(listed.Arguments, setup.MCPPromptArgument(arg))
			}
			out = append(out, listed)
		}
	}
	return out
}

// RenderPrompt renders serverID's prompt name with args as the text to send.
func (m *Module) RenderPrompt(ctx context.Context, serverID, name string, args map[string]string) (string, error) {
	m.mu.RLock()
	conn, ok := m.sessions[serverID]
	m.mu.RUnlock()
	if !ok || !conn.session.ServesPrompts() {
		return "", fmt.Errorf("no connected MCP server %q serves prompts", serverID)
	}
	return conn.session.RenderPrompt(ctx, name, args)
}
