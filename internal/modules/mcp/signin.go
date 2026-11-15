package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	mcpbridge "github.com/Suren878/matrixclaw/internal/mcp"
	"github.com/Suren878/matrixclaw/internal/setup"
)

// SignInStates are the sign-in states of cfg's http servers: signed in, or
// refused for want of a sign-in at their last connect or of a scope at a call.
func (m *Module) SignInStates(cfg setup.MCPConfig) map[string]string {
	states := map[string]string{}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, server := range cfg.Servers {
		if server.Transport != mcpbridge.TransportHTTP {
			continue
		}
		switch {
		case m.auth != nil && m.auth.StepUpRequired(bridgeConfig(server, nil)):
			states[server.ID] = setup.MCPSignInRequired
		case m.auth != nil && m.auth.SignedIn(bridgeConfig(server, nil)):
			states[server.ID] = setup.MCPSignedIn
		case strings.Contains(m.failed[server.ID], mcpbridge.ErrSignInRequired.Error()):
			states[server.ID] = setup.MCPSignInRequired
		}
	}
	return states
}

// BeginSignIn starts an OAuth sign-in to cfg's http server serverID and
// returns the URL the user approves access at.
func (m *Module) BeginSignIn(ctx context.Context, cfg setup.Config, serverID, redirectURL string) (string, error) {
	server, err := httpServer(cfg, serverID)
	if err != nil {
		return "", err
	}
	if m.auth == nil {
		return "", errors.New("mcp: sign-in is not available")
	}
	return m.auth.BeginSignIn(ctx, server, redirectURL)
}

// CompleteSignIn finishes the sign-in the callback answers and returns the
// server's id; the caller reloads so the server connects.
func (m *Module) CompleteSignIn(ctx context.Context, callback url.Values) (string, error) {
	if m.auth == nil {
		return "", errors.New("mcp: sign-in is not available")
	}
	return m.auth.CompleteSignIn(ctx, callback)
}

// SignOut forgets serverID's tokens and closes its connection.
func (m *Module) SignOut(ctx context.Context, cfg setup.Config, serverID string) error {
	server, err := httpServer(cfg, serverID)
	if err != nil {
		return err
	}
	if m.auth == nil {
		return nil
	}
	if err := m.auth.SignOut(ctx, server.ID); err != nil {
		return err
	}
	m.mu.Lock()
	conn, ok := m.sessions[server.ID]
	delete(m.sessions, server.ID)
	m.mu.Unlock()
	if ok {
		return conn.session.Close()
	}
	return nil
}

// httpServer is cfg's configured http server serverID, enabled or not.
func httpServer(cfg setup.Config, serverID string) (mcpbridge.ServerConfig, error) {
	for _, server := range cfg.Modules.MCP.Servers {
		if server.ID != serverID {
			continue
		}
		if server.Transport != mcpbridge.TransportHTTP {
			return mcpbridge.ServerConfig{}, fmt.Errorf("mcp server %s is not an http server", serverID)
		}
		return bridgeConfig(server, nil), nil
	}
	return mcpbridge.ServerConfig{}, fmt.Errorf("mcp server not found: %s", serverID)
}
