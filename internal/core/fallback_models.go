package core

import (
	"cmp"
	"context"
	"log"
	"strings"

	"github.com/Suren878/matrixclaw/internal/agent"
)

// ModelRef names a configured provider and one of its models.
type ModelRef struct {
	Provider string
	Model    string
}

// fallbackModels resolves the configured fallbacks of a run of session, in
// order, with the provider of each; the session's own model and one that
// cannot be resolved are left out.
func (c *Core) fallbackModels(ctx context.Context, session Session) ([]agent.Fallback, []string) {
	llms := c.sessionLLMs()
	if llms == nil {
		return nil, nil
	}
	primary, primaryModel, _ := llms.Normalize(session.ProviderID, session.ModelID)
	var fallbacks []agent.Fallback
	var providerIDs []string
	for _, ref := range c.Tuning().Fallbacks {
		runtime, option, modelID, err := llms.Resolve(ctx, ref.Provider, ref.Model)
		if err != nil || runtime == nil {
			log.Printf("core: fallback model %s/%s is unavailable: %v", ref.Provider, ref.Model, err)
			continue
		}
		if option.ID == primary.ID && modelID == primaryModel {
			continue
		}
		fallbacks = append(fallbacks, agent.Fallback{
			Model:        runtime,
			WindowTokens: c.modelContextWindowTokens(option.ID, modelID),
			Label:        cmp.Or(option.Label, option.ID) + ", model " + modelID,
		})
		providerIDs = append(providerIDs, option.ID)
	}
	return fallbacks, providerIDs
}

func cleanModelRefs(refs []ModelRef) []ModelRef {
	var out []ModelRef
	for _, ref := range refs {
		if ref = (ModelRef{Provider: strings.TrimSpace(ref.Provider), Model: strings.TrimSpace(ref.Model)}); ref.Provider != "" {
			out = append(out, ref)
		}
	}
	return out
}
