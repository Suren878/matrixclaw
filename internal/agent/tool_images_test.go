package agent_test

import (
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/agent/agenttest"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// visionModel is a scripted model that calls tools and reads images.
type visionModel struct {
	*agenttest.ScriptedModel
}

func (visionModel) ModelCapabilities() providers.ModelCapabilities {
	return providers.ModelCapabilities{ToolCalling: true, ImageInput: true}
}

func toolResultOf(request providers.Request, callID string) (providers.Message, bool) {
	for _, message := range request.Messages {
		if message.Role == "tool" && message.ToolCallID == callID {
			return message, true
		}
	}
	return providers.Message{}, false
}

func TestImagesAToolReturnsReachTheModelWithItsResult(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["screenshot"] = func(tools.Call) tools.Result {
		return tools.Result{Content: "Taken.", Images: []transcript.ImagePart{{MIMEType: "image/png", DataBase64: "cG5n"}}}
	}
	model := agenttest.NewScriptedModel(calls(call("c1", "screenshot")), text("Red."))

	runTask(t, f, f.Task(visionModel{model}))

	result, ok := toolResultOf(model.Requests()[1], "c1")
	if !ok || result.Content != "Taken." || len(result.Images) != 1 || result.Images[0].DataBase64 != "cG5n" {
		t.Fatalf("tool result = %+v", result)
	}
}

func TestAModelWithoutImageInputIsToldTheToolReturnedAnImage(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["screenshot"] = func(tools.Call) tools.Result {
		return tools.Result{Content: "Taken.", Images: []transcript.ImagePart{{MIMEType: "image/png", DataBase64: "cG5n"}}}
	}
	model := agenttest.NewScriptedModel(calls(call("c1", "screenshot")), text("Done."))

	run(t, f, model)

	result, ok := toolResultOf(model.Requests()[1], "c1")
	if !ok || len(result.Images) != 0 || !strings.HasPrefix(result.Content, "Taken.") || !strings.Contains(result.Content, "does not support image input") {
		t.Fatalf("tool result = %+v", result)
	}
}
