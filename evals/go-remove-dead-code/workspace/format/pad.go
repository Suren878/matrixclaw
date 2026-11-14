package format

import "strings"

const oldSeparator = " | "

func padRight(s string, width int) string {
	return s + strings.Repeat(" ", width-len(s))
}

func padLeftOld(s string, width int) string {
	return strings.Repeat(" ", width-len(s)) + s
}

// legacyTable is the old right-aligned rendering.
func legacyTable(rows [][]string) string {
	widths := columnWidths(rows)
	var b strings.Builder
	for _, row := range rows {
		for i, cell := range row {
			if i > 0 {
				b.WriteString(oldSeparator)
			}
			b.WriteString(padLeftOld(cell, widths[i]))
		}
		b.WriteString("\n")
	}
	return b.String()
}
