package controlplane

import (
	"context"

	"github.com/Suren878/matrixclaw/internal/setup"
)

var (
	mcpSignIn         = verb(CommandModules, "mcp sign-in", 1)
	mcpSignInPaste    = verb(CommandModules, "mcp sign-in-paste", 1)
	mcpSignInComplete = valueVerb(CommandModules, "mcp sign-in-complete", 1)
	mcpSignOut        = verb(CommandModules, "mcp sign-out", 1)
)

// mcpSignInScreen starts a sign-in and shows the address to approve access
// at. A browser on this machine returns to the daemon by itself; one on
// another machine ends on a page that does not load, whose address the user
// pastes back.
func (d *Dispatcher) mcpSignInScreen(ctx context.Context, server setup.MCPServerConfig) (Result, error) {
	started, err := d.daemon.StartMCPSignIn(ctx, server.ID)
	if err != nil {
		return textResult(err.Error()), nil
	}
	return Result{Screen: NewPickerData(PickerMCPServer, "Sign in to "+mcpServerTitle(server)).
		Meta("Open this address and approve access:\n"+started.URL+"\n\nWhen the browser runs on another machine, its last page ("+started.RedirectURL+"…) does not load: copy that page's address and paste it here.").
		Back(mcpOpen.command(server.ID)).
		Row("paste", "Paste the address", "From the browser's last page", mcpSignInPaste.command(server.ID)).
		Row("check", "Check sign-in", "After approving in this machine's browser", mcpOpen.command(server.ID)).
		Build()}, nil
}

func (d *Dispatcher) mcpSignInPastePrompt(server setup.MCPServerConfig) Result {
	return Result{Screen: PromptData{
		Title:         "Address the browser ended on",
		Placeholder:   "http://127.0.0.1:…/v1/mcp/oauth/callback?code=…&state=…",
		Submit:        mcpSignInComplete.command(server.ID),
		CancelCommand: mcpOpen.command(server.ID),
		Sensitive:     true,
	}}
}

func (d *Dispatcher) completeMCPSignIn(ctx context.Context, server setup.MCPServerConfig, callbackURL string) (Result, error) {
	if _, err := d.daemon.CompleteMCPSignIn(ctx, callbackURL); err != nil {
		return textResult(err.Error()), nil
	}
	return d.mcpServerPicker(ctx, server.ID)
}

func (d *Dispatcher) signOutMCPServer(ctx context.Context, server setup.MCPServerConfig) (Result, error) {
	if _, err := d.daemon.SignOutMCPServer(ctx, server.ID); err != nil {
		return textResult(err.Error()), nil
	}
	return d.mcpServerPicker(ctx, server.ID)
}

// mcpSignInText says where an http server's sign-in stands.
func mcpSignInText(state string) string {
	switch state {
	case setup.MCPSignedIn:
		return "Signed in"
	case setup.MCPSignInRequired:
		return "Sign-in required"
	default:
		return "Not signed in"
	}
}
