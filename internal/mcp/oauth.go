package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Suren878/matrixclaw/internal/textutil"
)

// ErrSignInRequired is a connect the server refused for want of a sign-in.
var ErrSignInRequired = errors.New("the server asks for sign-in: choose Sign in on its screen in /modules mcp")

// errMoreAccessRequired is a call the server refused because the sign-in
// does not grant the scope it needs.
var errMoreAccessRequired = errors.New("the server asks for more access: sign in again on its screen in /modules mcp")

const (
	signInLifetime = 10 * time.Minute
	signInLimit    = 16
	refreshSkew    = time.Minute
)

// OAuth signs the daemon in to http MCP servers as the MCP authorization spec
// asks (protected resource metadata, authorization code with PKCE, resource
// indicators, dynamic registration) and keeps clients and tokens in its store.
type OAuth struct {
	path   string
	client *http.Client
	now    func() time.Time
	mu     sync.Mutex
	// pending are the sign-ins waiting for their callback, by state.
	pending map[string]signIn
}

// signIn is a sign-in between its authorization URL and its callback.
type signIn struct {
	serverID     string
	record       oauthRecord
	verifier     string
	issSupported bool
	expires      time.Time
}

// NewOAuth keeps its tokens at path; a nil client gets a 15 s timeout.
func NewOAuth(path string, client *http.Client) *OAuth {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &OAuth{path: path, client: client, now: time.Now, pending: map[string]signIn{}}
}

// SignedIn reports whether the store holds tokens for server's endpoint.
func (o *OAuth) SignedIn(server ServerConfig) bool {
	file, err := readStore(o.path)
	record, ok := file.Servers[server.ID]
	return err == nil && ok && record.Endpoint == server.Endpoint && (record.AccessToken != "" || record.RefreshToken != "")
}

// StepUpRequired reports whether a call to server's endpoint was refused for
// a scope the sign-in does not grant.
func (o *OAuth) StepUpRequired(server ServerConfig) bool {
	file, err := readStore(o.path)
	record, ok := file.Servers[server.ID]
	return err == nil && ok && record.Endpoint == server.Endpoint && len(record.StepUp) > 0
}

// requireScopes records the scopes a call to server was refused for and
// returns the error the call fails with.
func (o *OAuth) requireScopes(ctx context.Context, server ServerConfig, scopes []string) error {
	refused := fmt.Errorf("%w (scope %q)", errMoreAccessRequired, strings.Join(scopes, " "))
	err := updateStore(ctx, o.path, func(file *oauthFile) error {
		if record, ok := file.Servers[server.ID]; ok && record.Endpoint == server.Endpoint {
			record.StepUp = scopes
			file.Servers[server.ID] = record
		}
		return nil
	})
	return errors.Join(refused, err)
}

// SignOut forgets the server's client and tokens.
func (o *OAuth) SignOut(ctx context.Context, serverID string) error {
	return updateStore(ctx, o.path, func(file *oauthFile) error {
		delete(file.Servers, serverID)
		return nil
	})
}

// BeginSignIn discovers the server's authorization server, registers a
// client when it must and returns the URL the user opens to approve access;
// the authorization server sends the browser to redirectURL afterwards.
func (o *OAuth) BeginSignIn(ctx context.Context, server ServerConfig, redirectURL string) (string, error) {
	challenge, err := o.probe(ctx, server)
	if err != nil {
		return "", err
	}
	resource, prm, err := o.resourceMetadata(ctx, server.Endpoint, challenge["resource_metadata"])
	if err != nil {
		return "", err
	}
	if len(prm.AuthorizationServers) == 0 {
		return "", errors.New("mcp oauth: the protected resource metadata names no authorization server")
	}
	meta, err := o.authServerMetadata(ctx, prm.AuthorizationServers[0])
	if err != nil {
		return "", err
	}
	if !slices.Contains(meta.CodeChallengeMethodsSupported, "S256") {
		return "", fmt.Errorf("mcp oauth: %s does not offer PKCE with S256; refusing to sign in", meta.Issuer)
	}
	record, err := o.oauthClient(ctx, server, meta, redirectURL)
	if err != nil {
		return "", err
	}
	record.Endpoint, record.Resource, record.Issuer, record.TokenURL, record.RedirectURL = server.Endpoint, resource, meta.Issuer, meta.TokenEndpoint, redirectURL
	record.Scopes = strings.Fields(challenge["scope"])
	if len(record.Scopes) == 0 {
		record.Scopes = prm.ScopesSupported
	}
	if file, err := readStore(o.path); err == nil {
		if earlier, ok := file.Servers[server.ID]; ok && earlier.Endpoint == server.Endpoint && len(earlier.StepUp) > 0 {
			record.Scopes = unionScopes(earlier.Scopes, record.Scopes, earlier.StepUp)
		}
	}
	if slices.Contains(meta.ScopesSupported, "offline_access") && !slices.Contains(record.Scopes, "offline_access") {
		record.Scopes = append(slices.Clone(record.Scopes), "offline_access")
	}

	verifier := rand.Text() + rand.Text()
	state := rand.Text()
	digest := sha256.Sum256([]byte(verifier))
	authorize, err := url.Parse(meta.AuthorizationEndpoint)
	if err != nil {
		return "", fmt.Errorf("mcp oauth: authorization endpoint: %w", err)
	}
	query := authorize.Query()
	query.Set("response_type", "code")
	query.Set("client_id", record.ClientID)
	query.Set("redirect_uri", redirectURL)
	query.Set("state", state)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(digest[:]))
	query.Set("code_challenge_method", "S256")
	query.Set("resource", resource)
	if len(record.Scopes) > 0 {
		query.Set("scope", strings.Join(record.Scopes, " "))
	}
	authorize.RawQuery = query.Encode()

	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.now()
	for id, pending := range o.pending {
		if now.After(pending.expires) || pending.serverID == server.ID {
			delete(o.pending, id)
		}
	}
	if len(o.pending) >= signInLimit {
		return "", errors.New("mcp oauth: too many sign-ins in progress")
	}
	o.pending[state] = signIn{serverID: server.ID, record: record, verifier: verifier, issSupported: meta.IssParameterSupported, expires: now.Add(signInLifetime)}
	return authorize.String(), nil
}

// CompleteSignIn takes the query of the redirect the authorization server
// sent, checks its state and issuer, trades the code for tokens and stores
// them; it returns the id of the server signed in.
func (o *OAuth) CompleteSignIn(ctx context.Context, callback url.Values) (string, error) {
	o.mu.Lock()
	pending, ok := o.pending[callback.Get("state")]
	if ok {
		delete(o.pending, callback.Get("state"))
	}
	o.mu.Unlock()
	if !ok || o.now().After(pending.expires) {
		return "", errors.New("mcp oauth: this sign-in is unknown or expired; start it again")
	}
	record := pending.record
	// RFC 9207 as the MCP spec tabulates it: a present iss must match; an
	// absent one is refused only where the server promised to send it.
	if iss, present := callback["iss"]; present && (len(iss) != 1 || iss[0] != record.Issuer) {
		return "", errors.New("mcp oauth: the response came from another issuer; refusing it")
	} else if !present && pending.issSupported {
		return "", errors.New("mcp oauth: the response lacks the issuer the server promised; refusing it")
	}
	if code := callback.Get("error"); code != "" {
		return "", fmt.Errorf("mcp oauth: authorization refused: %s", textutil.FirstNonEmpty(callback.Get("error_description"), code))
	}
	code := callback.Get("code")
	if code == "" {
		return "", errors.New("mcp oauth: the response carries no authorization code")
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {record.RedirectURL},
		"code_verifier": {pending.verifier},
	}
	tokens, err := o.tokenRequest(ctx, record, form)
	if err != nil {
		return "", err
	}
	record = o.withTokens(record, tokens)
	if err := updateStore(ctx, o.path, func(file *oauthFile) error {
		file.Servers[pending.serverID] = record
		return nil
	}); err != nil {
		return "", err
	}
	return pending.serverID, nil
}

// ParseCallback reads the address a browser ended on after approving, or
// just its query, as the user pastes it.
func ParseCallback(input string) (url.Values, error) {
	input = strings.TrimSpace(input)
	if _, query, ok := strings.Cut(input, "?"); ok {
		input = query
	}
	input, _, _ = strings.Cut(input, "#")
	values, err := url.ParseQuery(input)
	if err != nil || values.Get("state") == "" {
		return nil, errors.New("mcp oauth: paste the whole address the browser ended on, with its code and state")
	}
	return values, nil
}

// accessToken is the server's current access token, refreshed when it is
// about to expire; "" when the daemon is not signed in to this endpoint or
// the refresh was refused.
func (o *OAuth) accessToken(ctx context.Context, server ServerConfig) (string, error) {
	file, err := readStore(o.path)
	if err != nil {
		return "", err
	}
	record, ok := file.Servers[server.ID]
	if !ok || record.Endpoint != server.Endpoint {
		return "", nil
	}
	if record.AccessToken != "" && (record.Expiry.IsZero() || o.now().Add(refreshSkew).Before(record.Expiry)) {
		return record.AccessToken, nil
	}
	if record.RefreshToken == "" {
		return "", nil
	}
	var token string
	err = updateStore(ctx, o.path, func(file *oauthFile) error {
		current, ok := file.Servers[server.ID]
		if !ok || current.Endpoint != server.Endpoint {
			return nil
		}
		if current.AccessToken != "" && o.now().Add(refreshSkew).Before(current.Expiry) {
			token = current.AccessToken
			return nil
		}
		tokens, err := o.tokenRequest(ctx, current, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {current.RefreshToken}})
		var refused *tokenError
		if errors.As(err, &refused) {
			current.AccessToken, current.RefreshToken = "", ""
			file.Servers[server.ID] = current
			return nil
		}
		if err != nil {
			return err
		}
		current = o.withTokens(current, tokens)
		file.Servers[server.ID] = current
		token = current.AccessToken
		return nil
	})
	return token, err
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// tokenError is the authorization server refusing a grant.
type tokenError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *tokenError) Error() string {
	return "mcp oauth: token request refused: " + textutil.FirstNonEmpty(e.Description, e.Code)
}

// withTokens is record holding tokens; a response without a refresh token
// keeps the one record had.
func (o *OAuth) withTokens(record oauthRecord, tokens tokenResponse) oauthRecord {
	record.AccessToken = tokens.AccessToken
	if tokens.RefreshToken != "" {
		record.RefreshToken = tokens.RefreshToken
	}
	record.Expiry = time.Time{}
	if tokens.ExpiresIn > 0 {
		record.Expiry = o.now().Add(time.Duration(tokens.ExpiresIn) * time.Second)
	}
	if scopes := strings.Fields(tokens.Scope); len(scopes) > 0 {
		record.Scopes = scopes
	}
	return record
}

// tokenRequest posts a grant to the token endpoint with the resource and the
// client's authentication.
func (o *OAuth) tokenRequest(ctx context.Context, record oauthRecord, form url.Values) (tokenResponse, error) {
	form.Set("resource", record.Resource)
	if record.AuthMethod != "client_secret_basic" {
		form.Set("client_id", record.ClientID)
	}
	if record.AuthMethod == "client_secret_post" {
		form.Set("client_secret", record.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, record.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if record.AuthMethod == "client_secret_basic" {
		req.SetBasicAuth(url.QueryEscape(record.ClientID), url.QueryEscape(record.ClientSecret))
	}
	res, err := o.client.Do(req)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("mcp oauth: token request: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("mcp oauth: token request: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		refused := &tokenError{}
		if json.Unmarshal(raw, refused) == nil && refused.Code != "" {
			return tokenResponse{}, refused
		}
		return tokenResponse{}, fmt.Errorf("mcp oauth: token request: status %d", res.StatusCode)
	}
	var tokens tokenResponse
	if err := json.Unmarshal(raw, &tokens); err != nil || tokens.AccessToken == "" {
		return tokenResponse{}, errors.New("mcp oauth: the token response carries no access token")
	}
	if tokens.TokenType != "" && !strings.EqualFold(tokens.TokenType, "bearer") {
		return tokenResponse{}, fmt.Errorf("mcp oauth: unsupported token type %q", tokens.TokenType)
	}
	return tokens, nil
}

// unionScopes lists every scope of lists once, in first-seen order.
func unionScopes(lists ...[]string) []string {
	var out []string
	for _, list := range lists {
		for _, scope := range list {
			if !slices.Contains(out, scope) {
				out = append(out, scope)
			}
		}
	}
	return out
}

// probe sends the server an unauthenticated initialize and returns the
// parameters of the Bearer challenge its 401 answer carries.
func (o *OAuth) probe(ctx context.Context, server ServerConfig) (map[string]string, error) {
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"matrixclaw","version":"1.0.0"}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.Endpoint, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	for name, value := range server.Headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := o.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp oauth: reach %s: %w", server.Endpoint, err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		return nil, fmt.Errorf("mcp oauth: %s answered %d, not 401: it does not ask for sign-in", server.Endpoint, res.StatusCode)
	}
	return bearerChallenge(res.Header.Values("WWW-Authenticate")), nil
}

// bearerChallenge is the auth-params of the Bearer challenge in headers.
func bearerChallenge(headers []string) map[string]string {
	params := map[string]string{}
	for _, header := range headers {
		rest := strings.TrimSpace(header)
		scheme, after, _ := strings.Cut(rest, " ")
		if !strings.EqualFold(scheme, "bearer") {
			continue
		}
		rest = after
		for rest = strings.TrimLeft(rest, " ,"); rest != ""; rest = strings.TrimLeft(rest, " ,") {
			name, after, ok := strings.Cut(rest, "=")
			if !ok {
				break
			}
			name, rest = strings.ToLower(strings.TrimSpace(name)), strings.TrimLeft(after, " ")
			var value string
			if strings.HasPrefix(rest, `"`) {
				var b strings.Builder
				i := 1
				for ; i < len(rest) && rest[i] != '"'; i++ {
					if rest[i] == '\\' && i+1 < len(rest) {
						i++
					}
					b.WriteByte(rest[i])
				}
				value, rest = b.String(), rest[min(i+1, len(rest)):]
			} else {
				value, rest, _ = strings.Cut(rest, ",")
				value = strings.TrimSpace(value)
			}
			params[name] = value
		}
		return params
	}
	return params
}

type resourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported"`
}

// resourceMetadata finds the server's protected resource metadata (RFC 9728):
// at the URL its challenge named, else at the well-known path of the
// endpoint, else at the root. The resource must be the endpoint or a prefix
// of it on the same origin; it is the resource tokens are asked for.
func (o *OAuth) resourceMetadata(ctx context.Context, endpoint, hinted string) (string, resourceMetadata, error) {
	target, err := url.Parse(endpoint)
	if err != nil {
		return "", resourceMetadata{}, err
	}
	var candidates []string
	if hinted != "" {
		candidates = append(candidates, hinted)
	}
	if path := strings.Trim(target.Path, "/"); path != "" {
		candidates = append(candidates, target.Scheme+"://"+target.Host+"/.well-known/oauth-protected-resource/"+path)
	}
	candidates = append(candidates, target.Scheme+"://"+target.Host+"/.well-known/oauth-protected-resource")
	var problems []error
	for _, candidate := range candidates {
		var prm resourceMetadata
		if err := o.getJSON(ctx, candidate, &prm); err != nil {
			problems = append(problems, err)
			continue
		}
		if !resourceCovers(prm.Resource, target) {
			return "", resourceMetadata{}, fmt.Errorf("mcp oauth: metadata at %s is for %q, not %s", candidate, prm.Resource, endpoint)
		}
		for _, server := range prm.AuthorizationServers {
			if err := secureURL(server); err != nil {
				return "", resourceMetadata{}, fmt.Errorf("mcp oauth: authorization server: %w", err)
			}
		}
		return strings.TrimRight(prm.Resource, "/"), prm, nil
	}
	return "", resourceMetadata{}, fmt.Errorf("mcp oauth: no protected resource metadata: %w", errors.Join(problems...))
}

// resourceCovers reports whether resource names target: same origin, and its
// path is target's or a parent of it.
func resourceCovers(resource string, target *url.URL) bool {
	parsed, err := url.Parse(resource)
	if err != nil || parsed.Fragment != "" || !strings.EqualFold(parsed.Scheme, target.Scheme) || !strings.EqualFold(parsed.Host, target.Host) {
		return false
	}
	base, path := strings.TrimRight(parsed.Path, "/"), strings.TrimRight(target.Path, "/")
	return base == "" || path == base || strings.HasPrefix(path, base+"/")
}

type authServerMeta struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	ScopesSupported                   []string `json:"scopes_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	IssParameterSupported             bool     `json:"authorization_response_iss_parameter_supported"`
}

// authServerMetadata fetches the issuer's metadata at the OAuth and then the
// OpenID Connect well-known URLs, in the order the MCP spec gives; the
// document's issuer must be the one asked for.
func (o *OAuth) authServerMetadata(ctx context.Context, issuer string) (authServerMeta, error) {
	parsed, err := url.Parse(issuer)
	if err != nil {
		return authServerMeta{}, err
	}
	origin, path := parsed.Scheme+"://"+parsed.Host, strings.Trim(parsed.Path, "/")
	candidates := []string{origin + "/.well-known/oauth-authorization-server", origin + "/.well-known/openid-configuration"}
	if path != "" {
		candidates = []string{
			origin + "/.well-known/oauth-authorization-server/" + path,
			origin + "/.well-known/openid-configuration/" + path,
			origin + "/" + path + "/.well-known/openid-configuration",
		}
	}
	var problems []error
	for _, candidate := range candidates {
		var meta authServerMeta
		if err := o.getJSON(ctx, candidate, &meta); err != nil {
			problems = append(problems, err)
			continue
		}
		if meta.Issuer != issuer {
			return authServerMeta{}, fmt.Errorf("mcp oauth: metadata at %s names issuer %q, not %q", candidate, meta.Issuer, issuer)
		}
		for _, endpoint := range []string{meta.AuthorizationEndpoint, meta.TokenEndpoint} {
			if err := secureURL(endpoint); err != nil {
				return authServerMeta{}, fmt.Errorf("mcp oauth: %s: %w", issuer, err)
			}
		}
		if meta.RegistrationEndpoint != "" {
			if err := secureURL(meta.RegistrationEndpoint); err != nil {
				return authServerMeta{}, fmt.Errorf("mcp oauth: %s: %w", issuer, err)
			}
		}
		return meta, nil
	}
	return authServerMeta{}, fmt.Errorf("mcp oauth: no metadata for %s: %w", issuer, errors.Join(problems...))
}

// oauthClient is the OAuth client to sign in with: the one configured for the
// server, else the one registered earlier with this issuer for this
// redirect, else a new dynamic registration.
func (o *OAuth) oauthClient(ctx context.Context, server ServerConfig, meta authServerMeta, redirectURL string) (oauthRecord, error) {
	if server.OAuthClientID != "" {
		record := oauthRecord{ClientID: server.OAuthClientID, ClientSecret: server.OAuthClientSecret, AuthMethod: "none"}
		if record.ClientSecret != "" {
			record.AuthMethod = "client_secret_basic"
			if slices.Contains(meta.TokenEndpointAuthMethodsSupported, "client_secret_post") {
				record.AuthMethod = "client_secret_post"
			}
		}
		return record, nil
	}
	if file, err := readStore(o.path); err == nil {
		if earlier, ok := file.Servers[server.ID]; ok && earlier.Registered && earlier.Issuer == meta.Issuer && earlier.RedirectURL == redirectURL {
			return oauthRecord{ClientID: earlier.ClientID, ClientSecret: earlier.ClientSecret, AuthMethod: earlier.AuthMethod, Registered: true}, nil
		}
	}
	if meta.RegistrationEndpoint == "" {
		return oauthRecord{}, fmt.Errorf("mcp oauth: %s offers no client registration; set the server's OAuth client ID", meta.Issuer)
	}
	request, _ := json.Marshal(map[string]any{
		"client_name":                "MatrixClaw",
		"redirect_uris":              []string{redirectURL},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"application_type":           "native",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, meta.RegistrationEndpoint, bytes.NewReader(request))
	if err != nil {
		return oauthRecord{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := o.client.Do(req)
	if err != nil {
		return oauthRecord{}, fmt.Errorf("mcp oauth: register client: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusCreated && res.StatusCode != http.StatusOK {
		return oauthRecord{}, fmt.Errorf("mcp oauth: register client: status %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	var registered struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthMethod   string `json:"token_endpoint_auth_method"`
	}
	if err := json.Unmarshal(raw, &registered); err != nil || registered.ClientID == "" {
		return oauthRecord{}, errors.New("mcp oauth: the registration response carries no client id")
	}
	method := textutil.FirstNonEmpty(registered.AuthMethod, "none")
	if registered.ClientSecret == "" {
		method = "none"
	} else if method == "none" {
		method = "client_secret_basic"
	}
	return oauthRecord{ClientID: registered.ClientID, ClientSecret: registered.ClientSecret, AuthMethod: method, Registered: true}, nil
}

// getJSON fetches a metadata document over HTTPS (plain HTTP only from a
// loopback host).
func (o *OAuth) getJSON(ctx context.Context, address string, out any) error {
	if err := secureURL(address); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := o.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", address, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: status %d", address, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("%s: %w", address, err)
	}
	return nil
}

// secureURL refuses an authorization URL that is not HTTPS, except plain
// HTTP to a loopback host.
func secureURL(address string) error {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("%q is not an absolute URL", address)
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		host := parsed.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("%s is not HTTPS", address)
}
