package webtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Suren878/matrixclaw/internal/permission"
	"github.com/Suren878/matrixclaw/internal/tools"
	"golang.org/x/net/http/httpguts"
)

const (
	httpRequestToolName = "http_request"
	maxRequestBytes     = 1 << 20
	maxResponseBytes    = 1 << 20
)

type httpRequestParams struct {
	URL     string            `json:"url"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	Timeout int               `json:"timeout_seconds,omitempty"`
}

type httpRequestExecutor struct{}

// NewRequestTool sends an authorized API request and returns its HTTP response.
func NewRequestTool() tools.Executor { return httpRequestExecutor{} }

func (httpRequestExecutor) Spec() tools.Spec {
	return tools.Spec{
		ID:              httpRequestToolName,
		Description:     "Send an HTTP API request, including authenticated GET, POST, PUT, PATCH and DELETE, to a public http(s) URL. Use this to carry out user-authorized API actions such as creating an account; send the supplied API key in headers (HTTPS required for credentials). body is a raw string, usually JSON. Returns status_code, selected response headers and the response body, including API errors. Does not follow redirects. Private and loopback addresses are refused. A timeout does not prove that a write failed: check the resource before retrying it. Requests follow the session's permission rules.",
		Effect:          tools.EffectMutation,
		Asks:            true,
		Namespace:       namespaceCoreWeb,
		Category:        tools.CategoryWeb,
		InputJSONSchema: httpRequestInputSchema,
	}
}

func (httpRequestExecutor) PermissionSubject(call tools.Call) permission.Subject {
	return urlPermissionSubject(call)
}

func (httpRequestExecutor) Preview(_ context.Context, call tools.Call) (tools.ApprovalRequest, error) {
	params, target, err := parseHTTPRequest(call.Args)
	if err != nil {
		return tools.ApprovalRequest{}, tools.InvalidArgs(httpRequestToolName, err)
	}
	// Query strings, headers and bodies may contain credentials.
	target.RawQuery, target.ForceQuery = "", false
	return tools.ApprovalRequest{
		Description: params.Method + " " + target.String(),
		Params:      map[string]any{"method": params.Method, "url": target.String(), "body_bytes": len(params.Body)},
	}, nil
}

func parseHTTPRequest(raw json.RawMessage) (httpRequestParams, *url.URL, error) {
	var p httpRequestParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, nil, fmt.Errorf("invalid request arguments")
	}
	p.URL = strings.TrimSpace(p.URL)
	u, err := url.Parse(p.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return p, nil, fmt.Errorf("url must be an absolute http or https URL")
	}
	if u.User != nil {
		return p, nil, fmt.Errorf("put credentials in headers, not in the URL")
	}
	p.Method = strings.ToUpper(strings.TrimSpace(p.Method))
	if p.Method == "" {
		p.Method = http.MethodGet
	}
	switch p.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
	default:
		return p, nil, fmt.Errorf("method must be GET, HEAD, POST, PUT, PATCH, DELETE or OPTIONS")
	}
	if len(p.Body) > maxRequestBytes {
		return p, nil, fmt.Errorf("request body exceeds 1 MiB")
	}
	if len(p.Headers) > 64 {
		return p, nil, fmt.Errorf("too many headers (maximum 64)")
	}
	headerBytes := 0
	headers := make(map[string]string, len(p.Headers))
	for name, value := range p.Headers {
		if len(name) >= 2 && strings.ContainsRune("'\"`", rune(name[0])) && name[len(name)-1] == name[0] {
			name = name[1 : len(name)-1]
		}
		if strings.Trim(name, "'\"`") != name {
			return p, nil, fmt.Errorf("header name has unmatched or repeated quotes; use headers: {\"X-Agent-Key\":\"<key>\"}")
		}
		canonical := http.CanonicalHeaderKey(name)
		_, duplicate := headers[canonical]
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) || duplicate {
			return p, nil, fmt.Errorf("invalid or duplicate header name or value")
		}
		headers[canonical] = value
		headerBytes += len(name) + len(value)
		switch canonical {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer", "Te", "Proxy-Authorization", "Proxy-Connection":
			return p, nil, fmt.Errorf("header %s is managed by the HTTP client", canonical)
		}
		if credentialHeader(name) && u.Scheme != "https" {
			return p, nil, fmt.Errorf("credential headers require HTTPS")
		}
	}
	if headerBytes > 64<<10 {
		return p, nil, fmt.Errorf("headers exceed 64 KiB")
	}
	p.Headers = headers
	if p.Timeout == 0 {
		p.Timeout = 30
	}
	if p.Timeout < 1 || p.Timeout > 60 {
		return p, nil, fmt.Errorf("timeout_seconds must be between 1 and 60")
	}
	return p, u, nil
}

func credentialHeader(name string) bool {
	name = strings.ToLower(name)
	return name == "authorization" || name == "cookie" || strings.Contains(name, "key") || strings.Contains(name, "token") || strings.Contains(name, "secret")
}

func (httpRequestExecutor) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	p, _, err := parseHTTPRequest(call.Args)
	if err != nil {
		return tools.Result{}, tools.InvalidArgs(httpRequestToolName, err)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.Timeout)*time.Second)
	defer cancel()
	if err := validatePublicURL(ctx, p.URL); err != nil {
		return requestFailure(err), nil
	}
	req, err := http.NewRequestWithContext(ctx, p.Method, p.URL, strings.NewReader(p.Body))
	if err != nil {
		return requestFailure(fmt.Errorf("cannot build HTTP request")), nil
	}
	req.Header.Set("User-Agent", "matrixclaw/1.0 (+https://github.com/Suren878/matrixclaw)")
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
	if p.Body != "" {
		contentType := "text/plain; charset=utf-8"
		if json.Valid([]byte(p.Body)) {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	for name, value := range p.Headers {
		req.Header.Set(name, value)
	}
	client := &http.Client{
		Transport: webFetchTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return requestFailure(err), nil
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	truncated := len(body) > maxResponseBytes
	if truncated {
		// A size limit can cut the last UTF-8 character.
		end := maxResponseBytes
		for end > maxResponseBytes-utf8.UTFMax && !utf8.RuneStart(body[end]) {
			end--
		}
		body = body[:end]
	}
	headers := make(map[string]string)
	for _, name := range []string{"Content-Type", "Location", "Retry-After", "X-Request-Id"} {
		if value := resp.Header.Get(name); value != "" {
			headers[name] = value
		}
	}
	response := map[string]any{
		"status_code": resp.StatusCode, "headers": headers, "body": string(body), "truncated": truncated,
	}
	status := tools.ResultStatusSuccess
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		status = tools.ResultStatusError
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		response["redirect_not_followed"] = true
	}
	if !utf8.Valid(body) || strings.ContainsRune(string(body), 0) {
		response["body"] = ""
		response["error"] = "non-text response omitted; this tool reads UTF-8 text and JSON"
		status = tools.ResultStatusError
	}
	if readErr != nil {
		response["error"] = "response body incomplete; the server may have applied the request"
		status = tools.ResultStatusError
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return tools.Result{}, err
	}
	return tools.Result{Content: string(encoded), Status: status}, nil
}

func requestFailure(err error) tools.Result {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return tools.Result{
		Content: "http_request failed: " + err.Error() + ". If this was a write, check whether the server applied it before retrying.",
		Status:  tools.ResultStatusError,
	}
}
