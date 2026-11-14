package daemonclient

import (
	"context"
	"net/http"

	"github.com/Suren878/matrixclaw/internal/setup"
)

func (c *Client) MCPConfig(ctx context.Context) (setup.MCPConfigResponse, error) {
	var response setup.MCPConfigResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/modules/mcp", nil, &response); err != nil {
		return setup.MCPConfigResponse{}, err
	}
	return response, nil
}

func (c *Client) UpdateMCPConfig(ctx context.Context, update setup.MCPConfigUpdate) (setup.MCPConfigResponse, error) {
	var response setup.MCPConfigResponse
	if err := c.doJSON(ctx, http.MethodPatch, "/v1/modules/mcp", update, &response); err != nil {
		return setup.MCPConfigResponse{}, err
	}
	return response, nil
}

func (c *Client) CreateMCPServer(ctx context.Context, server setup.MCPServerConfig) (setup.MCPConfigResponse, error) {
	var response setup.MCPConfigResponse
	request := setup.MCPServerCreateRequest{Server: server}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/modules/mcp/servers", request, &response); err != nil {
		return setup.MCPConfigResponse{}, err
	}
	return response, nil
}

func (c *Client) UpdateMCPServer(ctx context.Context, serverID string, update setup.MCPServerUpdate) (setup.MCPConfigResponse, error) {
	var response setup.MCPConfigResponse
	path := "/v1/modules/mcp/" + escapedPath(serverID) + "/server"
	if err := c.doJSON(ctx, http.MethodPatch, path, update, &response); err != nil {
		return setup.MCPConfigResponse{}, err
	}
	return response, nil
}

func (c *Client) DeleteMCPServer(ctx context.Context, serverID string) (setup.MCPConfigResponse, error) {
	var response setup.MCPConfigResponse
	path := "/v1/modules/mcp/" + escapedPath(serverID) + "/server"
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, &response); err != nil {
		return setup.MCPConfigResponse{}, err
	}
	return response, nil
}

// StartMCPSignIn starts an OAuth sign-in to an http server.
func (c *Client) StartMCPSignIn(ctx context.Context, serverID string) (setup.MCPSignInResponse, error) {
	var response setup.MCPSignInResponse
	if err := c.doJSON(ctx, http.MethodPost, "/v1/modules/mcp/"+escapedPath(serverID)+"/sign-in", nil, &response); err != nil {
		return setup.MCPSignInResponse{}, err
	}
	return response, nil
}

// CompleteMCPSignIn finishes a sign-in with the address the browser ended on.
func (c *Client) CompleteMCPSignIn(ctx context.Context, callbackURL string) (setup.MCPSignInCompleteResponse, error) {
	var response setup.MCPSignInCompleteResponse
	request := setup.MCPSignInCompleteRequest{CallbackURL: callbackURL}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/modules/mcp/sign-in/complete", request, &response); err != nil {
		return setup.MCPSignInCompleteResponse{}, err
	}
	return response, nil
}

// SignOutMCPServer forgets an http server's OAuth tokens.
func (c *Client) SignOutMCPServer(ctx context.Context, serverID string) (setup.MCPConfigResponse, error) {
	var response setup.MCPConfigResponse
	if err := c.doJSON(ctx, http.MethodDelete, "/v1/modules/mcp/"+escapedPath(serverID)+"/sign-in", nil, &response); err != nil {
		return setup.MCPConfigResponse{}, err
	}
	return response, nil
}

// MCPPrompts lists the prompts of the connected MCP servers.
func (c *Client) MCPPrompts(ctx context.Context) ([]setup.MCPPrompt, error) {
	var response setup.MCPPromptsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/modules/mcp/prompts", nil, &response); err != nil {
		return nil, err
	}
	return response.Prompts, nil
}

// RenderMCPPrompt renders a server's prompt with its arguments.
func (c *Client) RenderMCPPrompt(ctx context.Context, serverID, name string, args map[string]string) (string, error) {
	var response setup.MCPPromptResponse
	path := "/v1/modules/mcp/" + escapedPath(serverID) + "/prompts/" + escapedPath(name)
	if err := c.doJSON(ctx, http.MethodPost, path, setup.MCPPromptRequest{Arguments: args}, &response); err != nil {
		return "", err
	}
	return response.Text, nil
}
