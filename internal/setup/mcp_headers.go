package setup

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// reservedMCPHeaders are set by the streamable HTTP transport itself.
var reservedMCPHeaders = []string{
	"Accept", "Connection", "Content-Length", "Content-Type", "Host",
	"Last-Event-Id", "Mcp-Protocol-Version", "Mcp-Session-Id", "Transfer-Encoding",
}

// normalizeMCPHeaders trims names and values, writes names in canonical
// form and drops headers without a name or value.
func normalizeMCPHeaders(headers map[string]string) map[string]string {
	out := map[string]string{}
	for name, value := range headers {
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name != "" && value != "" {
			out[http.CanonicalHeaderKey(name)] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mergeMCPHeaders applies an update's headers to current: an empty value
// removes the header.
func mergeMCPHeaders(current, update map[string]string) map[string]string {
	out := maps.Clone(current)
	if out == nil {
		out = map[string]string{}
	}
	for name, value := range update {
		name = http.CanonicalHeaderKey(strings.TrimSpace(name))
		if strings.TrimSpace(value) == "" {
			delete(out, name)
		} else {
			out[name] = value
		}
	}
	return normalizeMCPHeaders(out)
}

// problems are what is wrong with the MCP settings: the tool search share
// out of 0 to 100, or a server's headers and token variable.
func (m MCPConfig) problems() []error {
	var problems []error
	if m.ToolSearchPercent < 0 || m.ToolSearchPercent > 100 {
		problems = append(problems, fmt.Errorf("modules.mcp.tool_search_percent is %d, want 0 to 100", m.ToolSearchPercent))
	}
	for i, server := range m.Servers {
		if err := validateMCPServerAuth("modules.mcp.servers["+strconv.Itoa(i)+"]", server); err != nil {
			problems = append(problems, err)
		}
	}
	return problems
}

// validateMCPServerAuth checks the headers and bearer token variable of a
// server: valid names and values, none the transport sets itself, and one
// source of the Authorization header at most.
func validateMCPServerAuth(key string, server MCPServerConfig) error {
	for _, name := range slices.Sorted(maps.Keys(server.Headers)) {
		switch {
		case !httpguts.ValidHeaderFieldName(name):
			return fmt.Errorf("%s.headers: %q is not a valid header name", key, name)
		case name != http.CanonicalHeaderKey(name):
			return fmt.Errorf("%s.headers: %q is not canonical, want %q", key, name, http.CanonicalHeaderKey(name))
		case slices.Contains(reservedMCPHeaders, name):
			return fmt.Errorf("%s.headers: %s is set by the transport", key, name)
		case !httpguts.ValidHeaderFieldValue(server.Headers[name]):
			return fmt.Errorf("%s.headers: the value of %s is not a valid header value", key, name)
		}
	}
	if server.OAuthClientSecret != "" && server.OAuthClientID == "" {
		return fmt.Errorf("%s: oauth_client_secret needs oauth_client_id", key)
	}
	if server.BearerTokenEnv == "" {
		return nil
	}
	if !validEnvironmentName(server.BearerTokenEnv) {
		return fmt.Errorf("%s.bearer_token_env: %q is not a variable name", key, server.BearerTokenEnv)
	}
	if _, ok := server.Headers["Authorization"]; ok {
		return fmt.Errorf("%s: set either an Authorization header or bearer_token_env", key)
	}
	return nil
}

// mcpBearerTokenEnvs are the variables MCP servers take their bearer tokens from.
func mcpBearerTokenEnvs(cfg Config) []string {
	var names []string
	for _, server := range cfg.Modules.MCP.Servers {
		if server.BearerTokenEnv != "" {
			names = append(names, server.BearerTokenEnv)
		}
	}
	return names
}
