package providers

import "context"

type streamKey struct{}

// DeltaKind is what a streamed piece of a reply carries.
type DeltaKind string

const (
	DeltaText      DeltaKind = "text"
	DeltaReasoning DeltaKind = "reasoning"
	DeltaToolCall  DeltaKind = "tool_call" // a call whose name is known, before its arguments are complete
)

// Delta is one streamed piece of a reply: Text for text and reasoning,
// ToolName for a tool call.
type Delta struct {
	Kind     DeltaKind
	Text     string
	ToolName string
}

type StreamFunc func(Delta) error

// WithStream attaches a sink for the deltas of a streamed reply to ctx.
func WithStream(ctx context.Context, fn StreamFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, streamKey{}, fn)
}

// Streaming reports whether ctx carries a delta sink, so the reply should stream.
func Streaming(ctx context.Context) bool {
	return streamFunc(ctx) != nil
}

func streamFunc(ctx context.Context) StreamFunc {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(streamKey{}).(StreamFunc)
	return fn
}

// StreamText forwards a text delta to the sink attached to ctx.
func StreamText(ctx context.Context, text string) error {
	return stream(ctx, Delta{Kind: DeltaText, Text: text}, text != "")
}

// StreamReasoning forwards a reasoning delta to the sink attached to ctx.
func StreamReasoning(ctx context.Context, text string) error {
	return stream(ctx, Delta{Kind: DeltaReasoning, Text: text}, text != "")
}

// StreamToolCall tells the sink attached to ctx that the reply calls name.
func StreamToolCall(ctx context.Context, name string) error {
	return stream(ctx, Delta{Kind: DeltaToolCall, ToolName: name}, name != "")
}

func stream(ctx context.Context, delta Delta, send bool) error {
	if fn := streamFunc(ctx); fn != nil && send {
		return fn(delta)
	}
	return nil
}
