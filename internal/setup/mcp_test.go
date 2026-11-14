package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIncompleteMCPServerUpdateIsRefusedAndKeepsTheServer(t *testing.T) {
	service, store := testService(t, Config{})
	if _, err := service.CreateMCPServer(MCPServerConfig{ID: "docs", Transport: "stdio", Env: map[string]string{"TOKEN": "secret"}}); err != nil {
		t.Fatal(err)
	}
	http, empty := "http", ""
	if _, err := service.UpdateMCPServer("docs", MCPServerUpdate{Transport: &http}); err == nil {
		t.Fatal("switching to http without an endpoint was accepted")
	}
	if _, err := service.UpdateMCPServer("docs", MCPServerUpdate{Command: &empty}); err == nil {
		t.Fatal("clearing the command of a stdio server was accepted")
	}
	endpoint := "https://docs.example/mcp"
	if _, err := service.UpdateMCPServer("docs", MCPServerUpdate{Transport: &http, Endpoint: &endpoint}); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	servers := cfg.Modules.MCP.Servers
	if len(servers) != 1 || servers[0].Transport != "http" || servers[0].Endpoint != endpoint || servers[0].Env["TOKEN"] != "secret" {
		t.Fatalf("servers = %+v", servers)
	}
}

func TestMCPToolPrefixMustBeFreeAndNotBrowser(t *testing.T) {
	service, store := testService(t, Config{})
	if _, err := service.CreateMCPServer(MCPServerConfig{ID: "github", Command: "gh-mcp", ToolPrefix: "gh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateMCPServer(MCPServerConfig{ID: "github_http", Transport: "http", Endpoint: "https://gh.example/mcp", ToolPrefix: "gh"}); err == nil || !strings.Contains(err.Error(), "gh") {
		t.Fatalf("create with a taken prefix = %v", err)
	}
	if _, err := service.CreateMCPServer(MCPServerConfig{ID: "playwright", Command: "npx", ToolPrefix: "browser"}); err == nil {
		t.Fatal("create with the browser prefix was accepted")
	}
	if _, err := service.CreateMCPServer(MCPServerConfig{ID: "docs", Command: "docs-mcp"}); err != nil {
		t.Fatal(err)
	}
	taken := "GH"
	if _, err := service.UpdateMCPServer("docs", MCPServerUpdate{ToolPrefix: &taken}); err == nil {
		t.Fatal("update to a taken prefix was accepted")
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if servers := cfg.Modules.MCP.Servers; len(servers) != 2 || servers[1].ToolPrefix != "docs" {
		t.Fatalf("servers = %+v", servers)
	}
}

func TestMCPHeadersAreCanonicalMergedAndChecked(t *testing.T) {
	service, store := testService(t, Config{})
	server := MCPServerConfig{ID: "docs", Transport: "http", Endpoint: "https://docs.example/mcp", Headers: map[string]string{"x-api-key": " k1 ", "authorization": "Bearer t"}}
	if _, err := service.CreateMCPServer(server); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateMCPServer("docs", MCPServerUpdate{Headers: map[string]string{"Authorization": "", "X-Team": "core"}}); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Modules.MCP.Servers[0].Headers; len(got) != 2 || got["X-Api-Key"] != "k1" || got["X-Team"] != "core" {
		t.Fatalf("headers = %v", got)
	}

	for name, update := range map[string]MCPServerUpdate{
		"reserved header":         {Headers: map[string]string{"Mcp-Session-Id": "x"}},
		"newline in value":        {Headers: map[string]string{"X-Evil": "a\r\nHost: b"}},
		"bad variable name":       {BearerTokenEnv: ptr("1TOKEN")},
		"two authorization kinds": {Headers: map[string]string{"Authorization": "Bearer t"}, BearerTokenEnv: ptr("DOCS_TOKEN")},
	} {
		if _, err := service.UpdateMCPServer("docs", update); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestHandEditedNonCanonicalMCPHeaderFailsToLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.json")
	raw := `{"version":4,"daemon":{"http_addr":"","db_path":"","autostart_on_boot":false},"clients":{"telegram":{"enabled":false}},` +
		`"modules":{"mcp":{"servers":[{"id":"docs","transport":"http","endpoint":"https://d.example","headers":{"x-api-key":"k"}}]}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileStore(path).Load(); err == nil || !strings.Contains(err.Error(), "X-Api-Key") {
		t.Fatalf("load = %v", err)
	}
}

func TestMCPBearerTokenVariableIsHiddenFromChildren(t *testing.T) {
	cfg := Config{Modules: ModulesConfig{MCP: MCPConfig{Servers: []MCPServerConfig{{ID: "docs", BearerTokenEnv: "DOCS_TOKEN"}}}}}
	if got := ChildEnvironment(cfg, []string{"PATH=/bin", "DOCS_TOKEN=secret"}); len(got) != 1 || got[0] != "PATH=/bin" {
		t.Fatalf("ChildEnvironment = %q", got)
	}
}

func TestToolSearchShareMustBeAPercent(t *testing.T) {
	service, store := testService(t, Config{})
	for _, refused := range []int{-1, 101} {
		if _, err := service.UpdateMCPConfig(MCPConfigUpdate{ToolSearchPercent: ptr(refused)}); err == nil {
			t.Errorf("%d accepted", refused)
		}
	}
	if _, err := service.UpdateMCPConfig(MCPConfigUpdate{ToolSearchPercent: ptr(100)}); err != nil {
		t.Fatal(err)
	}
	if cfg, err := store.Load(); err != nil || cfg.Modules.MCP.ToolSearchPercent != 100 {
		t.Fatalf("percent = %d, %v", cfg.Modules.MCP.ToolSearchPercent, err)
	}
}
