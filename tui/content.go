package tui

import (
	"fmt"
	"strings"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// geometry is the body size left below the header and above the footer.
type geometry struct {
	bodyW, bodyH int
}

func (a *App) geometry() geometry {
	header := len(lines(a.headerText()))
	footer := len(lines(a.footerText()))
	return geometry{bodyW: a.width, bodyH: max(a.height-header-footer, 1)}
}

func (a *App) currentItem() (string, shared.Item, bool) {
	switch a.space {
	case SpaceReview:
		if component := a.reviewAtCursor(); component != nil {
			return component.ID, shared.Item{ID: component.ID, Title: component.Title(), Data: component}, true
		}
	case SpaceInventory:
		if row, ok := a.inventoryCursor(); ok {
			return row.id, inventoryItemOf(row), true
		}
	case SpaceReport:
		if row := a.reportAtCursor(); row != nil {
			return row.ID, shared.Item{ID: row.ID, Title: row.Title(), Data: row}, true
		}
	}
	return "", shared.Item{}, false
}

// detailLines is the right side: what the selected record is, what the scans
// saw, and the person's decision.
func (a *App) detailLines() []string {
	_, item, ok := a.currentItem()
	if !ok {
		return []string{a.theme.Faint("Select a row to inspect it.")}
	}
	if a.space == SpaceReview {
		if component, ok := item.Data.(*Component); ok {
			return a.reviewInspectorLines(component)
		}
	}
	if a.space == SpaceInventory {
		if row, ok := a.inventoryCursor(); ok {
			return a.inventoryInspectorLines(row)
		}
	}
	if a.space == SpaceReport {
		if row := a.reportAtCursor(); row != nil {
			return a.reportInspectorLines(row)
		}
	}
	switch value := item.Data.(type) {
	case *Component:
		return flattenLines(a.componentLines(value))
	case *Asset:
		return flattenLines(a.assetLines(value))
	case *SummaryRow:
		return a.reportInspectorLines(value)
	}
	return []string{a.theme.Faint("This row has no detail.")}
}

// flattenLines splits values that wrapped into several lines, so the panel's
// fixed row count is the number of screen lines.
func flattenLines(in []string) []string {
	var out []string
	for _, line := range in {
		parts := strings.Split(line, "\n")
		out = append(out, parts...)
	}
	return out
}

func (a *App) detailWidth() int {
	g := a.inspectGeom(a.width, a.geometry().bodyH)
	return max(g.inspectW-2, 10)
}

// detailSize is the visible line area of the inspector: width and height
// inside its border and title.
func (a *App) detailSize() (int, int) {
	height := a.geometry().bodyH
	if a.space == SpaceReport {
		height = max(height-len(a.reportStatusLines(a.width)), 3)
	}
	g := a.inspectGeom(a.width, height)
	return max(g.inspectW-2, 10), max(g.inspectH-2, 1)
}

func (a *App) heading(text string) string {
	return a.theme.Bold(text)
}

func (a *App) section(text string) string {
	return "\n" + a.theme.Bold(text) + "\n" + a.theme.Faint(strings.Repeat("─", min(a.detailWidth(), term.CellWidth(text)+12)))
}

func (a *App) field(label, value string) string {
	if value == "" {
		return ""
	}
	prefix := a.theme.Faint(label + ": ")
	if strings.ContainsAny(value, "\x1b") {
		return prefix + value
	}
	width := max(a.detailWidth()-term.CellWidth(label)-2, 8)
	wrapped := lines(term.Wrap(value, width))
	indent := strings.Repeat(" ", term.CellWidth(label)+2)
	out := prefix + wrapped[0]
	for _, line := range wrapped[1:] {
		out += "\n" + indent + line
	}
	return out
}

func (a *App) severityLine(o *Observation) string {
	if o.Claim == nil || o.Claim.Severity == "" {
		return ""
	}
	rank := SeverityRank(o.Claim.Severity)
	word := a.theme.SeverityWord(o.Claim.Severity, rank)
	text := word
	if o.Claim.Status != "" {
		text += " " + o.Claim.Status
	}
	if o.Claim.Title != "" {
		text += "  " + term.CleanLine(o.Claim.Title)
	}
	return text
}

func (a *App) observationLines(o *Observation) []string {
	source := "unknown"
	if o.Source != nil {
		source = o.Source.Type
		if o.Source.ScanID != "" {
			source += "/" + o.Source.ScanID
		}
	}
	out := []string{a.theme.Bold(fmt.Sprintf("%s  %s  %s", o.ID, term.CleanLine(source), term.CleanLine(o.Seen)))}
	if o.Identity != nil {
		var parts []string
		for _, f := range o.Identity.Fields() {
			parts = append(parts, f.Name+"="+f.Value)
		}
		if len(parts) > 0 {
			out = append(out, a.theme.Faint(strings.Join(parts, " ")))
		}
	}
	if line := a.severityLine(o); line != "" {
		out = append(out, line)
	}
	if o.Claim != nil {
		if len(o.Claim.CVE) > 0 {
			out = append(out, "cve: "+strings.Join(o.Claim.CVE, ", "))
		}
		if o.Claim.FixedVersion != "" {
			out = append(out, "fixed in: "+o.Claim.FixedVersion)
		}
		if o.Claim.Evidence != "" {
			out = append(out, a.theme.Faint(term.CleanBlock(o.Claim.Evidence)))
		}
	}
	return out
}

func (a *App) componentLines(c *Component) []string {
	var out []string
	out = append(out, a.heading(c.Title()))
	out = append(out, a.field("ID", c.ID), a.field("Type", c.Type), a.field("Place", a.data.ComponentPlace(c)))
	if c.Notes != "" {
		out = append(out, a.field("Notes", c.Notes))
	}

	out = append(out, a.section("Decision"))
	state := c.State()
	out = append(out, a.field("State", a.theme.StateWord(state)))
	if v := c.Verification; v != nil {
		if v.At != "" {
			out = append(out, a.field("At", v.At))
		}
		if v.Note != "" {
			out = append(out, a.field("Note", v.Note))
		}
		if v.Identity != nil && v.Identity.Version != "" {
			out = append(out, a.field("Verified version", v.Identity.Version))
		}
	}
	if len(c.Review.Reasons) > 0 {
		out = append(out, a.field("To do", strings.Join(c.Review.Reasons, ", ")))
	}
	if c.Review.NotSeen {
		out = append(out, a.field("Coverage", "not seen by a later complete scan"))
	}

	out = append(out, a.section("Identity"))
	for _, f := range c.Identity.Fields() {
		out = append(out, a.field(f.Name, f.Value))
	}
	if len(c.Overrides) > 0 {
		var names []string
		for name := range c.Overrides {
			names = append(names, name)
		}
		sortStrings(names)
		out = append(out, a.field("Overrides", strings.Join(names, ", ")))
	}

	if len(c.Review.Conflicts) > 0 {
		out = append(out, a.section("Sources disagree"))
		for _, conflict := range c.Review.Conflicts {
			out = append(out, a.theme.Paint(shared.TokenWarn, term.CleanLine(conflict.Member)))
			for _, s := range conflict.Sightings {
				out = append(out, fmt.Sprintf("  %v  %s  %s  %s", s.Value, term.CleanLine(s.Source), term.CleanLine(s.Seen), term.CleanLine(s.ObservationID)))
			}
		}
	}

	if assessment := c.Review.Assessment; assessment != nil {
		out = append(out, a.section("Assessment"))
		out = append(out, a.field("Action", assessment.Action), a.field("Outdated", assessment.Outdated), a.field("Unsupported", assessment.Unsupported), a.field("Latest", assessment.Latest), a.field("Assessed", assessment.AssessedAt), a.field("Expires", assessment.ExpiresAt))
		if len(assessment.Reasons) > 0 {
			out = append(out, a.field("Reasons", strings.Join(assessment.Reasons, ", ")))
		}
		if len(assessment.Claims) > 0 {
			out = append(out, a.field("Claims", strings.Join(assessment.Claims, ", ")))
		}
	}

	observations := a.data.ObservationsFor(c.ID)
	out = append(out, a.section(fmt.Sprintf("What each scan saw (%d)", len(observations))))
	if len(observations) == 0 {
		out = append(out, a.theme.Faint("No sightings are stored for this component."))
	}
	for i, o := range observations {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, a.observationLines(o)...)
	}
	return out
}

func (a *App) assetLines(asset *Asset) []string {
	var out []string
	out = append(out, a.heading(asset.Title()))
	out = append(out, a.field("ID", asset.ID), a.field("Type", asset.Type), a.field("Site", asset.Site))
	out = append(out, a.field("Hostname", asset.Hostname))
	out = append(out, a.field("Aliases", strings.Join(asset.Aliases, ", ")))
	out = append(out, a.field("IPs", strings.Join(asset.IPs, ", ")))
	out = append(out, a.field("MACs", strings.Join(asset.MACs, ", ")))
	if asset.Notes != "" {
		out = append(out, a.field("Notes", asset.Notes))
	}
	components := a.data.ComponentsOn(asset.ID)
	out = append(out, a.section(fmt.Sprintf("Components (%d)", len(components))))
	if len(components) == 0 {
		out = append(out, a.theme.Faint("No components are attached to this asset."))
	}
	for _, c := range components {
		out = append(out, fmt.Sprintf("%s  %s  %s", c.ID, c.Title(), a.theme.StateWord(c.State())))
	}
	var services []string
	for _, s := range a.data.Services {
		if s.AssetID == asset.ID {
			services = append(services, s.ID+"  "+s.Title())
		}
	}
	out = append(out, a.section(fmt.Sprintf("Services (%d)", len(services))))
	if len(services) == 0 {
		out = append(out, a.theme.Faint("No services are attached to this asset."))
	}
	out = append(out, services...)
	return out
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// modal puts a panel in the middle of the body.
func (a *App) modal(g geometry, title string, lines []string) string {
	innerWidth := min(max(g.bodyW-2, 10), 88)
	height := min(len(lines)+2, g.bodyH)
	return center(panel(a.theme, title, true, innerWidth, height, lines), g.bodyW, g.bodyH)
}

func (a *App) formBody(g geometry) string {
	f := a.form
	innerWidth := min(max(g.bodyW-4, 10), 84)
	var body []string
	body = append(body, a.theme.Faint("tab next field · enter run · esc cancel"))
	body = append(body, "")
	body = append(body, lines(f.form.View(a.theme, innerWidth))...)
	if f.kind == formAddComponent {
		body = append(body, "")
		body = append(body, a.theme.Faint("A single hand addition is verified; flag it to leave it for review."))
	}
	if f.kind == formFilter && a.space == SpaceReview {
		body = append(body, "")
		body = append(body, a.theme.Faint("Fields: state: type: severity: reason: target: site: product: coverage: seen:<date> has:conflict has:cve is:stale is:not-seen is:unverified"))
	}
	if f.kind == formFilter && a.space == SpaceInventory {
		body = append(body, "")
		body = append(body, a.theme.Faint(inventoryFilterHelp()))
	}
	if f.kind == formFilter && a.space == SpaceReport {
		body = append(body, "")
		body = append(body, a.theme.Faint(reportFilterHelp()))
	}
	return a.modal(g, f.title, body)
}

func (a *App) confirmBody(g geometry) string {
	c := a.confirm
	width := min(max(g.bodyW-6, 10), 80)
	body := lines(term.Wrap(c.text, width))
	body = append(body, "", a.theme.Paint(shared.TokenWarn, "y or enter: yes · n or esc: no"))
	return a.modal(g, c.title, body)
}

func (a *App) paletteBody(g geometry) string {
	innerWidth := min(max(g.bodyW-4, 10), 88)
	height := max(g.bodyH-2, 1)
	body := lines(a.palette.View(a.theme, innerWidth, height))
	return a.modal(g, "Commands", body)
}

func (a *App) helpBody(g geometry) string {
	body := a.helpLines()
	scroll := min(a.helpScroll, max(len(body)-max(g.bodyH-2, 1), 0))
	return a.modal(g, "Keys", clipLines(body, scroll, max(g.bodyH-2, 0)))
}

func (a *App) coverageBody(g geometry) string {
	body := a.coverageLines()
	scroll := min(a.coverageScroll, max(len(body)-max(g.bodyH-2, 1), 0))
	return a.modal(g, "Coverage", clipLines(body, scroll, max(g.bodyH-2, 0)))
}

func (a *App) helpLines() []string {
	var out []string
	out = append(out, a.theme.Faint("Actions use report-tui's key names; ctrl-p opens the command palette."), "")
	out = append(out, a.theme.Faint("Mouse: click select · double-click inspect · shift-click range · wheel scroll · header sort · click ▸/▾ to expand"), "")
	for _, d := range a.catalog {
		keys := a.bindings.Written(d.Action)
		if keys == "" {
			continue
		}
		out = append(out, a.theme.Accent(keys)+"  "+d.Summary)
	}
	out = append(out, "", a.theme.Faint("Press ? or esc to close."))
	return out
}

func (a *App) errorBody(g geometry) string {
	inner := min(max(g.bodyW-6, 10), 84)
	body := lines(term.Wrap(a.errText, inner))
	body = append(body, "", a.theme.Faint("esc close · j/k scroll"))
	scroll := min(a.errScroll, max(len(body)-max(g.bodyH-2, 1), 0))
	return a.modal(g, "The command did not finish", clipLines(body, scroll, max(g.bodyH-2, 0)))
}
