package dialog

import (
	"fmt"
	"math"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	components "github.com/Suren878/matrixclaw/clients/terminal/ui/components"
	surfacecommon "github.com/Suren878/matrixclaw/clients/terminal/ui/surface/common"
	"github.com/Suren878/matrixclaw/internal/controlplane"
)

const (
	InfoID              = "info"
	ServerStatusInfoID  = "server_status_info"
	ServerRestartInfoID = "server_restart_info"
)

type InfoData struct {
	ID          string
	Title       string
	Text        string
	Rows        []InfoRow
	CloseAction Action
}

type InfoRow = controlplane.InfoRow

type Info struct {
	data    InfoData
	loading bool
	frame   int
	// offset is the first body line shown; page is how many fit, as last drawn.
	offset, page int

	keyMap struct {
		Close, Up, Down, PageUp, PageDown, Top, Bottom key.Binding
	}
}

func NewInfo(_ *surfacecommon.Common, data InfoData) *Info {
	d := &Info{data: data}
	d.keyMap.Close = key.NewBinding(key.WithKeys("esc", "enter", "alt+esc"), key.WithHelp("esc/enter", "close"))
	d.keyMap.Up = key.NewBinding(key.WithKeys("up", "k"))
	d.keyMap.Down = key.NewBinding(key.WithKeys("down", "j"))
	d.keyMap.PageUp = key.NewBinding(key.WithKeys("pgup", "b"))
	d.keyMap.PageDown = key.NewBinding(key.WithKeys("pgdown", "space", "f"))
	d.keyMap.Top = key.NewBinding(key.WithKeys("home", "g"))
	d.keyMap.Bottom = key.NewBinding(key.WithKeys("end", "G"))
	return d
}

func (d *Info) ID() string {
	if id := strings.TrimSpace(d.data.ID); id != "" {
		return id
	}
	return InfoID
}

func (d *Info) SetText(text string) {
	d.data.Text = text
	d.data.Rows = nil
}

func (d *Info) SetRows(rows []InfoRow) {
	d.data.Rows = append([]InfoRow(nil), rows...)
	d.data.Text = ""
}

func (d *Info) HandleMsg(msg tea.Msg) Action {
	if _, ok := msg.(loadingTickMsg); ok {
		if !d.loading {
			return nil
		}
		d.frame = (d.frame + 1) % len(loadingFrames)
		return ActionCmd{Cmd: loadingTickCmd()}
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch {
	case key.Matches(keyMsg, d.keyMap.Close):
		if d.data.CloseAction != nil {
			return d.data.CloseAction
		}
		return ActionClose{}
	case key.Matches(keyMsg, d.keyMap.Up):
		d.offset--
	case key.Matches(keyMsg, d.keyMap.Down):
		d.offset++
	case key.Matches(keyMsg, d.keyMap.PageUp):
		d.offset -= max(1, d.page-1)
	case key.Matches(keyMsg, d.keyMap.PageDown):
		d.offset += max(1, d.page-1)
	case key.Matches(keyMsg, d.keyMap.Top):
		d.offset = 0
	case key.Matches(keyMsg, d.keyMap.Bottom):
		d.offset = math.MaxInt / 2
	}
	return nil
}

// Draw shows the lines from the scroll offset on that fit; a body taller
// than the screen scrolls with the arrows, page keys, home and end.
func (d *Info) Draw(scr uv.Screen, area uv.Rectangle) *uv.Cursor {
	frame := components.NewFrame(area.Dx(), area.Dy()).WithInnerWidth(0)
	items := d.infoItems(max(1, frame.InnerWidth()-infoRowPadding))
	if len(items) == 0 {
		items = []components.Item{{Title: "(empty)", Disabled: true}}
	}
	help := "esc/enter close"
	d.page = components.CardBodyLines(frame, help)
	meta := ""
	if len(items) > d.page {
		help = "↑↓ pgup/pgdn scroll · esc/enter close"
		d.page = components.CardBodyLines(frame, help)
		d.offset = min(max(0, d.offset), len(items)-d.page)
		meta = fmt.Sprintf("%d-%d of %d", d.offset+1, d.offset+d.page, len(items))
	} else {
		d.offset = 0
	}
	view := components.RenderInfoCard(frame, components.InfoData{
		Title:          loadingTitle(d.title(), d.loading, d.frame),
		Meta:           meta,
		Items:          items,
		Selected:       -1,
		Footer:         d.footerItems(),
		FooterSelected: 0,
		Help:           help,
		Offset:         d.offset,
	})
	DrawCenter(scr, area, view)
	return nil
}

// infoRowPadding is what a row's style takes of the card's inner width.
const infoRowPadding = 4

func (d *Info) StartLoading() tea.Cmd {
	d.loading = true
	d.frame = 0
	return loadingTickCmd()
}

func (d *Info) StopLoading() {
	d.loading = false
	d.frame = 0
}

func (d *Info) title() string {
	if title := strings.TrimSpace(d.data.Title); title != "" {
		return title
	}
	return "Info"
}

func (d *Info) footerItems() []components.Item {
	return nil
}

// infoItems are the rows, else the text's lines with plain lines wrapped
// to width.
func (d *Info) infoItems(width int) []components.Item {
	if len(d.data.Rows) > 0 {
		return infoRowItems(d.data.Rows)
	}
	return infoTextItems(d.data.Text, width)
}

func infoRowItems(rows []InfoRow) []components.Item {
	items := make([]components.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, components.Item{
			Title:  strings.TrimSpace(row.Label),
			Status: strings.TrimSpace(row.Value),
		})
	}
	return items
}

func infoTextItems(text string, width int) []components.Item {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	items := make([]components.Item, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			items = append(items, components.Item{})
			continue
		}
		if label, value, ok := strings.Cut(line, "\t"); ok {
			items = append(items, components.Item{Title: strings.TrimSpace(label), Status: strings.TrimSpace(value)})
			continue
		}
		if label, value, ok := strings.Cut(line, ": "); ok {
			items = append(items, components.Item{Title: strings.TrimSpace(label), Status: strings.TrimSpace(value)})
			continue
		}
		for _, wrapped := range strings.Split(ansi.Wrap(line, width, " \t/\\._:=,;|-"), "\n") {
			items = append(items, components.Item{Title: wrapped, Disabled: true})
		}
	}
	return items
}
