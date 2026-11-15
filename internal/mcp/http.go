package mcp

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"strings"
	"sync/atomic"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/textutil"
)

// httpTransport is the streamable HTTP transport of cfg. Every request gets
// its headers and, unless they hold one, an Authorization header: the bearer
// token its variable holds or the OAuth access token of a sign-in. refused is
// set when the server answers 401; a 403 insufficient_scope to a sign-in
// fails the request with ErrMoreAccessRequired.
func httpTransport(cfg ServerConfig, auth *OAuth, refused *atomic.Bool) (sdk.Transport, error) {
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
	transport := &headerTransport{base: http.DefaultTransport, headers: headers, refused: refused}
	if _, ok := headers["Authorization"]; !ok && auth != nil {
		transport.token = func(ctx context.Context) (string, error) { return auth.accessToken(ctx, cfg) }
		transport.stepUp = func(ctx context.Context, scopes []string) error { return auth.requireScopes(ctx, cfg, scopes) }
	}
	return &sdk.StreamableClientTransport{Endpoint: cfg.Endpoint, HTTPClient: &http.Client{Transport: transport}}, nil
}

type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
	token   func(context.Context) (string, error)
	stepUp  func(context.Context, []string) error
	refused *atomic.Bool
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for name, value := range t.headers {
		req.Header.Set(name, value)
	}
	if t.token != nil {
		token, err := t.token(req.Context())
		if err != nil {
			return nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	res, err := t.base.RoundTrip(req)
	if err == nil && res.StatusCode == http.StatusUnauthorized {
		t.refused.Store(true)
	}
	if err == nil && res.StatusCode == http.StatusForbidden && t.stepUp != nil {
		if challenge := bearerChallenge(res.Header.Values("WWW-Authenticate")); challenge["error"] == "insufficient_scope" {
			_ = res.Body.Close()
			return nil, t.stepUp(req.Context(), strings.Fields(challenge["scope"]))
		}
	}
	return res, err
}
