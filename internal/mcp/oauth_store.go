package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Suren878/matrixclaw/internal/xdg"
)

// OAuthStorePath is the file holding the MCP servers' OAuth clients and tokens.
func OAuthStorePath() string {
	return filepath.Join(xdg.AuthDir(), "mcp-oauth.json")
}

// OAuthCredentialPaths are the places file tools must refuse: the store.
func OAuthCredentialPaths() []string {
	return []string{OAuthStorePath()}
}

// oauthRecord is one server's sign-in: the client it registered with the
// issuer and the tokens it got for Resource at Endpoint.
type oauthRecord struct {
	Endpoint     string   `json:"endpoint"`
	Resource     string   `json:"resource"`
	Issuer       string   `json:"issuer"`
	TokenURL     string   `json:"token_url"`
	RedirectURL  string   `json:"redirect_url"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitempty"`
	AuthMethod   string   `json:"auth_method,omitempty"`
	Registered   bool     `json:"registered,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
	// StepUp are the scopes a call was refused for (403 insufficient_scope);
	// the next sign-in asks for them too.
	StepUp       []string  `json:"step_up,omitempty"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry,omitzero"`
}

type oauthFile struct {
	Servers map[string]oauthRecord `json:"servers,omitempty"`
}

// readStore reads the store; a missing file is empty.
func readStore(path string) (oauthFile, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return oauthFile{Servers: map[string]oauthRecord{}}, nil
	}
	if err != nil {
		return oauthFile{}, fmt.Errorf("mcp: read oauth store: %w", err)
	}
	var file oauthFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return oauthFile{}, fmt.Errorf("mcp: decode oauth store: %w", err)
	}
	if file.Servers == nil {
		file.Servers = map[string]oauthRecord{}
	}
	return file, nil
}

// updateStore changes the store under an exclusive lock, so a refresh token,
// which may be single use, is read and replaced by one writer at a time.
func updateStore(ctx context.Context, path string, change func(*oauthFile) error) error {
	unlock, err := lockStore(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	file, err := readStore(path)
	if err != nil {
		return err
	}
	if err := change(&file); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mcp-oauth-*.json")
	if err != nil {
		return fmt.Errorf("mcp: write oauth store: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("mcp: write oauth store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("mcp: write oauth store: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("mcp: write oauth store: %w", err)
	}
	return nil
}

func lockStore(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("mcp: create auth dir: %w", err)
	}
	file, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("mcp: open oauth lock: %w", err)
	}
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = file.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = file.Close()
			return nil, fmt.Errorf("mcp: lock oauth store: %w", err)
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
