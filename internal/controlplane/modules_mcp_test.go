package controlplane

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/api"
	mcpbridge "github.com/Suren878/matrixclaw/internal/mcp"
	"github.com/Suren878/matrixclaw/internal/mcp/mcptest"
	mcpmodule "github.com/Suren878/matrixclaw/internal/modules/mcp"
	"github.com/Suren878/matrixclaw/internal/setup"
)

func mcpDaemon(t *testing.T) (*apiDaemon, *setup.Service) {
	store := setup.NewFileStore(filepath.Join(t.TempDir(), "setup.json"))
	if err := store.Save(setup.Config{Version: setup.CurrentVersion}); err != nil {
		t.Fatal(err)
	}
	service := setup.NewService(store)
	return newAPIDaemon(t, api.Deps{Setup: service, Reload: func(context.Context) error { return nil }}), service
}

func TestMCPServerAddToggleAndDelete(t *testing.T) {
	daemon, service := mcpDaemon(t)

	add := daemon.run("/modules mcp add")
	if !isScreen[PromptData](add) {
		t.Fatalf("add = %+v", add)
	}
	form := daemon.answer(add, "docs")
	if !isScreen[FormData](form) && !isScreen[PickerData](form) {
		t.Fatalf("after create = %+v", form)
	}
	cfg, _ := service.Load()
	if len(cfg.Modules.MCP.Servers) != 1 || cfg.Modules.MCP.Servers[0].ID != "docs" || cfg.Modules.MCP.Servers[0].Enabled {
		t.Fatalf("servers = %+v", cfg.Modules.MCP.Servers)
	}

	daemon.run("/modules mcp server-set-enabled docs on")
	daemon.run("/modules mcp set-enabled on")
	if cfg, _ := service.Load(); !cfg.Modules.MCP.Enabled || !cfg.Modules.MCP.Servers[0].Enabled {
		t.Fatalf("mcp = %+v", cfg.Modules.MCP)
	}
	list := daemon.run("/modules mcp")
	if ids := pickerItemIDs(list); len(ids) != 4 {
		t.Fatalf("mcp list = %v", ids)
	}

	asked := daemon.run("/modules mcp delete docs")
	if !isScreen[ConfirmData](asked) {
		t.Fatalf("delete = %+v", asked)
	}
	daemon.run(screenOf[ConfirmData](t, asked).ConfirmCommand)
	if cfg, _ := service.Load(); len(cfg.Modules.MCP.Servers) != 0 {
		t.Fatalf("servers after delete = %+v", cfg.Modules.MCP.Servers)
	}
}

func TestReservedMCPServerIDIsRefused(t *testing.T) {
	daemon, service := mcpDaemon(t)

	if result := daemon.run("/modules mcp create browser"); result.Text() == "" {
		t.Fatalf("result = %+v", result)
	}
	if cfg, _ := service.Load(); len(cfg.Modules.MCP.Servers) != 0 {
		t.Fatalf("servers = %+v", cfg.Modules.MCP.Servers)
	}
}

func TestMCPServerSwitchesToHTTPThroughTheForm(t *testing.T) {
	daemon, service := mcpDaemon(t)
	daemon.run("/modules mcp create docs")

	asked := daemon.run("/modules mcp set docs transport http")
	if !isScreen[PromptData](asked) {
		t.Fatalf("transport http = %+v", asked)
	}
	form := daemon.answer(asked, "https://docs.example/mcp")
	if !isScreen[FormData](form) {
		t.Fatalf("after endpoint = %+v", form)
	}
	cfg, _ := service.Load()
	if servers := cfg.Modules.MCP.Servers; len(servers) != 1 || servers[0].Transport != "http" || servers[0].Endpoint != "https://docs.example/mcp" {
		t.Fatalf("servers = %+v", servers)
	}
	if result := daemon.run("/modules mcp set docs endpoint"); result.Text() == "" {
		t.Fatalf("clearing the endpoint = %+v", result)
	}
	if cfg, _ := service.Load(); len(cfg.Modules.MCP.Servers) != 1 {
		t.Fatalf("servers after clearing the endpoint = %+v", cfg.Modules.MCP.Servers)
	}
}

func TestMCPServersNamedLikeVerbsOpen(t *testing.T) {
	daemon, _ := mcpDaemon(t)
	for _, id := range []string{"add", "enabled", "create", "open"} {
		daemon.answer(daemon.run("/modules mcp add"), id)
	}

	list := screenOf[PickerData](t, daemon.run("/modules mcp"))
	opened := 0
	for _, item := range list.Items {
		if item.ID == "enabled" && item.Title == "External MCP" || item.ID == "tool_search" && item.Title == "Tool search" || item.Role != PickerItemRoleNormal || item.Command == "" {
			continue
		}
		server := screenOf[PickerData](t, daemon.run(item.Command))
		if server.Kind != PickerMCPServer || server.Title != item.ID {
			t.Fatalf("%s opened %+v", item.ID, server)
		}
		opened++
	}
	if opened != 4 {
		t.Fatalf("opened %d servers of %+v", opened, list.Items)
	}
}

func TestMCPHeaderIsSetAsASecretAndShownMasked(t *testing.T) {
	daemon, service := mcpDaemon(t)
	daemon.run("/modules mcp create docs")
	daemon.answer(daemon.run("/modules mcp set docs transport http"), "https://docs.example/mcp")

	asked := screenOf[PromptData](t, daemon.run("/modules mcp field docs headers"))
	if !asked.Sensitive {
		t.Fatalf("header prompt = %+v", asked)
	}
	form := screenOf[FormData](t, daemon.answer(Result{Screen: asked}, "authorization: Bearer tok_secret1234"))
	cfg, _ := service.Load()
	if got := cfg.Modules.MCP.Servers[0].Headers; got["Authorization"] != "Bearer tok_secret1234" {
		t.Fatalf("headers = %v", got)
	}
	for _, field := range form.Fields {
		if field.ID == "headers" && field.Value != "Authorization: ****1234" {
			t.Fatalf("headers field = %q", field.Value)
		}
	}
	daemon.answer(daemon.run("/modules mcp field docs headers"), "Authorization:")
	if cfg, _ := service.Load(); len(cfg.Modules.MCP.Servers[0].Headers) != 0 {
		t.Fatalf("headers after removal = %v", cfg.Modules.MCP.Servers[0].Headers)
	}
}

func TestMCPSignInFromAnotherMachinesBrowserConnectsTheServer(t *testing.T) {
	auth := mcptest.NewAuthServer(t)
	endpoint := mcptest.NewProtectedServer(t, auth)
	store := setup.NewFileStore(filepath.Join(t.TempDir(), "setup.json"))
	if err := store.Save(setup.Config{Version: setup.CurrentVersion, Daemon: setup.DaemonConfig{HTTPAddr: "127.0.0.1:8114"}, Modules: setup.ModulesConfig{MCP: setup.MCPConfig{Enabled: true, Servers: []setup.MCPServerConfig{
		{ID: "files", Enabled: true, Transport: "http", Endpoint: endpoint, TimeoutSeconds: 5},
	}}}}); err != nil {
		t.Fatal(err)
	}
	service := setup.NewService(store)
	module := mcpmodule.New(nil, mcpbridge.NewOAuth(filepath.Join(t.TempDir(), "mcp-oauth.json"), nil))
	t.Cleanup(func() { _ = module.Close() })
	reload := func(ctx context.Context) error {
		cfg, err := service.Load()
		if err != nil {
			return err
		}
		return module.Apply(ctx, cfg)
	}
	if err := reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	daemon := newAPIDaemon(t, api.Deps{Setup: service, Reload: reload, Modules: api.Modules{MCP: module}})

	if info := pickerRowInfo(t, daemon.run("/modules mcp open files"), "sign_in"); info != "Sign-in required" {
		t.Fatalf("before sign-in: %q", info)
	}
	started := screenOf[PickerData](t, daemon.run("/modules mcp sign-in files"))
	address := regexp.MustCompile(`http://\S+/authorize\?\S+`).FindString(started.Meta)
	if address == "" || !strings.Contains(started.Meta, "http://127.0.0.1:8114/v1/mcp/oauth/callback") {
		t.Fatalf("sign-in screen = %q", started.Meta)
	}
	landed := mcptest.Approve(t, address)
	paste := daemon.run("/modules mcp sign-in-paste files")
	if !screenOf[PromptData](t, paste).Sensitive {
		t.Fatalf("paste prompt = %+v", paste)
	}
	server := daemon.answer(paste, landed)
	if info := pickerRowInfo(t, server, "sign_in"); info != "Signed in" {
		t.Fatalf("after sign-in: %q", info)
	}
	if got := len(module.Tools()); got != 1 {
		t.Fatalf("tools after sign-in = %d", got)
	}

	daemon.run("/modules mcp sign-out files")
	if got := len(module.Tools()); got != 0 {
		t.Fatalf("tools after sign-out = %d", got)
	}
}

func pickerRowInfo(t *testing.T, result Result, id string) string {
	t.Helper()
	for _, item := range screenOf[PickerData](t, result).Items {
		if item.ID == id {
			return item.Info
		}
	}
	t.Fatalf("no row %s in %+v", id, result)
	return ""
}

func TestMCPToolSearchShareIsSetFromTheScreen(t *testing.T) {
	daemon, service := mcpDaemon(t)
	if info := pickerRowInfo(t, daemon.run("/modules mcp"), "tool_search"); info != "Above 10% of the window" {
		t.Fatalf("default = %q", info)
	}
	if info := pickerRowInfo(t, daemon.answer(daemon.run("/modules mcp tool-search"), "25%"), "tool_search"); info != "Above 25% of the window" {
		t.Fatalf("after 25 = %q", info)
	}
	if result := daemon.answer(daemon.run("/modules mcp tool-search"), "150"); result.Text() == "" {
		t.Fatalf("150 = %+v", result)
	}
	if cfg, _ := service.Load(); cfg.Modules.MCP.ToolSearchPercent != 25 {
		t.Fatalf("percent = %d", cfg.Modules.MCP.ToolSearchPercent)
	}
}
