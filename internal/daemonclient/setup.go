package daemonclient

import (
	"context"
	"net/http"

	"github.com/Suren878/matrixclaw/internal/setup"
)

func (c *Client) ListSetupProviders(ctx context.Context) ([]setup.ProviderSetupItem, error) {
	var response setup.ProviderSetupListResponse
	path := "/v1/setup/providers?" + c.clientQuery()
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
		return nil, err
	}
	return response.Providers, nil
}

func (c *Client) ConfigureSetupProvider(ctx context.Context, providerID string, update setup.ProviderSetupUpdate) (setup.ProviderSetupItem, error) {
	var response setup.ProviderSetupResponse
	path := "/v1/setup/providers/" + escapedPath(providerID) + "?" + c.clientQuery()
	if err := c.doJSON(ctx, http.MethodPatch, path, update, &response); err != nil {
		return setup.ProviderSetupItem{}, err
	}
	return response.Provider, nil
}

func (c *Client) ProviderModelCatalog(ctx context.Context, providerID string, update setup.ProviderSetupUpdate) (setup.ProviderModelsResponse, error) {
	var response setup.ProviderModelsResponse
	path := "/v1/setup/providers/" + escapedPath(providerID) + "/models?" + c.clientQuery()
	if err := c.doJSON(ctx, http.MethodPost, path, update, &response); err != nil {
		return setup.ProviderModelsResponse{}, err
	}
	return response, nil
}

func (c *Client) DeleteSetupProvider(ctx context.Context, providerID string) error {
	var response setup.ProviderSetupOKResponse
	path := "/v1/setup/providers/" + escapedPath(providerID) + "?" + c.clientQuery()
	return c.doJSON(ctx, http.MethodDelete, path, nil, &response)
}

// SetupFallbacks lists the fallback models in order.
func (c *Client) SetupFallbacks(ctx context.Context) ([]setup.ModelRef, error) {
	var response setup.FallbackModelsBody
	if err := c.doJSON(ctx, http.MethodGet, "/v1/setup/fallbacks", nil, &response); err != nil {
		return nil, err
	}
	return response.Fallbacks, nil
}

// SetSetupFallbacks replaces the fallback models and returns them as saved.
func (c *Client) SetSetupFallbacks(ctx context.Context, fallbacks []setup.ModelRef) ([]setup.ModelRef, error) {
	var response setup.FallbackModelsBody
	path := "/v1/setup/fallbacks?" + c.clientQuery()
	if err := c.doJSON(ctx, http.MethodPut, path, setup.FallbackModelsBody{Fallbacks: fallbacks}, &response); err != nil {
		return nil, err
	}
	return response.Fallbacks, nil
}
