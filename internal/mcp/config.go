package mcp

import (
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/textutil"
)

const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
)

type Config struct {
	Enabled bool
	Servers []ServerConfig
}

type ServerConfig struct {
	ID        string
	Name      string
	Enabled   bool
	Transport string
	Command   string
	Args      []string
	Env       map[string]string
	// Environ is the environment of a stdio server before Env; nil inherits
	// the daemon's.
	Environ  []string
	Endpoint string
	// Headers go with every request to an http server; BearerTokenEnv names
	// the variable whose value it gets as a bearer token.
	Headers        map[string]string
	BearerTokenEnv string
	// OAuthClientID and OAuthClientSecret are a client registered for the
	// server by hand; without them a sign-in registers one dynamically.
	OAuthClientID     string
	OAuthClientSecret string
	ToolPrefix        string
	ReadOnly          bool
	Timeout           time.Duration
}

func NormalizeConfig(cfg Config) Config {
	servers := make([]ServerConfig, 0, len(cfg.Servers))
	seen := map[string]struct{}{}
	for _, server := range cfg.Servers {
		server.ID = SanitizeToolPart(server.ID)
		server.Name = strings.TrimSpace(server.Name)
		if server.Transport != TransportHTTP {
			server.Transport = TransportStdio
		}
		server.Command = strings.TrimSpace(server.Command)
		server.Endpoint = strings.TrimRight(strings.TrimSpace(server.Endpoint), "/")
		server.ToolPrefix = SanitizeToolPart(server.ToolPrefix)
		if server.ToolPrefix == "" {
			server.ToolPrefix = server.ID
		}
		server.Args = textutil.NonBlank(server.Args...)
		server.Env = trimMap(server.Env)
		if server.ID == "" {
			continue
		}
		if _, ok := seen[server.ID]; ok {
			continue
		}
		if server.Transport == TransportHTTP {
			if server.Endpoint == "" {
				continue
			}
		} else if server.Command == "" {
			continue
		}
		seen[server.ID] = struct{}{}
		servers = append(servers, server)
	}
	cfg.Servers = servers
	return cfg
}

func trimMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key != "" && value != "" {
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
