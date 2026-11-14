package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suren878/matrixclaw/internal/textutil"
)

// promptLimit bounds the prompts listed of one server.
const promptLimit = 200

// Prompt is a prompt template a server offers the user.
type Prompt struct {
	Name        string
	Title       string
	Description string
	Arguments   []PromptArgument
}

type PromptArgument struct {
	Name        string
	Description string
	Required    bool
}

// Prompts lists the server's prompts, at most promptLimit.
func (s *Session) Prompts(ctx context.Context) ([]Prompt, error) {
	ctx, cancel := context.WithTimeout(ctx, s.requestTimeout())
	defer cancel()
	var out []Prompt
	err := s.do(ctx, func(conn *sdk.ClientSession) error {
		for prompt, err := range conn.Prompts(ctx, nil) {
			if err != nil {
				return err
			}
			listed := Prompt{Name: prompt.Name, Title: prompt.Title, Description: strings.TrimSpace(prompt.Description)}
			for _, arg := range prompt.Arguments {
				if arg != nil {
					listed.Arguments = append(listed.Arguments, PromptArgument{Name: arg.Name, Description: strings.TrimSpace(arg.Description), Required: arg.Required})
				}
			}
			if out = append(out, listed); len(out) >= promptLimit {
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("mcp: list prompts of %s: %w", s.Name(), err)
	}
	return out, nil
}

// RenderPrompt gets the prompt with args and renders its messages as one
// text for the user to send: each message's text, under its role when the
// prompt has more than the user's.
func (s *Session) RenderPrompt(ctx context.Context, name string, args map[string]string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.requestTimeout())
	defer cancel()
	var result *sdk.GetPromptResult
	err := s.do(ctx, func(conn *sdk.ClientSession) error {
		var err error
		result, err = conn.GetPrompt(ctx, &sdk.GetPromptParams{Name: name, Arguments: args})
		return err
	})
	if err != nil {
		return "", fmt.Errorf("mcp: get prompt %s of %s: %w", name, s.Name(), err)
	}
	roles := false
	for _, message := range result.Messages {
		roles = roles || message != nil && message.Role != "user"
	}
	parts := make([]string, 0, len(result.Messages))
	for _, message := range result.Messages {
		if message == nil {
			continue
		}
		text := promptContentText(message.Content)
		if roles {
			text = "[" + string(message.Role) + "]\n" + text
		}
		parts = append(parts, text)
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n")), nil
}

func promptContentText(content sdk.Content) string {
	switch value := content.(type) {
	case *sdk.TextContent:
		return value.Text
	case *sdk.EmbeddedResource:
		if value.Resource != nil {
			return textutil.FirstNonEmpty(resourceContentText(value.Resource), value.Resource.URI)
		}
	case *sdk.ResourceLink:
		return value.URI
	case *sdk.ImageContent:
		return encodedMediaSummary("image", value.MIMEType, value.Data)
	case *sdk.AudioContent:
		return encodedMediaSummary("audio", value.MIMEType, value.Data)
	}
	return ""
}
