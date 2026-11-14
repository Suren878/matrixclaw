package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/procsup"
	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/tools"
)

// Session is a connection to one MCP server: the tools it offers and
// whether it serves resources and prompts. A server that stopped is started
// again on the next request.
type Session struct {
	server    ServerConfig
	auth      *OAuth
	tools     []*sdk.Tool
	resources bool
	prompts   bool
	// calls serialises requests on the session; mu guards the connection.
	calls  sync.Mutex
	mu     sync.Mutex
	conn   *sdk.ClientSession
	done   <-chan struct{}
	closed bool
}

// Connect starts or reaches the server and lists its tools; auth signs
// requests to an http server in, nil sends none of its tokens.
func Connect(ctx context.Context, cfg ServerConfig, auth *OAuth) (*Session, error) {
	conn, done, err := dial(ctx, cfg, auth)
	if err != nil {
		return nil, err
	}
	session := &Session{server: cfg, auth: auth, conn: conn, done: done}
	if caps := conn.InitializeResult().Capabilities; caps != nil {
		session.resources, session.prompts = caps.Resources != nil, caps.Prompts != nil
		if caps.Tools != nil {
			listCtx, cancel := context.WithTimeout(ctx, connectTimeout(cfg))
			defer cancel()
			result, err := conn.ListTools(listCtx, nil)
			if err != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("mcp: list tools for %s: %w", session.Name(), err)
			}
			session.tools = result.Tools
		}
	}
	return session, nil
}

func connectTimeout(cfg ServerConfig) time.Duration {
	if cfg.Timeout > 0 {
		return cfg.Timeout
	}
	return 15 * time.Second
}

// dial connects to the server; done is closed when the connection ends. An
// http server without its own Authorization refusing the connect with 401
// asks for a sign-in.
func dial(ctx context.Context, cfg ServerConfig, auth *OAuth) (*sdk.ClientSession, <-chan struct{}, error) {
	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout(cfg))
	defer cancel()

	client := sdk.NewClient(&sdk.Implementation{
		Name:    "matrixclaw",
		Version: "1.0.0",
	}, &sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}})
	var refused atomic.Bool
	transport, err := serverTransport(cfg, auth, &refused)
	if err != nil {
		return nil, nil, err
	}
	conn, err := client.Connect(connectCtx, transport, nil)
	if err != nil && refused.Load() {
		if _, header := cfg.Headers["Authorization"]; header || cfg.BearerTokenEnv != "" {
			return nil, nil, fmt.Errorf("mcp: connect %s: the server refused its Authorization (401)", textutil.FirstNonEmpty(cfg.Name, cfg.ID))
		}
		return nil, nil, fmt.Errorf("mcp: connect %s: %w", textutil.FirstNonEmpty(cfg.Name, cfg.ID), ErrSignInRequired)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("mcp: connect %s: %w", textutil.FirstNonEmpty(cfg.Name, cfg.ID), err)
	}
	done := make(chan struct{})
	go func() {
		_ = conn.Wait()
		close(done)
	}()
	return conn, done, nil
}

// Name is the server's display name.
func (s *Session) Name() string { return textutil.FirstNonEmpty(s.server.Name, s.server.ID) }

// Tools are the server's tools as matrixclaw tools.
func (s *Session) Tools() []tools.Executor {
	out := make([]tools.Executor, 0, len(s.tools))
	for _, remoteTool := range s.tools {
		if remoteTool != nil {
			out = append(out, newRemoteToolExecutor(s.server, s, remoteTool))
		}
	}
	return out
}

// ServesResources and ServesPrompts report the server's capabilities.
func (s *Session) ServesResources() bool { return s.resources }
func (s *Session) ServesPrompts() bool   { return s.prompts }

// Alive reports whether the connection to the server is still open.
func (s *Session) Alive() bool {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	select {
	case <-done:
		return false
	default:
		return true
	}
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return s.conn.Close()
}

// do runs one request on the connection, first restarting a server that
// stopped. A request the server died during is not repeated: a tool call may
// have had effects.
func (s *Session) do(ctx context.Context, request func(*sdk.ClientSession) error) error {
	s.calls.Lock()
	defer s.calls.Unlock()
	if !s.Alive() {
		conn, done, err := dial(ctx, s.server, s.auth)
		if err != nil {
			return err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return fmt.Errorf("mcp: %s session is closed", s.Name())
		}
		s.conn, s.done = conn, done
		s.mu.Unlock()
	}
	s.mu.Lock()
	conn, closed := s.conn, s.closed
	s.mu.Unlock()
	if closed {
		return fmt.Errorf("mcp: %s session is closed", s.Name())
	}
	return request(conn)
}

func (s *Session) callTool(ctx context.Context, params *sdk.CallToolParams) (result *sdk.CallToolResult, err error) {
	err = s.do(ctx, func(conn *sdk.ClientSession) error {
		result, err = conn.CallTool(ctx, params)
		return err
	})
	return result, err
}

func serverTransport(cfg ServerConfig, auth *OAuth, refused *atomic.Bool) (sdk.Transport, error) {
	if cfg.Transport == TransportHTTP {
		return httpTransport(cfg, auth, refused)
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	environ := cfg.Environ
	if environ == nil {
		environ = os.Environ()
	}
	cmd.Env = append(slices.Clone(environ), envPairs(cfg.Env)...)
	procsup.Prepare(cmd)
	return &sdk.CommandTransport{Command: cmd}, nil
}

func envPairs(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for key, value := range values {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key != "" {
			out = append(out, key+"="+value)
		}
	}
	return out
}

type remoteToolExecutor struct {
	server     ServerConfig
	session    *Session
	remoteName string
	spec       tools.Spec
}

func newRemoteToolExecutor(server ServerConfig, session *Session, remoteTool *sdk.Tool) tools.Executor {
	inputSchema := toolInputSchema(remoteTool.InputSchema)
	name := strings.TrimSpace(remoteTool.Name)
	effect := remoteToolEffect(server, name)
	return &remoteToolExecutor{
		server:     server,
		session:    session,
		remoteName: name,
		spec: tools.Spec{
			ID:              ToolID(server.ToolPrefix, name),
			Description:     remoteToolDescription(server, remoteTool),
			Effect:          effect,
			Asks:            effect == tools.EffectMutation,
			Namespace:       "mcp." + server.ID,
			Category:        tools.CategoryWeb,
			InputJSONSchema: inputSchema,
		},
	}
}

// remoteToolEffect treats a remote tool as mutating, and so asking for
// approval, unless its server is marked read-only or it only reads a page.
func remoteToolEffect(server ServerConfig, remoteName string) tools.Effect {
	if server.ReadOnly || server.ID == "browser" && browserReadsPageOnly(remoteName) {
		return tools.EffectReadOnly
	}
	return tools.EffectMutation
}

// browserReadsPageOnly names the browser tools that only inspect the open page.
// Navigation reaches arbitrary hosts, private ones included, so it asks.
func browserReadsPageOnly(remoteName string) bool {
	switch strings.TrimSpace(remoteName) {
	case "browser_snapshot", "browser_console_messages", "browser_network_requests", "browser_network_request":
		return true
	default:
		return false
	}
}

func (e *remoteToolExecutor) Spec() tools.Spec {
	return e.spec
}

func (e *remoteToolExecutor) Preview(_ context.Context, call tools.Call) (tools.ApprovalRequest, error) {
	return tools.ApprovalRequest{
		Description: "Call remote MCP tool " + e.remoteName + " on " + textutil.FirstNonEmpty(e.server.Name, e.server.ID),
		Params:      rawJSONMap(call.Args),
	}, nil
}

func (e *remoteToolExecutor) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	if e == nil || e.session == nil {
		return tools.Result{}, fmt.Errorf("mcp: remote session is not connected")
	}
	timeout := e.server.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := e.session.callTool(callCtx, &sdk.CallToolParams{
		Name:      e.remoteName,
		Arguments: rawJSONMap(call.Args),
	})
	if err != nil {
		return tools.Result{}, fmt.Errorf("mcp: call %s: %w", e.remoteName, err)
	}
	content, images := ResultContent(result)
	if content == "" && len(images) == 0 {
		content = "MCP tool returned no content."
	}
	out := tools.Result{Content: content, Images: images, Status: tools.ResultStatusSuccess}
	if result != nil && result.IsError {
		out.Status = tools.ResultStatusError
	}
	if result != nil && result.StructuredContent != nil {
		out.Metadata = result.StructuredContent
	}
	return out, nil
}

func rawJSONMap(raw json.RawMessage) any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return map[string]any{"_raw": string(raw)}
	}
	if value == nil {
		return map[string]any{}
	}
	return value
}

func toolInputSchema(schema any) json.RawMessage {
	if schema == nil {
		return json.RawMessage(`{"type":"object","additionalProperties":true}`)
	}
	raw, err := json.Marshal(schema)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{"type":"object","additionalProperties":true}`)
	}
	return compactToolInputSchema(raw)
}

func compactToolInputSchema(raw json.RawMessage) json.RawMessage {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return raw
	}
	stripJSONSchemaAnnotations(value, false)
	compact, err := json.Marshal(value)
	if err != nil || len(compact) == 0 || string(compact) == "null" {
		return raw
	}
	return compact
}

func stripJSONSchemaAnnotations(value any, inProperties bool) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if !inProperties && isJSONSchemaAnnotationKey(key) {
				delete(typed, key)
				continue
			}
			stripJSONSchemaAnnotations(child, key == "properties")
		}
	case []any:
		for _, child := range typed {
			stripJSONSchemaAnnotations(child, false)
		}
	}
}

func isJSONSchemaAnnotationKey(key string) bool {
	switch key {
	case "$schema", "description", "title", "markdownDescription", "examples":
		return true
	default:
		return false
	}
}

func remoteToolDescription(server ServerConfig, remoteTool *sdk.Tool) string {
	description := strings.TrimSpace(remoteTool.Description)
	if description == "" {
		description = "Remote MCP tool"
	}
	return description + " (remote MCP server: " + textutil.FirstNonEmpty(server.Name, server.ID) + ", tool: " + strings.TrimSpace(remoteTool.Name) + ")"
}
