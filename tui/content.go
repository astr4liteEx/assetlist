package tui

import (
	"fmt"
	"strings"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// geometry is the body split for the current width, height and focus.
type geometry struct {
	bodyW, bodyH     int
	listW, listH     int
	detailW, detailH int
}

func (a *App) geometry() geometry {
	header := len(lines(a.headerText()))
	footer := len(lines(a.footerText()))
	bodyH := max(a.height-header-footer, 1)
	g := geometry{bodyW: a.width, bodyH: bodyH, listW: a.width, listH: bodyH, detailW: a.width, detailH: bodyH}
	if a.expanded {
		g.listW, g.listH = 0, 0
		return g
	}
	if a.width >= 76 {
		g.listW = min(max(a.width*2/5, 30), max(a.width-24, 10))
		g.detailW = max(a.width-g.listW-1, 10)
		return g
	}
	g.listH = max(bodyH/2, 3)
	g.detailH = max(bodyH-g.listH-1, 1)
	return g
}

func (a *App) legacyView() View { return ViewReport }

func (a *App) listPanel(width, height int) string {
	legacy := a.legacyView()
	title := viewNames[legacy]
	empty := ""
	switch legacy {
	case ViewAssets:
		empty = "No assets yet. Press n to add one by hand."
	case ViewComponents:
		empty = "No components yet. Press n to add one by hand, or import a scan."
	case ViewReport:
		switch {
		case a.data.SummaryErr != "":
			empty = "The report could not be built. See the message below, then ctrl-r."
		case len(a.data.Summaries) == 0:
			empty = "No verified report rows yet. Verify components and assess them first."
		}
	}
	if a.loadErr != "" {
		empty = "The inventory could not be read. Fix the problem above, then ctrl-r."
	}
	return a.state().list.View(a.theme, title, a.focus == focusList, width, height, empty)
}

func (a *App) detailPanel(width, height int, focused bool) string {
	title := "Detail"
	if id, item, ok := a.currentItem(); ok {
		title = id
		if item.Title != "" {
			title += "  " + item.Title
		}
	}
	body := a.detailLines()
	scroll := min(a.detailScroll, max(len(body)-max(height-2, 1), 0))
	return panel(a.theme, title, focused, width, height, clipLines(body, scroll, max(height-2, 0)))
}

func (a *App) currentItem() (string, shared.Item, bool) {
	switch a.space {
	case SpaceReview:
		if component := a.reviewAtCursor(); component != nil {
			return component.ID, shared.Item{ID: component.ID, Title: component.Title(), Data: component}, true
		}
		return "", shared.Item{}, false
	case SpaceInventory:
		if row, ok := a.inventoryCursor(); ok {
			return row.id, inventoryItemOf(row), true
		}
		return "", shared.Item{}, false
	}
	st := a.state()
	if _, item, ok := st.list.Selected(); ok {
		return item.ID, item, true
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
	switch value := item.Data.(type) {
	case *Component:
		return flattenLines(a.componentLines(value))
	case *Asset:
		return flattenLines(a.assetLines(value))
	case *SummaryRow:
		return flattenLines(a.summaryLines(value))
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
	if a.space == SpaceReview || a.space == SpaceInventory {
		g := a.inspectGeom(a.width, a.geometry().bodyH)
		return max(g.inspectW-2, 10)
	}
	g := a.geometry()
	return max(g.detailW-2, 10)
}

// detailSize is the visible line area of the detail panel: width and height
// inside its border and title.
func (a *App) detailSize() (int, int) {
	if a.space == SpaceReview || a.space == SpaceInventory {
		g := a.inspectGeom(a.width, a.geometry().bodyH)
		return max(g.inspectW-2, 10), max(g.inspectH-2, 1)
	}
	g := a.geometry()
	return max(g.detailW-2, 10), max(g.detailH-2, 1)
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

// summaryLines is one report row: the six table columns first, then the
// verdict and the provenance needed to check it. It never changes anything.
func (a *App) summaryLines(row *SummaryRow) []string {
	clean := term.CleanLine
	var out []string
	out = append(out, a.heading(clean(row.Title())))
	if a.data.SummaryErr != "" {
		out = append(out, a.theme.Paint(shared.TokenErr, "The last summary command did not finish; these rows may be incomplete."))
		out = append(out, a.theme.Faint(term.CleanBlock(a.data.SummaryErr)))
	}
	for _, warning := range a.data.SummaryWarnings {
		out = append(out, a.theme.Paint(shared.TokenWarn, clean(warning)))
	}

	out = append(out, a.section("Report columns"))
	out = append(out,
		a.field("Software", clean(row.Product)),
		a.field("Version", clean(row.Version)),
		a.field("CVEs", clean(row.CVEsText())),
		a.field("Unsupported", clean(valueOr(row.Unsupported, "unknown"))),
		a.field("EoL Date", clean(valueOr(row.EOL(), "unknown"))),
		a.field("Affected assets", fmt.Sprintf("%d", row.AssetCount())),
	)
	if len(row.Targets) == 0 {
		out = append(out, a.theme.Faint("No targets are recorded on this row."))
	}
	for _, target := range row.Targets {
		place := clean(target.Title())
		if target.AssetID != "" || target.ID != "" {
			place += "  " + clean(strings.TrimSpace(target.AssetID+"/"+target.ID))
		}
		out = append(out, "  "+place)
	}

	out = append(out, a.section("Verdict"))
	out = append(out,
		a.field("Finding", clean(row.Finding)),
		a.field("Latest", clean(row.Latest)),
		a.field("Outdated", clean(row.Outdated)),
		a.field("Action", clean(row.Action)),
		a.field("Assessment", clean(valueOr(row.AssessmentStatus, "unknown"))),
	)
	if row.Stale || row.AssessmentStatus == "stale" {
		out = append(out, a.theme.Paint(shared.TokenWarn, "The assessment is out of date; the row is marked stale."))
	}
	if row.NotSeen {
		out = append(out, a.theme.Paint(shared.TokenWarn, "A later complete scan did not see this component."))
	}
	if row.Changed {
		out = append(out, a.theme.Paint(shared.TokenWarn, "The verified identity changed after the assessment."))
	}
	if len(row.Reasons) > 0 {
		out = append(out, a.field("Reasons", clean(strings.Join(row.Reasons, ", "))))
	}

	cves := row.CVEs
	out = append(out, a.section("CVEs"))
	if cves.Error != "" {
		out = append(out, a.field("Error", clean(cves.Error)))
	}
	out = append(out,
		a.field("Status", clean(cves.Status)),
		a.field("Checked", clean(cves.CheckedAt)),
		a.field("CPE", clean(cves.CPE)),
		a.field("Fixed in", clean(cves.FixedVersion)),
	)
	if len(cves.KnownExploited) > 0 {
		out = append(out, a.field("Known exploited", clean(strings.Join(cves.KnownExploited, ", "))))
	}
	for _, cve := range cves.Top {
		line := clean(cve.ID)
		if cve.Severity != "" {
			line = a.theme.SeverityWord(cve.Severity, SeverityRank(cve.Severity)) + "  " + line
		}
		if cve.Name != "" {
			line += "  " + clean(cve.Name)
		}
		if cve.CVSS > 0 {
			line += fmt.Sprintf("  %.1f", cve.CVSS)
		}
		if cve.KnownExploited {
			line += "  known exploited"
		}
		if cve.PublicExploit {
			line += "  public exploit"
		}
		out = append(out, line)
	}

	out = append(out, a.section("Decision"))
	state := valueOr(row.Verification.State, "verified")
	out = append(out, a.field("State", a.theme.StateWord(state)))
	for _, decision := range row.Verification.Decisions {
		line := clean(decision.ComponentID)
		if decision.At != "" {
			line += "  " + clean(decision.At)
		}
		if decision.Note != "" {
			line += "  " + clean(decision.Note)
		}
		out = append(out, "  "+line)
	}

	if len(row.Conflicts) > 0 {
		out = append(out, a.section("Sources disagree"))
		for _, conflict := range row.Conflicts {
			out = append(out, a.theme.Paint(shared.TokenWarn, clean(conflict.Member)))
			for _, s := range conflict.Sightings {
				out = append(out, fmt.Sprintf("  %v  %s  %s  %s", s.Value, clean(s.Source), clean(s.Seen), clean(s.ObservationID)))
			}
		}
	}

	provenance := row.Provenance
	out = append(out, a.section("Provenance"))
	if len(provenance.Components) == 0 {
		out = append(out, a.theme.Faint("No component provenance is recorded."))
	} else {
		out = append(out, a.field("Components", clean(strings.Join(provenance.Components, ", "))))
	}
	for _, assessment := range provenance.Assessments {
		line := clean(assessment.ID)
		if assessment.ComponentID != "" {
			line += "  " + clean(assessment.ComponentID)
		}
		if assessment.Status != "" {
			line += "  " + clean(assessment.Status)
		}
		if assessment.AssessedAt != "" {
			line += "  " + clean(assessment.AssessedAt)
		}
		out = append(out, "  "+line)
	}
	for _, source := range provenance.Sources {
		line := clean(source.Type)
		if source.ScanID != "" {
			line += "/" + clean(source.ScanID)
		}
		if source.Seen != "" {
			line += "  " + clean(source.Seen)
		}
		out = append(out, "  "+line)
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
	out = append(out, a.theme.Faint("Actions use rpt-tui's key names; ctrl-p opens the command palette."), "")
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
