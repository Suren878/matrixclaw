package image

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/tools"
)

type choiceTool struct{ module *Module }
type choiceInput struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
}

func (t *choiceTool) Spec() tools.Spec {
	return tools.Spec{
		ID:          "select_image_generator",
		Description: "Save the image generator explicitly chosen by the user. Use the IDs listed in the image module status. For an image provider include the image model ID; for a drawing agent omit model. This changes the shared default for future image generation. Never choose without the user's explicit request.",
		Effect:      tools.EffectMutation, Asks: true, Namespace: "module.image", Category: tools.CategoryAutomation,
		InputJSONSchema: json.RawMessage(`{"type":"object","properties":{"provider":{"type":"string","description":"Configured provider ID, or agent:<id> for a drawing agent"},"model":{"type":"string","description":"Image model ID for a provider; omit for an agent"}},"required":["provider"],"additionalProperties":false}`),
	}
}
func (t *choiceTool) resolve(call tools.Call) (choiceInput, endpoint, error) {
	var in choiceInput
	if err := json.Unmarshal(call.Args, &in); err != nil {
		return in, endpoint{}, err
	}
	in.Provider, in.Model = strings.TrimSpace(in.Provider), strings.TrimSpace(in.Model)
	if in.Provider == "" {
		return in, endpoint{}, fmt.Errorf("provider is required")
	}
	if strings.HasPrefix(in.Provider, agentPrefix) {
		in.Model = ""
	}
	stateCopy := *t.module.state.Load()
	stateCopy.image.Provider, stateCopy.image.Model = in.Provider, in.Model
	probe := &Module{agents: t.module.agents}
	probe.state.Store(&stateCopy)
	ep, err := probe.endpoint()
	return in, ep, err
}
func (t *choiceTool) Preview(_ context.Context, call tools.Call) (tools.ApprovalRequest, error) {
	in, ep, err := t.resolve(call)
	if err != nil {
		return tools.ApprovalRequest{}, err
	}
	return tools.ApprovalRequest{Description: "Set the shared image generator to " + ep.label(), Params: in}, nil
}
func (t *choiceTool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	in, ep, err := t.resolve(call)
	if err != nil {
		return tools.Result{Content: err.Error(), Status: tools.ResultStatusError}, nil
	}
	if err := t.module.saveChoice(ctx, in.Provider, in.Model); err != nil {
		return tools.Result{Content: "Could not save image generator: " + err.Error(), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{Content: "Saved image generator: " + ep.label()}, nil
}
