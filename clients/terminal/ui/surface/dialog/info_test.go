package dialog

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func drawInfo(info *Info) string {
	canvas := uv.NewScreenBuffer(100, 24)
	info.Draw(canvas, canvas.Bounds())
	return ansi.Strip(canvas.Render())
}

func TestALongInfoScrollsToItsEnd(t *testing.T) {
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	info := NewInfo(nil, InfoData{Title: "Step 1", Text: strings.Join(lines, "\n") + "\n" + strings.Repeat("word ", 60)})

	first := drawInfo(info)
	info.HandleMsg(tea.KeyPressMsg{Code: tea.KeyDown})
	second := drawInfo(info)
	info.HandleMsg(tea.KeyPressMsg{Code: tea.KeyEnd})
	last := drawInfo(info)

	if !strings.Contains(first, "line 01") || strings.Contains(first, "line 60") || !strings.Contains(first, "scroll") {
		t.Fatalf("first page:\n%s", first)
	}
	if strings.Contains(second, "line 01") || !strings.Contains(second, "line 02") {
		t.Fatalf("after one line down:\n%s", second)
	}
	if !strings.Contains(last, "line 60") || strings.Count(last, "word") != 60 {
		t.Fatalf("last page, with the long line wrapped whole:\n%s", last)
	}
}
