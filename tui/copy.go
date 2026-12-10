package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	shared "github.com/astr4liteEx/chainkit/tui"
)

// copySelected writes the selected row's full detail, or just its ID, through
// OSC 52. It never asks the terminal to do anything else.
func (a *App) copySelected(reference bool) {
	_, item, ok := a.currentItem()
	if !ok {
		a.setNotice("nothing is selected", true)
		return
	}
	target := shared.CopyTarget{What: item.ID, Ref: item.ID}
	if !reference {
		target.Text = ansi.Strip(strings.Join(a.detailLines(), "\n"))
	}
	toast, err := shared.CopyTo(a.clip, target, reference)
	if err != nil {
		a.setNotice(toast, true)
		return
	}
	a.setNotice(toast, false)
}

// copyReportRow writes the six report columns as one line through OSC 52.
func (a *App) copyReportRow() {
	row := a.reportAtCursor()
	if row == nil {
		a.setNotice("nothing is selected", true)
		return
	}
	target := shared.CopyTarget{What: row.ID, Text: reportCopyLine(row), Ref: row.ID}
	toast, err := shared.CopyTo(a.clip, target, false)
	if err != nil {
		a.setNotice(toast, true)
		return
	}
	a.setNotice(toast, false)
}
