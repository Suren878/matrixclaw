package setup

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/xdg"
)

// Validate checks the config's structure; it reads no environment and makes
// no network calls.
func (cfg Config) Validate() error {
	if timezone := strings.TrimSpace(cfg.Daemon.Timezone); timezone != "" {
		if _, err := time.LoadLocation(timezone); err != nil {
			return fmt.Errorf("invalid daemon timezone %q", timezone)
		}
	}
	if telegram := cfg.Clients.Telegram; telegram.Enabled {
		if strings.TrimSpace(telegram.BotToken) == "" {
			return errors.New("telegram bot token is required when Telegram is enabled")
		}
		if strings.TrimSpace(telegram.AllowedUserID) == "" {
			return errors.New("telegram allowed user id is required when Telegram is enabled")
		}
		if _, err := strconv.ParseInt(strings.TrimSpace(telegram.AllowedUserID), 10, 64); err != nil {
			return errors.New("telegram allowed user id must be numeric")
		}
	}
	if spend := cfg.Daemon.Spend; spend.Session < 0 || spend.Day < 0 {
		return errors.New("daemon spend limits must not be negative")
	}
	seen := map[string]bool{}
	for _, provider := range cfg.Providers {
		if err := provider.validate(); err != nil {
			return err
		}
		id := providers.CanonicalProviderID(provider.ID)
		if seen[id] {
			return fmt.Errorf("duplicate provider %q", provider.ID)
		}
		seen[id] = true
	}
	if cfg.ActiveProviderID != "" {
		if _, ok := cfg.ActiveProvider(); !ok {
			return errors.New("active provider is not configured")
		}
	}
	if percent := cfg.Modules.MCP.ToolSearchPercent; percent < 0 || percent > 100 {
		return fmt.Errorf("modules.mcp.tool_search_percent is %d, want 0 to 100", percent)
	}
	for i, server := range cfg.Modules.MCP.Servers {
		if err := validateMCPServerAuth("modules.mcp.servers["+strconv.Itoa(i)+"]", server); err != nil {
			return err
		}
	}
	return validateFallbackModels(cfg)
}

// validateFallbackModels requires each fallback to name a configured
// provider and a model, once.
func validateFallbackModels(cfg Config) error {
	seen := map[ModelRef]bool{}
	for i, ref := range cfg.FallbackModels {
		if _, ok := cfg.Provider(ref.Provider); !ok {
			return fmt.Errorf("fallback_models[%d]: provider %q is not configured", i, ref.Provider)
		}
		if strings.TrimSpace(ref.Model) == "" {
			return fmt.Errorf("fallback_models[%d]: model is required", i)
		}
		key := ModelRef{Provider: providers.CanonicalProviderID(ref.Provider), Model: strings.TrimSpace(ref.Model)}
		if seen[key] {
			return fmt.Errorf("fallback_models[%d]: %s %s is listed twice", i, ref.Provider, ref.Model)
		}
		seen[key] = true
	}
	return nil
}

func (s *Service) EnsureDaemonAPIToken() (Config, error) {
	return s.Update(func(cfg *Config) error {
		token, err := existingOrNewAPIToken(cfg.Daemon.APIToken)
		if err != nil {
			return fmt.Errorf("generate api token: %w", err)
		}
		cfg.Daemon.APIToken = token
		return nil
	})
}

func existingOrNewAPIToken(existing string) (string, error) {
	if token := strings.TrimSpace(existing); token != "" {
		return token, nil
	}
	return generateAPIToken()
}

func generateAPIToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func defaultHTTPAddr() string {
	if value := strings.TrimSpace(os.Getenv("MATRIXCLAW_HTTP_ADDR")); value != "" {
		return value
	}
	return firstAvailableLoopbackHTTPAddr()
}

func defaultDBPath() string {
	if value := strings.TrimSpace(os.Getenv("MATRIXCLAW_DB_PATH")); value != "" {
		return ExpandHome(value)
	}

	return filepath.Join(xdg.StateHome(), "matrixclaw", "matrixclaw.db")
}

// ExpandHome replaces a leading "~" or "~/" with the home directory; any other
// path, or one when the home is unknown, is returned as given.
func ExpandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	return filepath.Join(home, path[1:])
}

func DefaultDBPath() string {
	return defaultDBPath()
}

func defaultTimezone() string {
	if value := strings.TrimSpace(os.Getenv("MATRIXCLAW_TIMEZONE")); value != "" {
		return value
	}
	if value := strings.TrimSpace(os.Getenv("TZ")); value != "" {
		return value
	}
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		if value := strings.TrimSpace(string(data)); value != "" {
			return value
		}
	}
	return "UTC"
}

func sameProvider(left string, right string) bool {
	return providers.CanonicalProviderID(left) == providers.CanonicalProviderID(right)
}
