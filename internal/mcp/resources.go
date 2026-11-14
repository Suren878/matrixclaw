package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/permission"
	"github.com/Suren878/matrixclaw/internal/textutil"
	"github.com/Suren878/matrixclaw/internal/tools"
)

// Resource tool IDs; they do not start with "mcp_", so no server's tool
// takes them.
const (
	ListResourcesTool = "list_mcp_resources"
	ReadResourceTool  = "read_mcp_resource"
)

// ID is the server's id.
func (s *Session) ID() string { return s.server.ID }

// requestTimeout bounds one request: the server's timeout, else 2 minutes.
func (s *Session) requestTimeout() time.Duration {
	if s.server.Timeout > 0 {
		return s.server.Timeout
	}
	return 2 * time.Minute
}

// ListResources is one page of the server's resources and its resource
// templates, as text for the model.
func (s *Session) ListResources(ctx context.Context, cursor string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.requestTimeout())
	defer cancel()
	var page *sdk.ListResourcesResult
	var templates []*sdk.ResourceTemplate
	err := s.do(ctx, func(conn *sdk.ClientSession) error {
		var err error
		if page, err = conn.ListResources(ctx, &sdk.ListResourcesParams{Cursor: cursor}); err != nil {
			return err
		}
		if cursor == "" {
			if listed, err := conn.ListResourceTemplates(ctx, nil); err == nil {
				templates = listed.ResourceTemplates
			}
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("mcp: list resources of %s: %w", s.Name(), err)
	}
	var b strings.Builder
	for _, resource := range page.Resources {
		b.WriteString(resourceLine(resource.URI, resource.Name, resource.Title, resource.MIMEType, resource.Description))
	}
	for _, template := range templates {
		b.WriteString("template " + resourceLine(template.URITemplate, template.Name, template.Title, template.MIMEType, template.Description))
	}
	if b.Len() == 0 {
		b.WriteString("The server lists no resources.\n")
	}
	if page.NextCursor != "" {
		b.WriteString("More resources: call again with cursor " + page.NextCursor + "\n")
	}
	return b.String(), nil
}

func resourceLine(uri, name, title, mime, description string) string {
	line := uri
	if label := strings.TrimSpace(textutil.FirstNonEmpty(title, name)); label != "" {
		line += " — " + label
	}
	if mime != "" {
		line += " (" + mime + ")"
	}
	if description = strings.Join(strings.Fields(description), " "); description != "" {
		line += ": " + description
	}
	return line + "\n"
}

// ReadResource reads a resource: text as it is, binary contents as a
// placeholder naming their type and size.
func (s *Session) ReadResource(ctx context.Context, uri string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.requestTimeout())
	defer cancel()
	var result *sdk.ReadResourceResult
	err := s.do(ctx, func(conn *sdk.ClientSession) error {
		var err error
		result, err = conn.ReadResource(ctx, &sdk.ReadResourceParams{URI: uri})
		return err
	})
	if err != nil {
		return "", fmt.Errorf("mcp: read %s from %s: %w", uri, s.Name(), err)
	}
	parts := make([]string, 0, len(result.Contents))
	for _, content := range result.Contents {
		parts = append(parts, resourceContentText(content))
	}
	return strings.Join(parts, "\n\n"), nil
}

func resourceContentText(content *sdk.ResourceContents) string {
	if content == nil {
		return ""
	}
	if content.Text != "" || len(content.Blob) == 0 {
		return content.Text
	}
	return fmt.Sprintf("<blob mime=%s bytes=%d>", textutil.FirstNonEmpty(content.MIMEType, "application/octet-stream"), len(content.Blob))
}

// ResourceTools are list_mcp_resources and read_mcp_resource over servers,
// the connected servers that serve resources; none without such a server.
func ResourceTools(servers []*Session) []tools.Executor {
	if len(servers) == 0 {
		return nil
	}
	ids := make([]string, 0, len(servers))
	for _, server := range servers {
		ids = append(ids, server.ID())
	}
	slices.Sort(ids)
	list := tools.Spec{
		ID:              ListResourcesTool,
		Description:     "List the resources (files, records, documents) an MCP server offers to read with " + ReadResourceTool + ". Servers: " + strings.Join(ids, ", ") + ".",
		InputJSONSchema: resourceSchema(ids, `"cursor":{"type":"string","description":"The cursor a previous page ended with."}`),
	}
	read := tools.Spec{
		ID:              ReadResourceTool,
		Description:     "Read one resource of an MCP server by its URI, as " + ListResourcesTool + " lists it. Servers: " + strings.Join(ids, ", ") + ".",
		InputJSONSchema: resourceSchema(ids, `"uri":{"type":"string","description":"The resource URI."}`, "uri"),
	}
	byID := map[string]*Session{}
	for _, server := range servers {
		byID[server.ID()] = server
	}
	return []tools.Executor{resourceTool{spec: resourceSpec(list), servers: byID}, resourceTool{spec: resourceSpec(read), servers: byID}}
}

func resourceSpec(spec tools.Spec) tools.Spec {
	spec.Effect = tools.EffectReadOnly
	spec.Namespace = "mcp.resources"
	spec.Category = tools.CategoryWeb
	return spec
}

func resourceSchema(ids []string, property string, required ...string) json.RawMessage {
	enum, _ := json.Marshal(ids)
	need, _ := json.Marshal(append([]string{"server"}, required...))
	return json.RawMessage(`{"type":"object","properties":{"server":{"type":"string","enum":` + string(enum) + `},` + property + `},"required":` + string(need) + `,"additionalProperties":false}`)
}

// resourceTool lists or reads the resources of the servers it names.
type resourceTool struct {
	spec    tools.Spec
	servers map[string]*Session
}

type resourceArgs struct {
	Server string `json:"server"`
	URI    string `json:"uri"`
	Cursor string `json:"cursor"`
}

func (t resourceTool) Spec() tools.Spec { return t.spec }

// PermissionSubject names the server and the request as "server__request",
// so rules on a server's tools ("github__*") cover its resources too.
func (t resourceTool) PermissionSubject(call tools.Call) permission.Subject {
	var args resourceArgs
	_ = json.Unmarshal(call.Args, &args)
	request := "list_resources"
	if t.spec.ID == ReadResourceTool {
		request = "read_resource"
	}
	return permission.Subject{Kind: permission.KindName, Value: args.Server + "__" + request}
}

// ConcurrencyKey is the server's, whose requests run one at a time anyway.
func (t resourceTool) ConcurrencyKey(call tools.Call) string {
	var args resourceArgs
	_ = json.Unmarshal(call.Args, &args)
	return "mcp." + args.Server
}

func (t resourceTool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	var args resourceArgs
	if err := json.Unmarshal(call.Args, &args); err != nil {
		return tools.Result{Content: "Invalid arguments: " + err.Error(), Status: tools.ResultStatusError}, nil
	}
	server, ok := t.servers[args.Server]
	if !ok {
		return tools.Result{Content: fmt.Sprintf("No connected MCP server %q serves resources.", args.Server), Status: tools.ResultStatusError}, nil
	}
	var content string
	var err error
	if t.spec.ID == ReadResourceTool {
		if strings.TrimSpace(args.URI) == "" {
			return tools.Result{Content: "uri is required.", Status: tools.ResultStatusError}, nil
		}
		content, err = server.ReadResource(ctx, args.URI)
	} else {
		content, err = server.ListResources(ctx, args.Cursor)
	}
	if err != nil {
		return tools.Result{Content: err.Error(), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{Content: content}, nil
}
