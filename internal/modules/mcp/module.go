// Package mcp is the module serving the tools of configured MCP servers,
// the local browser's included.
package mcp

import (
	"context"
	"fmt"
	"log"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	mcpbridge "github.com/Suren878/matrixclaw/internal/mcp"
	"github.com/Suren878/matrixclaw/internal/modules"
	"github.com/Suren878/matrixclaw/internal/setup"
	"github.com/Suren878/matrixclaw/internal/tools"
)

// ExtraServer is a server another module runs through MCP, like the browser.
type ExtraServer func(setup.Config) (setup.MCPServerConfig, bool)

type Module struct {
	extra    ExtraServer
	auth     *mcpbridge.OAuth
	connect  func(context.Context, mcpbridge.ServerConfig) (*mcpbridge.Session, error)
	mu       sync.RWMutex
	enabled  bool
	sessions map[string]connected
	failed   map[string]string
}

type connected struct {
	config  mcpbridge.ServerConfig
	session *mcpbridge.Session
	tools   []tools.Executor
}

// New serves the configured servers and extra's; auth keeps their OAuth
// sign-ins.
func New(extra ExtraServer, auth *mcpbridge.OAuth) *Module {
	return &Module{
		extra: extra,
		auth:  auth,
		connect: func(ctx context.Context, cfg mcpbridge.ServerConfig) (*mcpbridge.Session, error) {
			return mcpbridge.Connect(ctx, cfg, auth)
		},
		sessions: map[string]connected{},
		failed:   map[string]string{},
	}
}

func (m *Module) ID() string { return "mcp" }

// Apply connects the servers that are new, changed or stopped, in parallel,
// and closes the ones removed or changed; the others keep their session. A
// server that fails to connect is reported in Status.
func (m *Module) Apply(ctx context.Context, cfg setup.Config) error {
	wanted := map[string]mcpbridge.ServerConfig{}
	for _, server := range wantedServers(cfg, m.extra) {
		wanted[server.ID] = server
	}
	m.mu.RLock()
	current := maps.Clone(m.sessions)
	m.mu.RUnlock()

	var stale []connected
	keep := map[string]connected{}
	for id, conn := range current {
		if server, ok := wanted[id]; ok && reflect.DeepEqual(server, conn.config) && conn.session.Alive() {
			keep[id] = conn
		} else {
			stale = append(stale, conn)
		}
	}
	for _, conn := range stale {
		if err := conn.session.Close(); err != nil {
			log.Printf("mcp: close %s: %v", conn.session.Name(), err)
		}
	}

	type result struct {
		conn connected
		err  error
	}
	results := make(map[string]*result, len(wanted))
	var wg sync.WaitGroup
	for id, server := range wanted {
		if _, ok := keep[id]; ok {
			continue
		}
		r := &result{}
		results[id] = r
		wg.Go(func() {
			s, err := m.connect(ctx, server)
			if err != nil {
				r.err = err
				return
			}
			r.conn = connected{config: server, session: s, tools: s.Tools()}
		})
	}
	wg.Wait()

	failed := map[string]string{}
	for id, r := range results {
		if r.err != nil {
			failed[id] = r.err.Error()
			continue
		}
		keep[id] = r.conn
	}
	m.mu.Lock()
	m.enabled = cfg.Modules.MCP.Enabled || len(wanted) > 0
	m.sessions = keep
	m.failed = failed
	m.mu.Unlock()
	return nil
}

// wantedServers are the enabled MCP servers and the extra one, normalized.
func wantedServers(cfg setup.Config, extra ExtraServer) []mcpbridge.ServerConfig {
	servers := []setup.MCPServerConfig{}
	if cfg.Modules.MCP.Enabled {
		servers = append(servers, cfg.Modules.MCP.Servers...)
	}
	if extra != nil {
		if server, ok := extra(cfg); ok {
			servers = append(servers, server)
		}
	}
	// Servers see no API keys of the daemon unless their Env names them.
	environ := setup.ChildEnvironment(cfg, os.Environ())
	out := []mcpbridge.ServerConfig{}
	for _, server := range servers {
		if server.Enabled {
			out = append(out, bridgeConfig(server, environ))
		}
	}
	return mcpbridge.NormalizeConfig(mcpbridge.Config{Enabled: true, Servers: out}).Servers
}

func bridgeConfig(server setup.MCPServerConfig, environ []string) mcpbridge.ServerConfig {
	return mcpbridge.ServerConfig{
		ID:                server.ID,
		Name:              server.Name,
		Enabled:           server.Enabled,
		Transport:         server.Transport,
		Command:           server.Command,
		Args:              slices.Clone(server.Args),
		Env:               maps.Clone(server.Env),
		Environ:           environ,
		Endpoint:          server.Endpoint,
		Headers:           maps.Clone(server.Headers),
		BearerTokenEnv:    server.BearerTokenEnv,
		OAuthClientID:     server.OAuthClientID,
		OAuthClientSecret: server.OAuthClientSecret,
		ToolPrefix:        server.ToolPrefix,
		ReadOnly:          server.ReadOnly,
		Timeout:           time.Duration(server.TimeoutSeconds) * time.Second,
	}
}

// connectedServers are the sessions sorted by server id.
func (m *Module) connectedServers() []connected {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Collect(maps.Values(m.sessions))
	slices.SortFunc(out, func(a, b connected) int { return strings.Compare(a.config.ID, b.config.ID) })
	return out
}

// Tools are the servers' tools, then the resource tools when a server
// serves resources.
func (m *Module) Tools() []tools.Executor {
	out := []tools.Executor{}
	var readers []*mcpbridge.Session
	for _, conn := range m.connectedServers() {
		out = append(out, conn.tools...)
		if conn.session.ServesResources() {
			readers = append(readers, conn.session)
		}
	}
	return append(out, mcpbridge.ResourceTools(readers)...)
}

func (m *Module) Status(context.Context) modules.Status {
	connectedCount := 0
	failures := []string{}
	for _, conn := range m.connectedServers() {
		if conn.session.Alive() {
			connectedCount++
		} else {
			failures = append(failures, conn.config.ID+": server stopped; it restarts on the next call")
		}
	}
	m.mu.RLock()
	enabled := m.enabled
	for id, err := range m.failed {
		failures = append(failures, id+": "+err)
	}
	m.mu.RUnlock()
	slices.Sort(failures)
	state := "Disabled"
	if enabled {
		state = fmt.Sprintf("%d connected", connectedCount)
		if len(failures) > 0 {
			state += fmt.Sprintf(", %d failed", len(failures))
		}
	}
	return modules.Status{
		ID:      m.ID(),
		Title:   "MCP",
		Enabled: enabled,
		Ready:   enabled && len(failures) == 0,
		State:   state,
		Detail:  strings.Join(failures, "; "),
		Facts: []modules.Fact{
			{Key: "connected_servers", Label: "Connected servers", Value: fmt.Sprint(connectedCount)},
			{Key: "failed_servers", Label: "Failed servers", Value: fmt.Sprint(len(failures))},
		},
	}
}

func (m *Module) Close() error {
	m.mu.Lock()
	sessions := m.sessions
	m.sessions = map[string]connected{}
	m.mu.Unlock()
	for _, conn := range sessions {
		_ = conn.session.Close()
	}
	return nil
}
