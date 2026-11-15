package components

import "github.com/Suren878/matrixclaw/internal/textutil"

type InfoData struct {
	Title          string
	Meta           string
	Items          []Item
	Selected       int
	Footer         []Item
	FooterSelected int
	Help           string
	// Offset is the first body line shown when the body is taller than the frame.
	Offset int
}

// RenderInfoCard renders the card with the body lines from Offset on that
// fit the frame's height.
func RenderInfoCard(frame Frame, data InfoData) string {
	help := textutil.FirstNonEmpty(data.Help, "enter/esc back")
	frame = frame.WithInnerWidth(0)
	body := renderItemsWithFooter(frame, data.Items, data.Selected, nil, data.Footer, data.FooterSelected)
	if visible := CardBodyLines(frame, help); len(body) > visible {
		start := min(max(0, data.Offset), len(body)-visible)
		body = body[start : start+visible]
	}
	return frame.RenderCard(FrameData{
		Title: data.Title,
		Meta:  data.Meta,
		Body:  body,
		Help:  help,
	})
}
