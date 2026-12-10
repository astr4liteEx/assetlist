package tui

import (
	"fmt"
	"sort"
	"strings"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// reviewColumns is the Review queue, in the order the redesign names: the
// identifying component first, then the groups of columns that are dropped
// on a narrow terminal.
var reviewColumns = []shared.Column{
	{Title: "COMPONENT", Width: 20, Min: 14, Priority: 0},
	{Title: "TYPE", Width: 8, Min: 4, Priority: 3, DropBelow: 120},
	{Title: "PRODUCT", Width: 14, Min: 6, Priority: 2},
	{Title: "TARGET / HOST", Width: 20, Min: 6, Priority: 1},
	{Title: "STATUS / REASON", Width: 22, Min: 16, Priority: 0},
	{Title: "COVERAGE", Width: 10, Min: 6, Priority: 2},
	{Title: "UPDATED", Width: 10, Min: 10, Priority: 1},
}

// reviewGroupOrder is the fixed order of the queue's groups.
var reviewGroupOrder = []string{"unverified", "conflict", "stale", "not seen", "rejected/other"}

// reviewRow is one component in the queue, with the fields the table shows.
type reviewRow struct {
	component *Component
	category  string
	group     string
	typ       string
	product   string
	target    string
	status    string
	coverage  string
	updated   string
	seen      string
	site      string
	severity  string
	rank      int
	hasCVE    bool
	search    string
}

// reviewCounts is the coverage the header carries.
type reviewCounts struct {
	todo      int
	conflicts int
	seenAgain int
	sources   int
}

func (a *App) reviewCounts() reviewCounts {
	var counts reviewCounts
	for _, c := range a.data.Components {
		if !c.Review.Todo {
			continue
		}
		counts.todo++
		if len(c.Review.Conflicts) > 0 {
			counts.conflicts++
		}
		for _, reason := range c.Review.Reasons {
			if strings.Contains(strings.ToLower(reason), "seen again") {
				counts.seenAgain++
				break
			}
		}
		counts.sources += len(a.data.ObservationsFor(c.ID))
	}
	return counts
}

// reviewRows builds the queue from the command's derived review state. It
// filters and sorts in the interface only; no command or record changes.
func (a *App) reviewRows() []reviewRow {
	var rows []reviewRow
	for _, c := range a.data.Components {
		if !c.Review.Todo {
			continue
		}
		row := a.reviewRowFor(c)
		if !matchReview(row, a.review.filter, a.review.search) {
			continue
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		gi, gj := groupRank(rows[i].category), groupRank(rows[j].category)
		if gi != gj {
			return gi < gj
		}
		return a.lessReview(rows[i], rows[j])
	})
	for i := range rows {
		rows[i].group = rows[i].category
	}
	return rows
}

func groupRank(category string) int {
	for i, name := range reviewGroupOrder {
		if name == category {
			return i
		}
	}
	return len(reviewGroupOrder)
}

func (a *App) reviewRowFor(c *Component) reviewRow {
	category, label := reviewCategory(c)
	severity, rank := a.data.WorstSeverity(c.ID)
	observations := a.data.ObservationsFor(c.ID)
	lastSeen := ""
	if len(observations) > 0 {
		lastSeen = observations[0].Seen
	}
	coverage := "no sightings"
	if len(observations) == 1 {
		coverage = "1 sighting"
	} else if len(observations) > 1 {
		coverage = fmt.Sprintf("%d sightings", len(observations))
	}
	if c.Review.NotSeen {
		coverage = "not seen by last scan"
	}

	status := strings.Join(c.Review.Reasons, ", ")
	status = strings.ReplaceAll(status, " and seen again", "; seen again")
	if status == "" {
		status = c.State()
	} else if !strings.Contains(status, c.State()) {
		status = c.State() + ": " + status
	}
	if severity != "" {
		status = severity + " · " + status
	}

	updated := lastSeen
	if c.Verification != nil && c.Verification.At > updated {
		updated = c.Verification.At
	}
	if c.Review.Assessment != nil && c.Review.Assessment.AssessedAt > updated {
		updated = c.Review.Assessment.AssessedAt
	}
	updated = shortDate(updated)

	row := reviewRow{
		component: c,
		category:  category,
		group:     label,
		typ:       c.Type,
		product:   c.Title(),
		target:    a.data.ComponentPlace(c),
		status:    status,
		coverage:  coverage,
		updated:   updated,
		seen:      shortDate(lastSeen),
		site:      a.assetSite(c.AssetID),
		severity:  severity,
		rank:      rank,
		hasCVE:    observationsHaveCVE(observations),
	}
	row.search = strings.Join([]string{
		c.ID, c.Title(), c.Type, row.target, row.status, row.coverage,
		row.updated, row.seen, row.site, observationSources(observations),
	}, " ")
	return row
}

func observationsHaveCVE(observations []*Observation) bool {
	for _, o := range observations {
		if o.Claim != nil && len(o.Claim.CVE) > 0 {
			return true
		}
	}
	return false
}

// reviewCategory chooses the group a component belongs to. The order is the
// design's: unverified first, then conflict, stale, not seen, and the rest.
func reviewCategory(c *Component) (string, string) {
	reasons := strings.ToLower(strings.Join(c.Review.Reasons, " "))
	switch {
	case c.State() == "unverified" || strings.Contains(reasons, "unverified"):
		return "unverified", "unverified"
	case len(c.Review.Conflicts) > 0 || strings.Contains(reasons, "conflict"):
		return "conflict", "conflict"
	case (c.Review.Assessment != nil && c.Review.Assessment.Stale) || strings.Contains(reasons, "stale"):
		return "stale", "stale"
	case c.Review.NotSeen || strings.Contains(reasons, "not seen"):
		return "not seen", "not seen"
	default:
		return "rejected/other", "rejected/other"
	}
}

func (a *App) assetSite(id string) string {
	if asset := a.data.Asset(id); asset != nil {
		return asset.Site
	}
	return ""
}

func observationSources(observations []*Observation) string {
	var out []string
	for _, o := range observations {
		if o.Source == nil {
			continue
		}
		source := o.Source.Type
		if o.Source.ScanID != "" {
			source += "/" + o.Source.ScanID
		}
		out = append(out, source)
	}
	return strings.Join(out, " ")
}

func shortDate(value string) string {
	value = term.CleanLine(value)
	if len(value) >= 10 && value[4] == '-' && value[7] == '-' {
		return value[:10]
	}
	return value
}

func (a *App) lessReview(x, y reviewRow) bool {
	field := a.review.sortField
	asc := a.review.sortAsc
	cmp := func(aValue, bValue string) int {
		return strings.Compare(strings.ToLower(aValue), strings.ToLower(bValue))
	}
	var result int
	switch field {
	case "updated":
		result = strings.Compare(x.updated, y.updated)
	case "component":
		result = cmp(x.component.ID, y.component.ID)
	case "type":
		result = cmp(x.typ, y.typ)
	case "product":
		result = cmp(x.product, y.product)
	case "target":
		result = cmp(x.target, y.target)
	case "reason":
		result = cmp(x.status, y.status)
	case "coverage":
		result = cmp(x.coverage, y.coverage)
	default: // severity: critical first
		result = compareRank(x.rank, y.rank)
		if result == 0 {
			result = strings.Compare(x.updated, y.updated)
		}
	}
	if result == 0 {
		return x.component.ID < y.component.ID
	}
	if asc {
		return result < 0
	}
	return result > 0
}

func compareRank(a, b int) int {
	switch {
	case a < 0 && b >= 0:
		return 1
	case a >= 0 && b < 0:
		return -1
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// buildReview pushes the current queue into the table. A selected row hidden
// by the filter stays selected and is reported in the header; only a record
// that left the review queue altogether leaves the selection.
func (a *App) buildReview() {
	valid := map[string]bool{}
	for _, c := range a.data.Components {
		if c.Review.Todo {
			valid[c.ID] = true
		}
	}
	a.review.table.PruneSelection(valid)
	rows := a.reviewRows()
	items := make([]shared.TableRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, shared.TableRow{
			ID:           row.component.ID,
			Cells:        []string{row.component.ID, row.typ, row.product, row.target, row.status, row.coverage, row.updated},
			Group:        row.group,
			Severity:     row.severity,
			SeverityRank: row.rank,
			Data:         row.component,
		})
	}
	a.review.table.SetRows(items)
	a.review.table.SetSort(reviewSortColumn(a.review.sortField), a.review.sortAsc)
	a.review.table.SetDim(a.loading)
}

func reviewSortColumn(field string) int {
	switch field {
	case "component":
		return 0
	case "type":
		return 1
	case "product":
		return 2
	case "target":
		return 3
	case "reason":
		return 4
	case "coverage":
		return 5
	case "updated":
		return 6
	default:
		return -1
	}
}

// reviewTargets returns the selected components, or the cursor's one.
func (a *App) reviewTargets() []target {
	ids := a.review.table.SelectedIDs()
	if len(ids) == 0 {
		if _, row, ok := a.review.table.Selected(); ok {
			if c, _ := row.Data.(*Component); c != nil {
				ids = []string{c.ID}
			}
		}
	}
	var out []target
	for _, id := range ids {
		if c := a.data.Component(id); c != nil {
			out = append(out, target{ID: c.ID, Rev: c.Rev})
		}
	}
	return out
}

// reviewAtCursor is the component the inspector should show.
func (a *App) reviewAtCursor() *Component {
	if _, row, ok := a.review.table.Selected(); ok {
		component, _ := row.Data.(*Component)
		return component
	}
	return nil
}

// matchReview applies the field filter and the quick search. Tokens are
// case-insensitive and joined with AND; a bare word matches any column.
func matchReview(row reviewRow, filter, search string) bool {
	if search != "" && !containsFold(row.search, search) {
		return false
	}
	for _, token := range strings.Fields(filter) {
		if !matchReviewToken(row, token) {
			return false
		}
	}
	return true
}

func matchReviewToken(row reviewRow, token string) bool {
	key, value, hasValue := strings.Cut(token, ":")
	key = strings.ToLower(key)
	value = strings.ToLower(strings.TrimSpace(value))
	if !hasValue {
		return containsFold(row.search, token)
	}
	field := func(text string) bool { return containsFold(text, value) }
	switch key {
	case "state":
		return field(row.component.State())
	case "type":
		return field(row.typ)
	case "severity":
		return field(row.severity)
	case "reason", "status":
		return field(row.status)
	case "target", "host":
		return field(row.target)
	case "site":
		return field(row.site)
	case "product", "software":
		return field(row.product)
	case "coverage":
		return field(row.coverage)
	case "component", "id":
		return field(row.component.ID)
	case "seen":
		return compareDate(row.seen, value)
	case "updated":
		return compareDate(row.updated, value)
	case "has":
		switch value {
		case "conflict", "conflicts":
			return len(row.component.Review.Conflicts) > 0
		case "cve":
			return row.hasCVE
		case "sighting", "sightings":
			return !strings.HasPrefix(row.coverage, "no ") && !strings.HasPrefix(row.coverage, "not ")
		}
	case "is":
		switch value {
		case "stale":
			return (row.component.Review.Assessment != nil && row.component.Review.Assessment.Stale) || row.category == "stale"
		case "not-seen", "notseen":
			return row.component.Review.NotSeen || row.category == "not seen"
		case "unverified":
			return row.component.State() == "unverified"
		case "rejected":
			return row.component.State() == "rejected"
		case "conflict":
			return len(row.component.Review.Conflicts) > 0
		}
	}
	return containsFold(row.search, token)
}

func containsFold(text, value string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(value))
}

func compareDate(got, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return true
	}
	op := ""
	for _, prefix := range []string{"<=", ">=", "<", ">", "="} {
		if strings.HasPrefix(want, prefix) {
			op, want = prefix, strings.TrimSpace(want[len(prefix):])
			break
		}
	}
	if want == "" {
		return true
	}
	cmp := strings.Compare(shortDate(got), shortDate(want))
	switch op {
	case "<":
		return cmp < 0
	case "<=":
		return cmp <= 0
	case ">":
		return cmp > 0
	case ">=":
		return cmp >= 0
	case "=":
		return cmp == 0
	}
	return containsFold(got, want)
}

// reviewSortFields is the sort picker's order.
var reviewSortFields = []string{"severity", "updated", "component", "type", "product", "target", "reason", "coverage"}

func sortFieldIndex(field string) int {
	for i, name := range reviewSortFields {
		if name == field {
			return i
		}
	}
	return 0
}

// reviewIdentity is one line of a confirmation: the exact thing the command
// will decide.
func (a *App) reviewIdentity(t target) string {
	c := a.data.Component(t.ID)
	if c == nil {
		return t.ID
	}
	line := c.ID + "  " + c.Title()
	if place := a.data.ComponentPlace(c); place != "" {
		line += "  " + place
	}
	return line
}

// reviewConfirmation lists the identities a bulk command will change.
func (a *App) reviewConfirmation(verb string, targets []target) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("%s %d components?", verb, len(targets)))
	for i, t := range targets {
		if i == 6 {
			lines = append(lines, fmt.Sprintf("… and %d more", len(targets)-6))
			break
		}
		lines = append(lines, "  "+a.reviewIdentity(t))
	}
	if verb == "Verify" {
		lines = append(lines, "A note saying how they were checked is asked for next.")
	} else {
		lines = append(lines, "They stay in the file, so a later scan cannot present them as new.")
	}
	return strings.Join(lines, "\n")
}

// reviewInspectorSections builds the on-demand inspector: decision first,
// then evidence, conflicts, assessment and related records. It records the
// line of each section for the [ and ] keys.
func (a *App) reviewInspectorLines(c *Component) []string {
	var out []string
	a.inspectAt = nil
	add := func(lines ...string) {
		for _, line := range lines {
			out = append(out, strings.Split(line, "\n")...)
		}
	}
	section := func(name string) {
		a.inspectAt = append(a.inspectAt, len(out))
		add("", a.theme.Bold(name), a.theme.Faint(strings.Repeat("─", min(a.detailWidth(), term.CellWidth(name)+12))))
	}

	add(a.heading(c.Title()))
	add(a.field("ID", c.ID), a.field("Type", c.Type), a.field("Place", a.data.ComponentPlace(c)))
	if c.Notes != "" {
		add(a.field("Notes", c.Notes))
	}

	section("Decision")
	add(a.field("State", a.theme.StateWord(c.State())))
	if v := c.Verification; v != nil {
		add(a.field("At", v.At), a.field("Note", v.Note))
		if v.Identity != nil {
			for _, f := range v.Identity.Fields() {
				add(a.field("verified "+f.Name, f.Value))
			}
		}
	}
	if len(c.Review.Reasons) > 0 {
		add(a.field("Reasons", strings.Join(c.Review.Reasons, ", ")))
	}

	section(fmt.Sprintf("Evidence (%d)", len(a.data.ObservationsFor(c.ID))))
	observations := a.data.ObservationsFor(c.ID)
	if len(observations) == 0 {
		add(a.theme.Faint("No sightings are stored for this component."))
	}
	for i, o := range observations {
		if i > 0 {
			add("")
		}
		add(a.observationLines(o)...)
	}

	if len(c.Review.Conflicts) > 0 {
		section("Conflicts")
		for _, conflict := range c.Review.Conflicts {
			add(a.theme.Paint(shared.TokenWarn, term.CleanLine(conflict.Member)))
			for _, s := range conflict.Sightings {
				add(fmt.Sprintf("  %v  %s  %s  %s", s.Value, term.CleanLine(s.Source), term.CleanLine(s.Seen), term.CleanLine(s.ObservationID)))
			}
		}
	}

	if assessment := c.Review.Assessment; assessment != nil {
		section("Assessment")
		add(a.field("Action", assessment.Action), a.field("Outdated", assessment.Outdated), a.field("Unsupported", assessment.Unsupported), a.field("Latest", assessment.Latest), a.field("Assessed", assessment.AssessedAt), a.field("Expires", assessment.ExpiresAt))
		if assessment.Stale {
			add(a.theme.Paint(shared.TokenWarn, "The assessment is stale; it no longer decides this row."))
		}
		if len(assessment.Reasons) > 0 {
			add(a.field("Reasons", strings.Join(assessment.Reasons, ", ")))
		}
		if len(assessment.Claims) > 0 {
			add(a.field("Claims", strings.Join(assessment.Claims, ", ")))
		}
	}

	section("Provenance")
	if len(observations) == 0 {
		add(a.theme.Faint("No sighting proves this record; nothing is claimed about absence."))
	}
	type sourceCount struct {
		name    string
		count   int
		first   string
		last    string
		scanIDs map[string]bool
	}
	bySource := map[string]*sourceCount{}
	var order []string
	for _, o := range observations {
		name := "unknown"
		if o.Source != nil && o.Source.Type != "" {
			name = o.Source.Type
		}
		entry := bySource[name]
		if entry == nil {
			entry = &sourceCount{name: name, scanIDs: map[string]bool{}}
			bySource[name] = entry
			order = append(order, name)
		}
		entry.count++
		if entry.first == "" || o.Seen < entry.first {
			entry.first = o.Seen
		}
		if o.Seen > entry.last {
			entry.last = o.Seen
		}
		if o.Source != nil && o.Source.ScanID != "" {
			entry.scanIDs[o.Source.ScanID] = true
		}
	}
	for _, name := range order {
		entry := bySource[name]
		line := fmt.Sprintf("%s  %s", name, coverageWord(entry.count))
		if entry.first != "" {
			line += "  " + shortDate(entry.first)
			if entry.last != entry.first {
				line += "–" + shortDate(entry.last)
			}
		}
		if len(entry.scanIDs) > 0 {
			var scans []string
			for id := range entry.scanIDs {
				scans = append(scans, id)
			}
			sortStrings(scans)
			line += "  " + strings.Join(scans, ", ")
		}
		add(line)
	}
	if assessment := c.Review.Assessment; assessment != nil {
		line := "assessment " + assessment.ID
		if assessment.AssessedAt != "" {
			line += "  " + shortDate(assessment.AssessedAt)
		}
		if assessment.Stale {
			line += "  stale"
		}
		add(line)
	}

	section("Related records")
	if asset := a.data.Asset(c.AssetID); asset != nil {
		add(a.field("Asset", asset.ID+"  "+asset.Title()))
	}
	if service := a.data.Service(c.ServiceID); service != nil {
		add(a.field("Service", service.ID+"  "+service.Title()))
	}
	for _, o := range observations {
		if o.Source != nil {
			source := o.Source.Type
			if o.Source.ScanID != "" {
				source += "/" + o.Source.ScanID
			}
			add(a.field("Source", source+"  "+o.ID))
		}
	}
	if c.AssetID == "" && c.ServiceID == "" && len(observations) == 0 {
		add(a.theme.Faint("No related records are stored."))
	}

	section("Identity · current values")
	for _, f := range c.Identity.Fields() {
		add(a.field(f.Name, f.Value))
	}
	if len(c.Overrides) > 0 {
		var names []string
		for name := range c.Overrides {
			names = append(names, name)
		}
		sortStrings(names)
		add(a.field("Overrides", strings.Join(names, ", ")))
	}
	return out
}

func (a *App) jumpInspectorSection(delta int) {
	if len(a.inspectAt) == 0 {
		return
	}
	a.inspectSect = min(max(a.inspectSect+delta, 0), len(a.inspectAt)-1)
	a.detailScroll = max(a.inspectAt[a.inspectSect]-1, 0)
}
