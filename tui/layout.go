package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// truncate cuts styled text to width cells, marking the cut. Data is cleaned
// before it is styled, so only our own escapes are in the string.
func truncate(text string, width int) string {
	if width <= 0 {
		return text
	}
	if ansi.StringWidth(text) <= width {
		return text
	}
	return ansi.Truncate(text, width, "…")
}

func pad(text string, width int) string {
	if width <= 0 {
		return text
	}
	w := ansi.StringWidth(text)
	if w >= width {
		return truncate(text, width)
	}
	return text + strings.Repeat(" ", width-w)
}

// lines splits text into lines.
func lines(text string) []string { return strings.Split(text, "\n") }

// panel draws a rounded panel exactly width by height cells. Height includes
// the border; a zero height draws every line. The title is cut to fit.
func panel(t shared.Theme, title string, focused bool, width, height int, body []string) string {
	if width <= 0 || height == 1 {
		if len(body) == 0 {
			return ""
		}
		if height == 1 {
			return pad(truncate(body[0], max(width, 0)), max(width, 0))
		}
		return strings.Join(body, "\n")
	}
	inner := max(width-2, 0)
	border := t.Style(shared.TokenBorder)
	if focused {
		border = t.Style(shared.TokenBorderFocus)
	}
	bar := border.Render("│")
	title = term.CleanLine(title)
	if inner > 0 {
		title = truncate(title, max(inner-3, 0))
	}
	top := "╭"
	if title != "" {
		top += "─ " + t.Bold(title) + " "
		if inner > 0 {
			top += strings.Repeat("─", max(inner-term.CellWidth(title)-3, 0))
		}
	} else if inner > 0 {
		top += strings.Repeat("─", inner)
	}
	top += "╮"
	bottom := "╰" + strings.Repeat("─", max(inner, 0)) + "╯"

	rows := body
	if height > 2 {
		rows = make([]string, height-2)
		for i := range rows {
			if i < len(body) {
				rows[i] = body[i]
			}
		}
	}
	var b strings.Builder
	b.WriteString(border.Render(top) + "\n")
	for _, line := range rows {
		b.WriteString(bar + pad(truncate(line, inner), inner) + bar + "\n")
	}
	b.WriteString(border.Render(bottom))
	return b.String()
}

// joinColumns puts two same-height panels side by side.
func joinColumns(left, right string, gap int) string {
	l, r := lines(left), lines(right)
	n := max(len(l), len(r))
	var b strings.Builder
	for i := 0; i < n; i++ {
		var a, c string
		if i < len(l) {
			a = l[i]
		}
		if i < len(r) {
			c = r[i]
		}
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(a + strings.Repeat(" ", max(gap, 0)) + c)
	}
	return b.String()
}

// stack puts one panel above another, clipping each to its height.
func stack(top, bottom string, gap int) string {
	return top + strings.Repeat("\n", max(gap, 0)+1) + bottom
}

// center places a block in the middle of width by height cells.
func center(block string, width, height int) string {
	body := lines(block)
	top := max((height-len(body))/2, 0)
	var out []string
	for i := 0; i < top; i++ {
		out = append(out, "")
	}
	for _, line := range body {
		left := max((width-ansi.StringWidth(line))/2, 0)
		out = append(out, strings.Repeat(" ", left)+line)
	}
	for len(out) < height {
		out = append(out, "")
	}
	if len(out) > height {
		out = out[:height]
	}
	return strings.Join(out, "\n")
}

// clipLines returns at most height lines starting at offset.
func clipLines(body []string, offset, height int) []string {
	if offset < 0 {
		offset = 0
	}
	if offset >= len(body) {
		return nil
	}
	end := len(body)
	if height > 0 {
		end = min(offset+height, len(body))
	}
	return body[offset:end]
}
