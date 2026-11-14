package mcp

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/textutil"
)

// httpTransport is the streamable HTTP transport of cfg, sending its headers
// and the bearer token its variable holds with every request.
func httpTransport(cfg ServerConfig) (sdk.Transport, error) {
	headers := maps.Clone(cfg.Headers)
	if headers == nil {
		headers = map[string]string{}
	}
	if cfg.BearerTokenEnv != "" {
		token := strings.TrimSpace(os.Getenv(cfg.BearerTokenEnv))
		if token == "" {
			return nil, fmt.Errorf("mcp: %s: bearer token variable %s is not set", textutil.FirstNonEmpty(cfg.Name, cfg.ID), cfg.BearerTokenEnv)
		}
		headers["Authorization"] = "Bearer " + token
	}
	client := &http.Client{Transport: headerTransport{base: http.DefaultTransport, headers: headers}}
	return &sdk.StreamableClientTransport{Endpoint: cfg.Endpoint, HTTPClient: client}, nil
}

// headerTransport sets fixed headers on every request it sends.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(t.headers) > 0 {
		req = req.Clone(req.Context())
		for name, value := range t.headers {
			req.Header.Set(name, value)
		}
	}
	return t.base.RoundTrip(req)
}
