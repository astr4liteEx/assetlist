package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// reviewGeom is the Review body split: the table keeps full width until the
// inspector is opened, then docks right, stacks below, or takes the screen.
type reviewGeom struct {
	tableW, tableH     int
	inspectW, inspectH int
	place              shared.InspectorPlacement
}

// inspectGeom is the body split both workbenches use: the table keeps full
// width until the inspector is opened, then docks right, stacks below, or
// takes the screen.
func (a *App) inspectGeom(width, height int) reviewGeom {
	g := reviewGeom{tableW: width, tableH: height, inspectW: width, inspectH: height}
	if !a.inspectOpen {
		return g
	}
	g.place = shared.InspectorPlacementFor(width)
	switch g.place {
	case shared.InspectorSide:
		g.inspectW = shared.InspectorWidth(width)
		g.tableW = max(width-g.inspectW-1, 20)
	case shared.InspectorBottom:
		g.inspectH = shared.InspectorHeight(height)
		g.tableH = max(height-g.inspectH-1, 3)
	case shared.InspectorFull:
		g.tableW, g.tableH = 0, 0
	}
	return g
}

func (a *App) reviewGeom(width, height int) reviewGeom {
	return a.inspectGeom(width, height)
}

func (a *App) inventoryGeom(width, height int) reviewGeom {
	return a.inspectGeom(width, height)
}

// reviewTableHeight is the data area used by page movement.
func (a *App) reviewTableHeight() int {
	return max(a.reviewGeom(a.width, a.geometry().bodyH).tableH, 3)
}

func (a *App) headerText() string {
	line1 := a.headerFirstLine()
	if a.height < 20 || a.width < 60 {
		return line1
	}
	line2 := a.headerCounts()
	if line2 == "" {
		return line1
	}
	return line1 + "\n" + line2
}

func (a *App) headerFirstLine() string {
	pathWidth := max(a.width-term.CellWidth(spaceNames[a.space])-14, 4)
	path := term.Cut(a.file, pathWidth)
	line := a.theme.Bold("inventory") + "  " + a.theme.Accent(spaceNames[a.space]) + "  " + a.theme.Faint(path)
	return truncate(line, a.width)
}

func (a *App) headerCounts() string {
	var tabs []string
	for i, name := range spaceNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		if Space(i) == a.space {
			tabs = append(tabs, a.theme.Accent(label))
		} else {
			tabs = append(tabs, a.theme.Muted(label))
		}
	}
	parts := []string{strings.Join(tabs, a.theme.Faint(" · "))}
	switch a.space {
	case SpaceReview:
		counts := a.reviewCounts()
		if n := a.review.table.SelectionCount(); n > 0 {
			label := fmt.Sprintf("%d selected", n)
			if hidden := a.review.table.HiddenSelectionCount(); hidden > 0 {
				label += fmt.Sprintf(" · %d hidden by filter", hidden)
			}
			parts = append(parts, a.theme.Paint(shared.TokenWarn, label))
		}
		conflicts := "conflicts"
		if counts.conflicts == 1 {
			conflicts = "conflict"
		}
		parts = append(parts, fmt.Sprintf("%d to decide · %d %s · %d seen again",
			counts.todo, counts.conflicts, conflicts, counts.seenAgain))
		if sources := counts.sources; sources == 1 {
			parts = append(parts, "1 sighting")
		} else if sources > 1 {
			parts = append(parts, fmt.Sprintf("%d sightings", sources))
		}
		if shown := a.review.table.VisibleRows(); shown != counts.todo {
			parts = append(parts, fmt.Sprintf("showing %d", shown))
		}
		if a.review.filter != "" {
			parts = append(parts, a.theme.Faint("filter: "+term.CleanLine(a.review.filter)))
		}
		if a.review.search != "" {
			parts = append(parts, a.theme.Faint("search: "+term.CleanLine(a.review.search)))
		}
	case SpaceInventory:
		counts := a.inventoryCounts()
		if n := a.inv.table.SelectionCount(); n > 0 {
			label := fmt.Sprintf("%d selected", n)
			if hidden := a.inv.table.HiddenSelectionCount(); hidden > 0 {
				label += fmt.Sprintf(" · %d hidden by filter", hidden)
			}
			parts = append(parts, a.theme.Paint(shared.TokenWarn, label))
		}
		parts = append(parts, fmt.Sprintf("%d %s · %d %s · %d %s · %d uncovered",
			counts.assets, plural(counts.assets, "asset"),
			counts.components, plural(counts.components, "component"),
			counts.services, plural(counts.services, "service"),
			counts.withoutSightings))
		if counts.conflicts > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts.conflicts, plural(counts.conflicts, "conflict")))
		}
		if counts.stale > 0 {
			parts = append(parts, fmt.Sprintf("%d stale", counts.stale))
		}
		if a.inv.typeFilter != "" {
			parts = append(parts, "type "+a.inv.typeFilter)
		}
		if a.inv.filter != "" {
			parts = append(parts, a.theme.Faint("filter: "+term.CleanLine(a.inv.filter)))
		}
		if a.inv.search != "" {
			parts = append(parts, a.theme.Faint("search: "+term.CleanLine(a.inv.search)))
		}
	case SpaceReport:
		counts := a.reportCounts()
		parts = append(parts, countLine(counts.rows, "row"))
		if counts.conflicts > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts.conflicts, plural(counts.conflicts, "conflict")))
		}
		if counts.stale > 0 {
			parts = append(parts, fmt.Sprintf("%d stale", counts.stale))
		}
		if counts.incomplete > 0 {
			parts = append(parts, fmt.Sprintf("%d incomplete", counts.incomplete))
		}
		if counts.notSeen > 0 {
			parts = append(parts, fmt.Sprintf("%d not seen", counts.notSeen))
		}
		if counts.unknown > 0 {
			parts = append(parts, fmt.Sprintf("%d unknown", counts.unknown))
		}
		parts = append(parts, a.theme.Faint(a.reportOptions().Text()))
		if shown := a.report.table.VisibleRows(); shown != counts.rows {
			parts = append(parts, fmt.Sprintf("showing %d", shown))
		}
		if a.report.filter != "" {
			parts = append(parts, a.theme.Faint("filter: "+term.CleanLine(a.report.filter)))
		}
		if a.report.search != "" {
			parts = append(parts, a.theme.Faint("search: "+term.CleanLine(a.report.search)))
		}
	}
	return truncate(strings.Join(parts, a.theme.Faint(" · ")), a.width)
}

func sortArrow(asc bool) string {
	if asc {
		return "↑"
	}
	return "↓"
}

func countLine(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

func (a *App) footerText() string {
	notice := ""
	switch {
	case a.loading:
		notice = a.theme.Faint("reading the inventory…")
	case a.notice != "":
		if a.noticeErr {
			notice = a.theme.Error(a.notice)
		} else {
			notice = a.theme.Paint(shared.TokenOK, a.notice)
		}
	}
	hint := ""
	switch {
	case a.errText != "":
		hint = "ctrl-r retry · esc dismiss"
	case a.form != nil:
		hint = "enter run · esc cancel · tab next field"
	case a.confirm != nil:
		hint = "y or enter yes · n or esc no"
	case a.palette != nil:
		hint = "enter run · esc close · type to filter"
	case a.menu != nil:
		hint = "j/k move · enter run · esc close"
	case a.coverage:
		hint = "j/k scroll · esc close"
	case a.help:
		hint = "j/k scroll · esc or ? close"
	case a.inspectOpen:
		hint = "j/k scroll · tab table/inspector · [ ] sections · esc close · ? keys · q quit"
	case a.space == SpaceReview:
		hint = "v verify · s version+verify · r reject · e note · space select · V visible · a actions · f filter · / search · o sort · ? keys · q quit"
	case a.space == SpaceInventory && a.invTab == ViewAssets:
		hint = "enter inspect · left/right expand · , assets · . components · t type · / search · f filter · o sort · c coverage · n add · m merge · S split · ? keys"
	case a.space == SpaceInventory:
		hint = "enter inspect · , assets · . components · t type · / search · f filter · o sort · c coverage · v verify · s version+verify · r reject · e note · ? keys"
	case a.space == SpaceReport:
		hint = "enter provenance · c copy row · y detail · Y copy ID · / search · f filter · o sort · a actions · ctrl-r refresh · ? keys"
	}
	wrapped := lines(term.Wrap(hint, a.width))
	if len(wrapped) > 2 {
		wrapped = wrapped[:2]
		wrapped[1] = truncate(wrapped[1], max(a.width-1, 1)) + "…"
	}
	for i := range wrapped {
		wrapped[i] = a.theme.Faint(wrapped[i])
	}
	out := notice
	if len(wrapped) > 0 {
		if out != "" {
			out += "\n"
		}
		out += strings.Join(wrapped, "\n")
	}
	if out == "" {
		out = " "
	}
	return out
}

func (a *App) body() string {
	g := a.geometry()
	switch {
	case a.form != nil:
		return a.formBody(g)
	case a.confirm != nil:
		return a.confirmBody(g)
	case a.palette != nil:
		return a.paletteBody(g)
	case a.menu != nil:
		return a.menuBody(g)
	case a.coverage:
		return a.coverageBody(g)
	case a.help:
		return a.helpBody(g)
	}
	if a.errText != "" {
		banner := a.errorBanner(g.bodyW)
		used := len(banner) + 1
		height := max(g.bodyH-used, 3)
		return strings.Join(banner, "\n") + "\n" + a.spaceBody(g.bodyW, height)
	}
	return a.spaceBody(g.bodyW, g.bodyH)
}

func (a *App) spaceBody(width, height int) string {
	switch a.space {
	case SpaceReview:
		return a.reviewBody(width, height)
	case SpaceInventory:
		return a.inventoryBody(width, height)
	default:
		return a.reportBody(width, height)
	}
}

func (a *App) reviewBody(width, height int) string {
	g := a.reviewGeom(width, height)
	empty := "Nothing needs a person. A complete scan has no open sighting; new or changed records will appear here."
	if a.loadErr != "" {
		empty = "The inventory could not be read. Fix the problem above, then ctrl-r."
	}
	if a.review.filter != "" || a.review.search != "" {
		empty = "No rows match this filter or search. ctrl-f clears both."
	}
	title := "Review · sort " + a.review.sortField + " " + sortArrow(a.review.sortAsc)
	table := a.review.table.View(a.theme, title, a.focus == focusList, max(g.tableW, 0), max(g.tableH, 0), empty)
	switch g.place {
	case shared.InspectorSide:
		if !a.inspectOpen {
			return table
		}
		return joinColumns(table, a.reviewInspectorPanel(g.inspectW, g.inspectH, a.focus == focusDetail), 1)
	case shared.InspectorBottom:
		if !a.inspectOpen {
			return table
		}
		return stack(table, a.reviewInspectorPanel(g.inspectW, g.inspectH, a.focus == focusDetail), 0)
	case shared.InspectorFull:
		return a.reviewInspectorPanel(g.inspectW, g.inspectH, true)
	}
	return table
}

func (a *App) reviewInspectorPanel(width, height int, focused bool) string {
	title := "Inspector"
	if c := a.reviewAtCursor(); c != nil {
		title = c.ID + "  " + c.Title()
	}
	return a.inspectorPanel(title, width, height, focused)
}

// inspectorPanel draws the on-demand inspector with the shared frame and the
// current scroll offset.
func (a *App) inspectorPanel(title string, width, height int, focused bool) string {
	if title == "" {
		title = "Inspector"
	}
	body := a.detailLines()
	scroll := min(a.detailScroll, max(len(body)-max(height-2, 1), 0))
	return shared.InspectorFrame(a.theme, title, focused, width, height, clipLines(body, scroll, max(height-2, 0)))
}

func (a *App) inventoryBody(width, height int) string {
	g := a.inventoryGeom(width, height)
	empty := "No assets yet. Press n to add one by hand, or import a scan."
	switch {
	case a.loadErr != "":
		empty = "The inventory could not be read. Fix the problem above, then ctrl-r."
	case a.inv.filter != "" || a.inv.search != "" || a.inv.typeFilter != "":
		empty = "No rows match this filter, type or search. ctrl-f clears all three."
	case a.invTab == ViewComponents && a.inv.typeFilter == "service":
		empty = "No services are stored yet."
	case a.invTab == ViewComponents:
		empty = "No components yet. Press n to add one by hand, or import a scan."
	}
	title := a.inventoryRootName() + " · sort " + a.inv.sortField + " " + sortArrow(a.inv.sortAsc)
	if a.inv.groupField != "" {
		title = a.inventoryRootName() + " · group " + a.inv.groupField + " · sort " + a.inv.sortField + " " + sortArrow(a.inv.sortAsc)
	}
	table := a.inv.table.View(a.theme, title, a.focus == focusList, max(g.tableW, 0), max(g.tableH, 0), empty)
	switch g.place {
	case shared.InspectorSide:
		if !a.inspectOpen {
			return table
		}
		return joinColumns(table, a.inventoryInspectorPanel(g.inspectW, g.inspectH, a.focus == focusDetail), 1)
	case shared.InspectorBottom:
		if !a.inspectOpen {
			return table
		}
		return stack(table, a.inventoryInspectorPanel(g.inspectW, g.inspectH, a.focus == focusDetail), 0)
	case shared.InspectorFull:
		return a.inventoryInspectorPanel(g.inspectW, g.inspectH, true)
	}
	return table
}

func (a *App) inventoryInspectorPanel(width, height int, focused bool) string {
	title := "Inspector"
	if row, ok := a.inventoryCursor(); ok {
		title = row.id + "  " + row.title
	}
	return a.inspectorPanel(title, width, height, focused)
}

// reportBody draws the read-only six-column table and, on demand, its
// provenance inspector. Summary failures and warnings stay in an inline strip
// so the decoded rows remain usable.
func (a *App) reportBody(width, height int) string {
	strip := a.reportStatusLines(width)
	contentH := max(height-len(strip), 3)
	g := a.reportGeom(width, contentH)
	empty := "No verified report rows yet. Verify components and assess them first."
	switch {
	case a.loadErr != "":
		empty = "The inventory could not be read. Fix the problem above, then ctrl-r."
	case a.data.SummaryErr != "" && len(a.data.Summaries) == 0:
		empty = "The summary command did not finish; see the message above, then ctrl-r."
	case a.report.filter != "" || a.report.search != "":
		empty = "No report rows match this filter or search. ctrl-f clears both."
	case len(a.data.Summaries) == 0:
		empty = "No verified report rows yet. Verify components and assess them first."
	}
	title := "Report · sort " + a.report.sortField + " " + sortArrow(a.report.sortAsc)
	if a.report.groupField != "" {
		title = "Report · group " + a.report.groupField + " · sort " + a.report.sortField + " " + sortArrow(a.report.sortAsc)
	}
	table := a.report.table.View(a.theme, title, a.focus == focusList, max(g.tableW, 0), max(g.tableH, 0), empty)
	content := table
	switch g.place {
	case shared.InspectorSide:
		if a.inspectOpen {
			content = joinColumns(table, a.reportInspectorPanel(g.inspectW, g.inspectH, a.focus == focusDetail), 1)
		}
	case shared.InspectorBottom:
		if a.inspectOpen {
			content = stack(table, a.reportInspectorPanel(g.inspectW, g.inspectH, a.focus == focusDetail), 0)
		}
	case shared.InspectorFull:
		content = a.reportInspectorPanel(g.inspectW, g.inspectH, true)
	}
	if len(strip) > 0 {
		return strings.Join(strip, "\n") + "\n" + content
	}
	return content
}

func (a *App) reportInspectorPanel(width, height int, focused bool) string {
	title := "Inspector"
	if row := a.reportAtCursor(); row != nil {
		title = row.ID + "  " + row.Title()
	}
	return a.inspectorPanel(title, width, height, focused)
}

func (a *App) reportGeom(width, height int) reviewGeom {
	return a.inspectGeom(width, height)
}

func (a *App) reportTableHeight() int {
	height := max(a.geometry().bodyH-len(a.reportStatusLines(a.width)), 3)
	return max(a.reportGeom(a.width, height).tableH, 3)
}

func (a *App) errorBanner(width int) []string {
	label, detail, _ := strings.Cut(a.errText, "\n\n")
	label = strings.TrimSpace(label)
	title := "The command did not finish"
	if label != "" {
		title += " · " + label
	}
	out := []string{a.theme.Error(a.theme.Bold(title))}
	for _, line := range lines(term.CleanBlock(detail)) {
		out = append(out, lines(term.Wrap(line, max(width-2, 10)))...)
		if len(out) >= 4 {
			break
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return append(out, a.theme.Faint("ctrl-r retry · esc dismiss"))
}

func (a *App) openMenu() {
	items := []menuItem{}
	switch a.space {
	case SpaceReview:
		items = append(items,
			menuItem{"Inspect or close the inspector", shared.ActionOpen},
			menuItem{"Verify the selected components", ActionVerify},
			menuItem{"Correct the version and verify", ActionSetVersion},
			menuItem{"Reject the selected components", ActionReject},
			menuItem{"Add or edit a note", ActionNote},
			menuItem{"Select or deselect the row", ActionToggleSelect},
			menuItem{"Select every visible row", ActionSelectVisible},
			menuItem{"Filter by field", ActionFilter},
			menuItem{"Quick search", ActionSearch},
			menuItem{"Sort the queue", ActionSort},
			menuItem{"Read the inventory again", ActionRefresh},
		)
	case SpaceInventory:
		items = append(items, menuItem{"Inspect the selected record", shared.ActionOpen})
		if a.invTab == ViewAssets {
			items = append(items,
				menuItem{"Expand the asset", ActionUnfold},
				menuItem{"Collapse the asset", ActionFold},
				menuItem{"Add by hand", ActionAdd},
				menuItem{"Merge the asset into another", ActionMerge},
				menuItem{"Split components from the asset", ActionSplit},
				menuItem{"Add or edit a note", ActionNote},
				menuItem{"Show components", ActionInventoryParts},
				menuItem{"Show coverage", ActionCoverage},
				menuItem{"Cycle the type filter", ActionTypeFilter},
				menuItem{"Read the inventory again", ActionRefresh},
			)
		} else {
			items = append(items,
				menuItem{"Verify the selected components", ActionVerify},
				menuItem{"Correct the version and verify", ActionSetVersion},
				menuItem{"Reject the selected components", ActionReject},
				menuItem{"Add or edit a note", ActionNote},
				menuItem{"Show assets", ActionInventoryAssets},
				menuItem{"Show coverage", ActionCoverage},
				menuItem{"Cycle the type filter", ActionTypeFilter},
				menuItem{"Read the inventory again", ActionRefresh},
			)
		}
	case SpaceReport:
		items = append(items,
			menuItem{"Inspect the report row's provenance", shared.ActionOpen},
			menuItem{"Copy the row's six columns", ActionCopyRow},
			menuItem{"Copy the row's stable ID", shared.ActionCopyRef},
			menuItem{"Filter the report", ActionFilter},
			menuItem{"Quick search the report", ActionSearch},
			menuItem{"Sort or group the report", ActionSort},
		)
		if a.report.includeUnverified {
			items = append(items, menuItem{"Leave unverified rows out", ActionReportUnverified})
		} else {
			items = append(items, menuItem{"Include unverified rows", ActionReportUnverified})
		}
		if a.report.allowIncomplete {
			items = append(items, menuItem{"Refuse stale or missing assessments", ActionReportIncomplete})
		} else {
			items = append(items, menuItem{"Allow stale or missing assessments", ActionReportIncomplete})
		}
		if a.report.includeNotSeen {
			items = append(items, menuItem{"Leave not-seen components out", ActionReportNotSeen})
		} else {
			items = append(items, menuItem{"Include not-seen components", ActionReportNotSeen})
		}
		items = append(items, menuItem{"Read the inventory again", ActionRefresh})
	}
	a.menu = &menuState{title: "Actions · " + spaceNames[a.space], items: items}
}

func (a *App) handleMenu(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := shared.KeyFrom(msg)
	m := a.menu
	switch {
	case key.Code == tea.KeyEsc:
		a.menu = nil
	case key.Code == tea.KeyDown, key.Code == 'j':
		m.cursor = min(m.cursor+1, len(m.items)-1)
	case key.Code == tea.KeyUp, key.Code == 'k':
		m.cursor = max(m.cursor-1, 0)
	case key.Code == tea.KeyEnter:
		item, ok := m.selected()
		a.menu = nil
		if ok {
			return a.handleAction(item.action)
		}
	}
	return a, nil
}

func (a *App) menuBody(g geometry) string {
	m := a.menu
	width := min(max(g.bodyW-6, 20), 74)
	height := min(len(m.items)+4, g.bodyH)
	var body []string
	body = append(body, a.theme.Faint("Only actions that apply here are listed."), "")
	for i, item := range m.items {
		mark := "  "
		line := item.label
		if i == m.cursor {
			mark = "> "
			line = a.theme.Selected().Render(" " + truncate(line, max(width-4, 10)) + " ")
		} else {
			line = "  " + truncate(line, max(width-4, 10))
		}
		body = append(body, mark+line)
	}
	body = append(body, "", a.theme.Faint("enter run · esc close"))
	return center(shared.InspectorFrame(a.theme, m.title, true, width, height, body), g.bodyW, g.bodyH)
}

func sortFieldForColumn(column int) string {
	switch column {
	case 0:
		return "component"
	case 1:
		return "type"
	case 2:
		return "product"
	case 3:
		return "target"
	case 4:
		return "reason"
	case 5:
		return "coverage"
	case 6:
		return "updated"
	}
	return "severity"
}

// handleMouseClick selects a table row, opens it on a double click, and
// sorts by a clicked column heading. A shift click selects the range from the
// table's anchor. Clicking an asset's disclosure marker expands it.
func (a *App) handleMouseClick(msg tea.MouseClickMsg) tea.Cmd {
	if a.space != SpaceReview && a.space != SpaceInventory && a.space != SpaceReport {
		return nil
	}
	if a.form != nil || a.confirm != nil || a.palette != nil || a.menu != nil || a.help || a.coverage {
		return nil
	}
	var table *shared.Table
	g := a.reviewGeom(a.width, a.geometry().bodyH)
	switch a.space {
	case SpaceInventory:
		table = a.inv.table
		g = a.inventoryGeom(a.width, a.geometry().bodyH)
	case SpaceReport:
		table = a.report.table
		g = a.reportGeom(a.width, a.geometry().bodyH)
	default:
		table = a.review.table
	}
	if a.inspectOpen && g.place == shared.InspectorFull {
		return nil
	}
	banner := 0
	if a.errText != "" {
		banner = len(a.errorBanner(g.tableW)) + 1
	}
	strip := 0
	if a.space == SpaceReport {
		strip = len(a.reportStatusLines(a.width))
	}
	innerY := msg.Y - len(lines(a.headerText())) - banner - strip - 1
	innerX := msg.X - 1
	if innerY < 0 || innerX < 0 || msg.X >= g.tableW {
		return nil
	}
	if innerY == 0 {
		column := table.HitColumn(innerX)
		if column < 0 {
			return nil
		}
		switch a.space {
		case SpaceInventory:
			field := a.inventorySortFieldForColumn(column)
			if a.inv.sortField == field {
				a.inv.sortAsc = !a.inv.sortAsc
			} else {
				a.inv.sortField = field
				a.inv.sortAsc = true
			}
			a.buildInventory()
			a.setNotice("sorted by "+field+" "+sortArrow(a.inv.sortAsc), false)
		case SpaceReport:
			field := a.reportSortFieldForColumn(column)
			if a.report.sortField == field {
				a.report.sortAsc = !a.report.sortAsc
			} else {
				a.report.sortField = field
				a.report.sortAsc = true
			}
			a.buildReport()
			a.setNotice("sorted by "+field+" "+sortArrow(a.report.sortAsc), false)
		default:
			field := sortFieldForColumn(column)
			if a.review.sortField == field {
				a.review.sortAsc = !a.review.sortAsc
			} else {
				a.review.sortField = field
				a.review.sortAsc = true
			}
			a.buildReview()
			a.setNotice("sorted by "+field+" "+sortArrow(a.review.sortAsc), false)
		}
		return nil
	}
	row, ok := table.HitRow(innerY)
	if !ok {
		return nil
	}
	if msg.Mod&tea.ModShift != 0 && a.space != SpaceReport {
		if n := table.SelectRange(row); n > 0 {
			a.setNotice(fmt.Sprintf("%d selected", table.SelectionCount()), false)
		}
		return nil
	}
	if a.space == SpaceInventory && innerX < 4 {
		rows := table.Rows()
		if row >= 0 && row < len(rows) {
			if asset, _ := rows[row].Data.(*Asset); asset != nil {
				a.inv.expanded[asset.ID] = !a.inv.expanded[asset.ID]
				a.buildInventory()
				table.Select(rowWithID(table, asset.ID))
				return nil
			}
		}
	}
	table.Select(row)
	now := time.Now()
	double := a.lastClickRow == row && now.Sub(a.lastClick) < 500*time.Millisecond
	a.lastClick, a.lastClickRow = now, row
	if double {
		a.inspect()
	}
	return nil
}

// rowWithID finds a row index after the table was rebuilt.
func rowWithID(table *shared.Table, id string) int {
	for i, row := range table.Rows() {
		if row.ID == id {
			return i
		}
	}
	return 0
}

func (a *App) handleMouseWheel(msg tea.MouseWheelMsg) tea.Cmd {
	switch msg.Button {
	case tea.MouseWheelUp:
		a.move(-3)
	case tea.MouseWheelDown:
		a.move(3)
	}
	return nil
}
