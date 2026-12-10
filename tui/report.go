package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// reportColumns is the report table, in the order the redesign names. The
// identifying columns have priority 0; the support columns drop before them on
// a narrow terminal.
var reportColumns = []shared.Column{
	{Title: "SOFTWARE", Width: 26, Min: 12, Priority: 0},
	{Title: "VERSION", Width: 12, Min: 7, Priority: 1},
	{Title: "CVES", Width: 18, Min: 6, Priority: 2},
	{Title: "UNSUPPORTED", Width: 12, Min: 11, Priority: 3},
	{Title: "EOL DATE", Width: 12, Min: 10, Priority: 3},
	{Title: "AFFECTED ASSETS", Width: 15, Min: 15, Priority: 2},
}

// reportState is the Report table's own sort, filter, group and summary scope.
// The table holds the cursor. The other fields survive a refresh and a space
// switch, and never change a record.
type reportState struct {
	table      *shared.Table
	filter     string
	search     string
	sortField  string
	sortAsc    bool
	groupField string

	includeUnverified bool
	allowIncomplete   bool
	includeNotSeen    bool
}

func newReportState() *reportState {
	return &reportState{
		table:     shared.NewTable(reportColumns),
		sortField: "finding",
		sortAsc:   true,
	}
}

// SummaryOptions are the explicit preview flags of `assetlist summary`. They
// are off by default, so the Report table stays verified-only until a person
// turns an option on in the action menu.
type SummaryOptions struct {
	IncludeUnverified bool
	AllowIncomplete   bool
	IncludeNotSeen    bool
}

// Args is the read command and the explicit flags it carries.
func (o SummaryOptions) Args() []string {
	args := []string{"summary"}
	if o.IncludeUnverified {
		args = append(args, "--include-unverified")
	}
	if o.AllowIncomplete {
		args = append(args, "--allow-incomplete")
	}
	if o.IncludeNotSeen {
		args = append(args, "--include-not-seen")
	}
	return args
}

// Text names the active preview scope for the header.
func (o SummaryOptions) Text() string {
	var parts []string
	if o.IncludeUnverified {
		parts = append(parts, "include unverified")
	}
	if o.AllowIncomplete {
		parts = append(parts, "incomplete allowed")
	}
	if o.IncludeNotSeen {
		parts = append(parts, "not seen included")
	}
	if len(parts) == 0 {
		return "verified only"
	}
	return strings.Join(parts, " · ")
}

func (a *App) reportOptions() SummaryOptions {
	if a.report == nil {
		return SummaryOptions{}
	}
	return SummaryOptions{
		IncludeUnverified: a.report.includeUnverified,
		AllowIncomplete:   a.report.allowIncomplete,
		IncludeNotSeen:    a.report.includeNotSeen,
	}
}

// reportCounts is the coverage the header carries.
type reportCounts struct {
	rows       int
	conflicts  int
	stale      int
	incomplete int
	unknown    int
	notSeen    int
}

func (a *App) reportCounts() reportCounts {
	var counts reportCounts
	for _, row := range a.data.Summaries {
		counts.rows++
		if len(row.Conflicts) > 0 {
			counts.conflicts++
		}
		if reportStale(row) {
			counts.stale++
		}
		if row.AssessmentStatus == "missing" {
			counts.incomplete++
		}
		if reportUnknown(row) {
			counts.unknown++
		}
		if row.NotSeen {
			counts.notSeen++
		}
	}
	return counts
}

func reportStale(row *SummaryRow) bool {
	if row == nil {
		return false
	}
	if row.Stale || row.AssessmentStatus == "stale" {
		return true
	}
	for _, assessment := range row.Provenance.Assessments {
		if assessment.Stale || assessment.Status == "stale" {
			return true
		}
	}
	return false
}

func reportUnknown(row *SummaryRow) bool {
	if row == nil {
		return false
	}
	unsupported := strings.TrimSpace(row.Unsupported)
	eol := strings.TrimSpace(row.EOL())
	return unsupported == "" || strings.EqualFold(unsupported, "unknown") ||
		eol == "" || strings.EqualFold(eol, "unknown")
}

// reportMarkers is the leading badge in the Software cell. The table stays
// six columns; the markers carry the state that has no column of its own.
func reportMarkers(row *SummaryRow) string {
	var markers strings.Builder
	if len(row.Conflicts) > 0 {
		markers.WriteString("!")
	}
	if reportStale(row) {
		markers.WriteString("~")
	}
	if row.AssessmentStatus == "missing" || reportUnknown(row) {
		markers.WriteString("?")
	}
	if row.NotSeen {
		markers.WriteString("∅")
	}
	if markers.Len() == 0 {
		return ""
	}
	return markers.String() + " "
}

// reportRow is one summary row with the fields the table, filter and sort use.
type reportRow struct {
	summary     *SummaryRow
	software    string
	version     string
	cves        string
	unsupported string
	eol         string
	assets      string
	finding     string
	severity    string
	rank        int
	assessment  string
	markers     string
	group       string

	conflict   bool
	stale      bool
	incomplete bool
	unknown    bool
	notSeen    bool
	hasCVE     bool
	search     string
}

func (a *App) reportRowFor(row *SummaryRow) reportRow {
	product := strings.TrimSpace(row.Product)
	if product == "" {
		product = "unknown"
	}
	version := strings.TrimSpace(row.Version)
	if version == "" {
		version = "—"
	}
	unsupported := strings.TrimSpace(row.Unsupported)
	if unsupported == "" {
		unsupported = "unknown"
	}
	eol := strings.TrimSpace(row.EOL())
	if eol == "" {
		eol = "unknown"
	}
	severity, rank := "", -1
	if row.CVEs.WorstSeverity != "" {
		severity = strings.ToLower(row.CVEs.WorstSeverity)
		rank = SeverityRank(severity)
	}
	assessment := strings.TrimSpace(row.AssessmentStatus)
	if assessment == "" {
		assessment = "unknown"
	}
	r := reportRow{
		summary:     row,
		software:    product,
		version:     version,
		cves:        reportCVEsText(row.CVEs),
		unsupported: unsupported,
		eol:         eol,
		assets:      fmt.Sprint(len(row.Targets)),
		finding:     strings.TrimSpace(row.Finding),
		severity:    severity,
		rank:        rank,
		assessment:  assessment,
		markers:     reportMarkers(row),
		conflict:    len(row.Conflicts) > 0,
		stale:       reportStale(row),
		incomplete:  row.AssessmentStatus == "missing",
		unknown:     reportUnknown(row),
		notSeen:     row.NotSeen,
		hasCVE:      row.CVEs.Total > 0 || len(row.CVEs.Top) > 0,
	}
	r.search = reportSearch(row)
	return r
}

// reportCVEsText is the compact CVEs column. Full CVE records stay in the
// inspector.
func reportCVEsText(c SummaryCVEs) string {
	switch {
	case c.Total > 0:
		text := fmt.Sprint(c.Total)
		if c.WorstSeverity != "" {
			text += " · " + strings.ToLower(c.WorstSeverity)
		}
		if c.Undetermined > 0 {
			text += fmt.Sprintf(" · %d undetermined", c.Undetermined)
		}
		return text
	case c.Error != "":
		lower := strings.ToLower(c.Error)
		if strings.Contains(lower, "not assessed") || strings.Contains(lower, "not checked") {
			return "not assessed"
		}
		return "unknown"
	default:
		return "none"
	}
}

func reportSearch(row *SummaryRow) string {
	parts := []string{
		row.ID, row.Finding, row.Product, row.Version, row.Unsupported,
		row.EOL(), row.Latest, row.Outdated, row.Action, row.AssessmentStatus,
		reportCVEsText(row.CVEs), row.CVEs.Status, row.CVEs.Error, row.CVEs.FixedVersion,
	}
	for _, cve := range row.CVEs.Top {
		parts = append(parts, cve.ID, cve.Name, cve.Severity)
	}
	for _, target := range row.Targets {
		parts = append(parts, target.AssetID, target.ID, target.Hostname, target.Title())
		parts = append(parts, target.IPs...)
	}
	parts = append(parts, row.Provenance.Components...)
	for _, assessment := range row.Provenance.Assessments {
		parts = append(parts, assessment.ID, assessment.ComponentID, assessment.Status, assessment.AssessedAt)
	}
	for _, source := range row.Provenance.Sources {
		parts = append(parts, source.Type, source.ScanID, source.Seen)
	}
	parts = append(parts, row.Reasons...)
	for _, conflict := range row.Conflicts {
		parts = append(parts, conflict.Member)
		for _, sighting := range conflict.Sightings {
			parts = append(parts, fmt.Sprint(sighting.Value), sighting.Source, sighting.Seen)
		}
	}
	return strings.Join(parts, " ")
}

// reportRows builds the table from the command's rows. Sorting, grouping,
// filtering and search run in the interface; no command or record changes.
func (a *App) reportRows() []reportRow {
	rows := make([]reportRow, 0, len(a.data.Summaries))
	for _, row := range a.data.Summaries {
		r := a.reportRowFor(row)
		if !matchReportRow(r, a.report.filter, a.report.search) {
			continue
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		gi, gj := a.reportGroupKey(rows[i]), a.reportGroupKey(rows[j])
		if gi != gj {
			return gi < gj
		}
		return a.lessReportRow(rows[i], rows[j])
	})
	for i := range rows {
		rows[i].group = a.reportGroup(rows[i])
	}
	return rows
}

func (a *App) lessReportRow(x, y reportRow) bool {
	cmp := func(aValue, bValue string) int {
		return strings.Compare(strings.ToLower(aValue), strings.ToLower(bValue))
	}
	var result int
	switch a.report.sortField {
	case "software":
		result = cmp(x.software, y.software)
	case "version":
		result = cmp(x.version, y.version)
	case "cves":
		result = compareInt(x.summary.CVEs.Total, y.summary.CVEs.Total)
		if result == 0 {
			result = compareRank(x.rank, y.rank)
		}
	case "unsupported":
		result = cmp(x.unsupported, y.unsupported)
	case "eol":
		result = strings.Compare(x.eol, y.eol)
	case "assets":
		result = compareInt(len(x.summary.Targets), len(y.summary.Targets))
	case "assessment":
		result = compareInt(reportAssessmentRank(x.assessment), reportAssessmentRank(y.assessment))
	case "severity":
		result = compareRank(x.rank, y.rank)
	case "finding":
		result = compareInt(reportFindingRank(x.finding), reportFindingRank(y.finding))
		if result == 0 {
			result = cmp(x.software, y.software)
		}
		if result == 0 {
			result = cmp(x.version, y.version)
		}
	default:
		result = cmp(x.software, y.software)
	}
	if result == 0 {
		return x.summary.ID < y.summary.ID
	}
	if a.report.sortAsc {
		return result < 0
	}
	return result > 0
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func reportFindingRank(finding string) int {
	for i, name := range []string{"network-device", "operating-system", "hardware", "software"} {
		if strings.EqualFold(finding, name) {
			return i
		}
	}
	return len([]string{"network-device", "operating-system", "hardware", "software"})
}

func reportAssessmentRank(status string) int {
	switch strings.ToLower(status) {
	case "missing":
		return 0
	case "stale":
		return 1
	case "current":
		return 2
	default:
		return 3
	}
}

// reportGroup names the row's group for the current group field.
func (a *App) reportGroup(row reportRow) string {
	if a.report.groupField == "" {
		return ""
	}
	value := ""
	switch a.report.groupField {
	case "finding":
		value = row.finding
	case "severity":
		value = row.severity
	case "unsupported":
		value = row.unsupported
	case "assessment":
		value = row.assessment
	case "coverage":
		if row.notSeen {
			value = "not seen"
		} else {
			value = "seen"
		}
	case "eol":
		value = reportEOLGroup(row.eol)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		value = "unknown"
	}
	return a.report.groupField + " · " + value
}

func reportEOLGroup(eol string) string {
	eol = strings.TrimSpace(eol)
	if len(eol) >= 4 && eol[0] >= '0' && eol[0] <= '9' {
		return eol[:4]
	}
	return "unknown"
}

// reportGroupKey orders groups before the row's sort key. Finding, severity
// and assessment use their documented orders instead of the alphabet.
func (a *App) reportGroupKey(row reportRow) string {
	if a.report.groupField == "" {
		return ""
	}
	group := a.reportGroup(row)
	switch a.report.groupField {
	case "finding":
		return fmt.Sprintf("0%02d %s", reportFindingRank(row.finding), group)
	case "severity":
		return fmt.Sprintf("0%02d %s", max(row.rank, 99), group)
	case "assessment":
		return fmt.Sprintf("0%02d %s", reportAssessmentRank(row.assessment), group)
	case "coverage":
		if row.notSeen {
			return "00 " + group
		}
		return "01 " + group
	}
	return group
}

// buildReport pushes the current rows into the table.
func (a *App) buildReport() {
	if a.report == nil {
		return
	}
	rows := a.reportRows()
	items := make([]shared.TableRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, shared.TableRow{
			ID:           row.summary.ID,
			Cells:        []string{row.markers + row.software, row.version, row.cves, row.unsupported, row.eol, row.assets},
			Group:        row.group,
			Severity:     row.severity,
			SeverityRank: row.rank,
			Data:         row.summary,
		})
	}
	a.report.table.SetRows(items)
	a.report.table.SetSort(reportSortColumn(a.report.sortField), a.report.sortAsc)
	a.report.table.SetDim(a.loading)
}

func reportSortColumn(field string) int {
	switch field {
	case "software":
		return 0
	case "version":
		return 1
	case "cves":
		return 2
	case "unsupported":
		return 3
	case "eol":
		return 4
	case "assets":
		return 5
	}
	return -1
}

func (a *App) reportSortFieldForColumn(column int) string {
	fields := []string{"software", "version", "cves", "unsupported", "eol", "assets"}
	if column >= 0 && column < len(fields) {
		return fields[column]
	}
	return "software"
}

var reportSortFields = []string{"finding", "software", "version", "cves", "unsupported", "eol", "assets", "assessment"}

func (a *App) reportGroupFields() []string {
	return []string{"none", "finding", "severity", "unsupported", "assessment", "coverage", "eol"}
}

// reportAtCursor is the summary row the inspector should show.
func (a *App) reportAtCursor() *SummaryRow {
	if _, row, ok := a.report.table.Selected(); ok {
		summary, _ := row.Data.(*SummaryRow)
		return summary
	}
	return nil
}

// matchReportRow applies the field filter and the quick search. Tokens are
// case-insensitive and joined with AND; a bare word matches any column.
func matchReportRow(row reportRow, filter, search string) bool {
	if search != "" && !containsFold(row.search, search) {
		return false
	}
	for _, token := range strings.Fields(filter) {
		if !matchReportToken(row, token) {
			return false
		}
	}
	return true
}

func matchReportToken(row reportRow, token string) bool {
	key, value, hasValue := strings.Cut(token, ":")
	key = strings.ToLower(key)
	value = strings.ToLower(strings.TrimSpace(value))
	if !hasValue {
		return containsFold(row.search, token)
	}
	field := func(text string) bool { return containsFold(text, value) }
	switch key {
	case "software", "product":
		return field(row.software)
	case "version":
		return field(row.version)
	case "finding", "type":
		return field(row.finding)
	case "cve", "cves":
		if _, err := strconv.Atoi(value); err == nil {
			return row.cves == value || strings.HasPrefix(row.cves, value+" · ")
		}
		return field(row.cves) || field(reportCVEIDs(row.summary))
	case "severity":
		return field(row.severity)
	case "unsupported", "support":
		return field(row.unsupported)
	case "eol", "date":
		return field(row.eol)
	case "asset", "host", "target":
		return field(targetText(row.summary))
	case "status", "assessment":
		return field(row.assessment)
	case "component", "id":
		return field(row.summary.ID) || field(strings.Join(row.summary.Provenance.Components, " "))
	case "coverage":
		if row.notSeen {
			return field("not seen")
		}
		return field("seen")
	case "has":
		switch value {
		case "conflict", "conflicts":
			return row.conflict
		case "cve", "cves":
			return row.hasCVE
		case "target", "targets", "asset", "assets":
			return len(row.summary.Targets) > 0
		case "assessment", "assessments":
			return len(row.summary.Provenance.Assessments) > 0
		}
	case "is":
		switch value {
		case "stale":
			return row.stale
		case "incomplete", "missing":
			return row.incomplete
		case "unknown":
			return row.unknown
		case "not-seen", "notseen":
			return row.notSeen
		case "conflict":
			return row.conflict
		case "verified":
			return row.summary.Verified && row.summary.Verification.State != "unverified"
		case "unverified":
			return row.summary.Verification.State == "unverified" || !row.summary.Verified
		}
	}
	return containsFold(row.search, token)
}

func reportCVEIDs(row *SummaryRow) string {
	var parts []string
	for _, cve := range row.CVEs.Top {
		parts = append(parts, cve.ID, cve.Name)
	}
	parts = append(parts, row.CVEs.KnownExploited...)
	return strings.Join(parts, " ")
}

func targetText(row *SummaryRow) string {
	var parts []string
	for _, target := range row.Targets {
		parts = append(parts, target.AssetID, target.ID, target.Hostname, target.Title())
		parts = append(parts, target.IPs...)
	}
	return strings.Join(parts, " ")
}

// reportStatusLines is the inline strip above the table: a refused summary or
// its warnings stay visible while the decoded rows remain usable.
func (a *App) reportStatusLines(width int) []string {
	var out []string
	add := func(token shared.Token, text string) {
		if len(out) >= 3 {
			return
		}
		for _, line := range lines(term.Wrap(term.CleanLine(text), max(width-2, 10))) {
			if len(out) >= 3 {
				break
			}
			out = append(out, a.theme.Paint(token, line))
		}
	}
	if a.data.SummaryErr != "" {
		add(shared.TokenErr, "summary: "+a.data.SummaryErr)
	}
	for _, warning := range a.data.SummaryWarnings {
		if len(out) >= 3 {
			break
		}
		add(shared.TokenWarn, warning)
	}
	return out
}

// reportInspectorLines builds the on-demand provenance inspector. It records
// the line of each section for the [ and ] keys.
func (a *App) reportInspectorLines(row *SummaryRow) []string {
	b := a.newInspectorSectioner()
	clean := term.CleanLine
	b.add(a.heading(clean(row.Title())))
	b.add(a.field("ID", row.ID), a.field("Finding", clean(row.Finding)))

	b.section("Summary")
	b.add(
		a.field("Software", clean(valueOr(row.Product, "unknown"))),
		a.field("Version", clean(valueOr(row.Version, "—"))),
		a.field("CVEs", clean(reportCVEsText(row.CVEs))),
		a.field("Unsupported", clean(valueOr(row.Unsupported, "unknown"))),
		a.field("EoL Date", clean(valueOr(row.EOL(), "unknown"))),
		a.field("Affected assets", fmt.Sprint(len(row.Targets))),
	)
	if reportStale(row) {
		b.add(a.theme.Paint(shared.TokenWarn, "The assessment is out of date; this row is marked stale."))
	}
	if row.AssessmentStatus == "missing" {
		b.add(a.theme.Paint(shared.TokenWarn, "No current assessment is recorded; this row is marked incomplete."))
	}
	if row.NotSeen {
		b.add(a.theme.Paint(shared.TokenWarn, "A later complete scan did not see this component."))
	}
	if row.Changed {
		b.add(a.theme.Paint(shared.TokenWarn, "The verified identity changed after the assessment."))
	}

	b.section("Verification")
	state := valueOr(row.Verification.State, "verified")
	b.add(a.field("State", a.theme.StateWord(state)))
	for _, decision := range row.Verification.Decisions {
		line := clean(decision.ComponentID)
		if decision.At != "" {
			line += "  " + clean(decision.At)
		}
		if decision.Note != "" {
			line += "  " + clean(decision.Note)
		}
		b.add("  " + line)
	}
	if len(row.Verification.Decisions) == 0 {
		b.add(a.theme.Faint("No per-component decision is recorded."))
	}

	b.section("Assessment")
	b.add(a.field("Status", clean(valueOr(row.AssessmentStatus, "unknown"))))
	foundAssessment := false
	for _, assessment := range row.Provenance.Assessments {
		foundAssessment = true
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
		if assessment.Stale {
			line += "  stale"
		}
		b.add("  " + line)
	}
	if !foundAssessment {
		b.add(a.theme.Faint("No assessment provenance is recorded."))
	}
	if len(row.Reasons) > 0 {
		b.add(a.field("Reasons", clean(strings.Join(row.Reasons, ", "))))
	}

	b.section(fmt.Sprintf("Provenance (%d components)", len(row.Provenance.Components)))
	if len(row.Provenance.Components) == 0 {
		b.add(a.theme.Faint("No component provenance is recorded."))
	} else {
		b.add(a.field("Components", clean(strings.Join(row.Provenance.Components, ", "))))
	}
	for _, source := range row.Provenance.Sources {
		line := clean(source.Type)
		if source.ScanID != "" {
			line += "/" + clean(source.ScanID)
		}
		if source.Seen != "" {
			line += "  " + clean(source.Seen)
		}
		b.add("  " + line)
	}
	if len(row.Provenance.Sources) == 0 {
		b.add(a.theme.Faint("No source provenance is recorded."))
	}

	b.section("Coverage")
	b.add(a.field("Not seen", yesNo(row.NotSeen)))
	b.add(a.field("Changed", yesNo(row.Changed)))
	if len(row.Reasons) == 0 {
		b.add(a.theme.Faint("No coverage reasons are recorded."))
	}

	b.section(fmt.Sprintf("Conflicts (%d)", len(row.Conflicts)))
	if len(row.Conflicts) == 0 {
		b.add(a.theme.Faint("No sources disagree on this row."))
	}
	for _, conflict := range row.Conflicts {
		b.add(a.theme.Paint(shared.TokenWarn, clean(conflict.Member)))
		for _, sighting := range conflict.Sightings {
			b.add(fmt.Sprintf("  %v  %s  %s  %s", sighting.Value, clean(sighting.Source), clean(sighting.Seen), clean(sighting.ObservationID)))
		}
	}

	b.section(fmt.Sprintf("Affected assets (%d)", len(row.Targets)))
	if len(row.Targets) == 0 {
		b.add(a.theme.Faint("No affected assets are recorded."))
	}
	for _, target := range row.Targets {
		line := clean(target.Title())
		if target.AssetID != "" || target.ID != "" {
			line += "  " + clean(strings.TrimSpace(target.AssetID+"/"+target.ID))
		}
		b.add("  " + line)
	}

	b.section("CVEs")
	cves := row.CVEs
	if cves.Error != "" {
		b.add(a.field("Error", clean(cves.Error)))
	}
	b.add(
		a.field("Status", clean(cves.Status)),
		a.field("Checked", clean(cves.CheckedAt)),
		a.field("CPE", clean(cves.CPE)),
		a.field("Fixed in", clean(cves.FixedVersion)),
	)
	if len(cves.KnownExploited) > 0 {
		b.add(a.field("Known exploited", clean(strings.Join(cves.KnownExploited, ", "))))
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
		b.add(line)
	}
	return b.out
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// reportFilterHelp is the field list in the Report filter form.
func reportFilterHelp() string {
	return "Fields: software: version: finding: cve: severity: unsupported: eol: asset: status: component: coverage: has:conflict has:cve is:stale is:incomplete is:unknown is:not-seen is:verified, plus bare words."
}

// reportCopyLine is the row's six columns as one plain line for OSC 52.
func reportCopyLine(row *SummaryRow) string {
	clean := term.CleanLine
	return strings.Join([]string{
		clean(row.ID),
		"finding=" + clean(valueOr(row.Finding, "unknown")),
		"software=" + clean(valueOr(row.Product, "unknown")),
		"version=" + clean(valueOr(row.Version, "—")),
		"cves=" + clean(reportCVEsText(row.CVEs)),
		"unsupported=" + clean(valueOr(row.Unsupported, "unknown")),
		"eol=" + clean(valueOr(row.EOL(), "unknown")),
		"assets=" + fmt.Sprint(len(row.Targets)),
	}, " ")
}
