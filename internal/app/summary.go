// summary.go is `inventory summary`: the verified inventory turned into the
// report table's rows. It reads the whole inventory, changes nothing and
// prints one record per product, version and finding.
package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	"github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/inventory/internal/model"
)

const (
	summaryKind          = "inventory-summary"
	summarySchemaVersion = 1
)

// summaryOptions are the explicit ways to report something the default
// refuses or leaves out.
type summaryOptions struct {
	includeUnverified bool
	allowIncomplete   bool
	includeNotSeen    bool
}

// summaryCommand prints the rows of the report table. It never writes the
// inventory.
func summaryCommand() *cobra.Command {
	cmd := command("summary", "Print one report row per product, version and finding",
		"inventory summary", "inventory summary --include-unverified", record.RoleSource)
	cmd.Annotations[cli.EmitsAnnotation] = summaryKind + ",problem"
	cmd.Args = cobra.NoArgs
	cmd.Flags().Bool("include-unverified", false, "Also print unverified components, for review")
	cmd.Flags().Bool("allow-incomplete", false, "Print verified rows whose assessment is missing or out of date")
	cmd.Flags().Bool("include-not-seen", false, "Print components a later complete scan did not see")
	cmd.RunE = runSummary
	return cmd
}

func runSummary(cmd *cobra.Command, args []string) error {
	s, err := open(cmd)
	if err != nil {
		return err
	}
	plan := newSummaryIndex(s.Records()).plan(summaryOptions{
		includeUnverified: boolFlag(cmd, "include-unverified"),
		allowIncomplete:   boolFlag(cmd, "allow-incomplete"),
		includeNotSeen:    boolFlag(cmd, "include-not-seen"),
	})
	for i := range plan.rows {
		if err := record.Emit(cmd.OutOrStdout(), &plan.rows[i]); err != nil {
			return cli.Exit(cli.ExitProblems, err)
		}
	}
	for _, p := range plan.problems {
		if err := emitProblemAt(cmd, s.Path, 0, p.rule, p.level, "%s", p.message); err != nil {
			return cli.Exit(cli.ExitProblems, err)
		}
	}
	if plan.failed {
		return cli.Exit(cli.ExitProblems, nil)
	}
	return nil
}

// summaryProblem is a diagnostic summary adds after its rows.
type summaryProblem struct {
	rule, message string
	level         record.Level
}

// summaryIndex answers the questions a summary row needs about the records.
type summaryIndex struct {
	records     []*model.Record
	assets      map[string]*model.Record
	observs     map[string][]*model.Record
	assessments map[string][]*model.Record
}

func newSummaryIndex(records []*model.Record) *summaryIndex {
	x := &summaryIndex{
		records:     records,
		assets:      map[string]*model.Record{},
		observs:     map[string][]*model.Record{},
		assessments: map[string][]*model.Record{},
	}
	for _, r := range records {
		switch r.Kind {
		case model.KindAsset:
			x.assets[r.ID] = r
		case model.KindObservation:
			if r.ComponentID != "" {
				x.observs[r.ComponentID] = append(x.observs[r.ComponentID], r)
			}
		case model.KindAssessment:
			x.assessments[r.SubjectID] = append(x.assessments[r.SubjectID], r)
		}
	}
	for subject := range x.assessments {
		sortAssessments(x.assessments[subject])
	}
	return x
}

// summaryPlan is everything the command prints.
type summaryPlan struct {
	rows     []summaryRow
	problems []summaryProblem
	failed   bool
}

// assessmentChoice is the assessment used for one component, and whether it
// is the one for the identity being reported.
type assessmentChoice struct {
	rec    *model.Record
	status string // current, stale or missing
}

// plan turns the records into rows. The component order is by ID, so the
// output does not depend on the file's order.
func (x *summaryIndex) plan(opts summaryOptions) *summaryPlan {
	p := &summaryPlan{}
	var skippedUnverified, skippedNotSeen, incomplete int
	groups := map[summaryKey]*summaryGroup{}
	var components []*model.Record
	for _, r := range x.records {
		if r.Kind == model.KindComponent {
			components = append(components, r)
		}
	}
	sort.SliceStable(components, func(i, j int) bool { return components[i].ID < components[j].ID })
	for _, c := range components {
		state := "unverified"
		if c.Verification != nil {
			state = c.Verification.State
		}
		switch state {
		case "rejected":
			continue
		case "unverified":
			if !opts.includeUnverified {
				skippedUnverified++
				continue
			}
		}
		projection := model.Project(c, x.records)
		identity := projection.Identity
		changed := false
		if state == "verified" && c.Verification != nil && c.Verification.Identity != nil {
			identity = *c.Verification.Identity
			changed = !identity.Same(projection.Identity)
		}
		review := model.ReviewComponent(c, projection, x.records, x.records, nil)
		if review.NotSeen && !opts.includeNotSeen {
			skippedNotSeen++
			continue
		}
		if changed && !opts.allowIncomplete {
			p.problem(record.Error, "assessment", "%s's verified identity changed; verify it again before reporting, or pass --allow-incomplete", c.ID)
			p.failed = true
			continue
		}
		choice := x.chooseAssessment(c, identity)
		if state == "verified" && choice.status != "current" && !opts.allowIncomplete {
			p.problem(record.Error, "assessment", "%s is verified but its assessment is %s; check it again, or pass --allow-incomplete", c.ID, choice.status)
			p.failed = true
			continue
		}
		if choice.status != "current" {
			incomplete++
		}
		part := x.part(c, identity, choice, state, changed, review)
		group := groups[part.key]
		if group == nil {
			groups[part.key] = &summaryGroup{key: part.key, row: part.row()}
			continue
		}
		group.add(part)
	}
	for _, group := range groups {
		group.finish()
		p.rows = append(p.rows, group.row)
	}
	sortRows(p.rows)
	if skippedUnverified > 0 {
		p.problem(record.Warning, "unverified", "%s %s left out; use --include-unverified to include them", items(skippedUnverified, "unverified component"), wasWere(skippedUnverified))
	}
	if skippedNotSeen > 0 {
		p.problem(record.Warning, "coverage", "%s %s not seen by a later complete scan and %s left out; use --include-not-seen to include them", items(skippedNotSeen, "component"), wasWere(skippedNotSeen), wasWere(skippedNotSeen))
	}
	if incomplete > 0 && opts.allowIncomplete {
		p.problem(record.Warning, "assessment", "%s %s a missing or out-of-date assessment; they are marked stale or unknown", items(incomplete, "report row"), useVerb(incomplete))
	}
	return p
}

func (p *summaryPlan) problem(level record.Level, rule, format string, a ...any) {
	p.problems = append(p.problems, summaryProblem{level: level, rule: rule, message: fmt.Sprintf(format, a...)})
}

// items spells out a number with its noun.
func items(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

func useVerb(n int) string {
	if n == 1 {
		return "uses"
	}
	return "use"
}

// chooseAssessment picks the newest assessment that still applies to the
// identity being reported. If none applies, the newest assessment is stale.
func (x *summaryIndex) chooseAssessment(c *model.Record, identity model.Identity) assessmentChoice {
	list := x.assessments[c.ID]
	for _, a := range list {
		if model.Applies(a, identity) {
			return assessmentChoice{rec: a, status: "current"}
		}
	}
	if len(list) > 0 {
		return assessmentChoice{rec: list[0], status: "stale"}
	}
	return assessmentChoice{status: "missing"}
}

func sortAssessments(list []*model.Record) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.AssessedAt != b.AssessedAt {
			if a.AssessedAt == "" {
				return false
			}
			if b.AssessedAt == "" {
				return true
			}
			return a.AssessedAt > b.AssessedAt
		}
		return a.ID > b.ID
	})
}

// summaryPart is one component's contribution to a row.
type summaryPart struct {
	key         summaryKey
	componentID string
	target      summaryTarget
	decision    *summaryDecision
	sources     []summarySource
	conflicts   []model.Conflict
	reasons     []string
	notSeen     bool
	changed     bool
	assessment  summaryAssessment
	cves        summaryCVEs
	support     *model.Support
}

// part computes one component's row contribution.
func (x *summaryIndex) part(c *model.Record, identity model.Identity, choice assessmentChoice, state string, changed bool, review model.Review) *summaryPart {
	asset := x.assets[c.AssetID]
	finding := findingOf(c, asset)
	product, version := tableName(c.Type, identity)
	part := &summaryPart{
		componentID: c.ID,
		target:      targetOf(c, asset),
		notSeen:     review.NotSeen,
		changed:     changed,
		conflicts:   review.Conflicts,
		sources:     x.sources(c.ID),
		assessment:  summaryAssessment{ComponentID: c.ID, Status: choice.status, Stale: choice.status == "stale"},
		cves:        summaryCVEs{Error: "not assessed"},
	}
	if c.Verification != nil && c.Verification.State == "verified" {
		part.decision = &summaryDecision{ComponentID: c.ID, At: c.Verification.At, Note: c.Verification.Note}
	}
	if choice.rec != nil {
		part.assessment.ID = choice.rec.ID
		part.assessment.AssessedAt = choice.rec.AssessedAt
		part.cves = cvesOf(choice.rec)
		part.support = cloneSupport(choice.rec.Support)
		part.reasons = append([]string(nil), choice.rec.Reasons...)
	}
	part.key = summaryKey{
		Finding: finding, State: state,
		Manufacturer: identity.Manufacturer, Model: identity.Model, Product: identity.Product,
		Version: identity.Version, Edition: identity.Edition, Build: identity.Build, CPE: identity.CPE,
		ProductID: identity.ProductID, Release: identity.Release,
		DisplayProduct: product, DisplayVersion: version,
		BackportedSet: identity.Backported != nil, Backported: boolValue(identity.Backported),
		HasAssessment: choice.rec != nil, AssessmentStatus: choice.status,
		Outdated:     assessmentString(choice, func(a *model.Record) string { return a.Outdated }),
		Unsupported:  answerOrUnknown(assessmentString(choice, func(a *model.Record) string { return a.Unsupported })),
		Action:       assessmentString(choice, func(a *model.Record) string { return a.Action }),
		Latest:       assessmentString(choice, func(a *model.Record) string { return a.Latest }),
		SupportPhase: supportString(part.support, "phase"), SupportEnds: supportString(part.support, "ends"),
		SupportExtended: supportString(part.support, "extended"), SupportExtendedEnds: supportString(part.support, "extended_ends"),
		CVESummary: cveSummary(part.cves),
		Stale:      choice.status == "stale",
	}
	return part
}

func assessmentString(choice assessmentChoice, member func(*model.Record) string) string {
	if choice.rec == nil {
		return ""
	}
	return member(choice.rec)
}

func supportString(s *model.Support, member string) string {
	if s == nil {
		return ""
	}
	switch member {
	case "phase":
		return s.Phase
	case "ends":
		return s.Ends
	case "extended":
		return s.Extended
	case "extended_ends":
		return s.ExtendedEnds
	}
	return ""
}

func boolValue(b *bool) bool { return b != nil && *b }

func answerOrUnknown(answer string) string {
	if answer == "" {
		return "unknown"
	}
	return answer
}

// findingOf classifies a component into the finding its row belongs to.
// Network devices and printers are checked first, so their firmware does not
// also appear as an operating system.
func findingOf(c *model.Record, asset *model.Record) string {
	if asset != nil && (asset.Type == "network-device" || asset.Type == "printer") {
		return "network-device"
	}
	switch c.Type {
	case "os":
		return "operating-system"
	case "hardware":
		return "hardware"
	default:
		return "software"
	}
}

// tableName is the product and version the table shows. A hardware row uses
// its manufacturer and model; an operating system appends its edition.
func tableName(componentType string, identity model.Identity) (string, string) {
	product, version := identity.Product, identity.Version
	switch componentType {
	case "hardware":
		if identity.Manufacturer != "" {
			product = identity.Manufacturer
		} else if product == "" {
			product = identity.Model
		}
		if identity.Model != "" {
			version = identity.Model
		}
	case "os":
		if product == "" {
			product = identity.Manufacturer
		}
		if version != "" && identity.Edition != "" {
			version = strings.TrimSpace(version + " " + identity.Edition)
		}
	}
	if product == "" {
		product = identity.Manufacturer
	}
	if product == "" {
		product = identity.Model
	}
	if version == "" {
		version = identity.Build
	}
	return product, version
}

func targetOf(c *model.Record, asset *model.Record) summaryTarget {
	t := summaryTarget{AssetID: c.AssetID, ID: c.ID}
	if asset != nil {
		t.Hostname = asset.Hostname
		if len(asset.IPs) > 0 {
			t.IPs = append([]string(nil), asset.IPs...)
		}
	}
	return t
}

func (x *summaryIndex) sources(componentID string) []summarySource {
	var out []summarySource
	for _, o := range x.observs[componentID] {
		if o.Source == nil {
			continue
		}
		s := summarySource{Type: o.Source.Type, ScanID: o.Source.ScanID, Seen: o.Seen}
		if !slicesContainsSource(out, s) {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		if out[i].ScanID != out[j].ScanID {
			return out[i].ScanID < out[j].ScanID
		}
		return out[i].Seen < out[j].Seen
	})
	return out
}

func slicesContainsSource(list []summarySource, s summarySource) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func cvesOf(a *model.Record) summaryCVEs {
	if a.Vulnx == nil {
		return summaryCVEs{Error: "not checked"}
	}
	v := a.Vulnx
	c := summaryCVEs{
		CheckedAt: v.CheckedAt, CPE: v.CPE, Status: v.Status, Seen: v.Seen,
		Total: v.Total, Undetermined: v.Undetermined, WorstSeverity: v.WorstSeverity,
		KnownExploited: append([]string(nil), v.KnownExploited...), FixedVersion: v.FixedVersion,
		Error: v.Error,
	}
	for _, cve := range v.Top {
		c.Top = append(c.Top, summaryCVE{
			ID: cve.ID, Name: cve.Name, Severity: cve.Severity, CVSS: cve.CVSS,
			KnownExploited: cve.KnownExploited, PublicExploit: cve.PublicExploit,
		})
	}
	return c
}

func cloneSupport(s *model.Support) *model.Support {
	if s == nil {
		return nil
	}
	c := *s
	return &c
}

// summaryKey is a comparable row identity. It deliberately excludes the
// affected assets, the verification date and the assessment date: adding an
// asset to a row must not change the row's ID.
type summaryKey struct {
	Finding, State string
	// The report identity, without the asset or service place.
	Manufacturer, Model, Product, Version, Edition, Build, CPE string
	ProductID, Release                                         string
	BackportedSet, Backported                                  bool
	// The two columns the table shows, derived from the identity.
	DisplayProduct, DisplayVersion string
	// The assessment that applies to the identity.
	HasAssessment                                                   bool
	AssessmentStatus, Outdated, Unsupported, Action, Latest         string
	SupportPhase, SupportEnds, SupportExtended, SupportExtendedEnds string
	CVESummary                                                      string
	Stale                                                           bool
}

func cveSummary(c summaryCVEs) string {
	known := append([]string(nil), c.KnownExploited...)
	sort.Strings(known)
	return strings.Join([]string{
		c.Status, c.Seen, fmt.Sprint(c.Total), fmt.Sprint(c.Undetermined),
		c.WorstSeverity, c.FixedVersion, strings.Join(known, "\x1f"), c.Error,
	}, "\x1e")
}

func summaryID(key summaryKey) string {
	b, err := json.Marshal(key, json.Deterministic(true))
	if err != nil {
		panic("summary: a row key does not encode: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return "SUM-" + hex.EncodeToString(sum[:8])
}

// summaryGroup collects the components that make one table row.
type summaryGroup struct {
	key summaryKey
	row summaryRow
}

func (p *summaryPart) row() summaryRow {
	r := summaryRow{
		Kind: summaryKind, SchemaVersion: summarySchemaVersion, ID: summaryID(p.key),
		Finding: p.key.Finding, Product: p.key.DisplayProduct, Version: p.key.DisplayVersion,
		CVEs: p.cves, Support: p.support, Latest: p.key.Latest,
		Outdated: p.key.Outdated, Unsupported: p.key.Unsupported, Action: p.key.Action,
		Stale: p.key.Stale, AssessmentStatus: p.key.AssessmentStatus,
		Verified:     p.key.State == "verified",
		Targets:      []summaryTarget{p.target},
		Verification: summaryVerification{State: p.key.State},
		Provenance:   summaryProvenance{Components: []string{p.componentID}},
		Conflicts:    append([]model.Conflict(nil), p.conflicts...), Reasons: append([]string(nil), p.reasons...),
		NotSeen: p.notSeen, Changed: p.changed,
	}
	r.EOLDate = supportString(p.support, "ends")
	if r.EOLDate == "" {
		r.EOLDate = supportString(p.support, "extended_ends")
	}
	if p.decision != nil {
		r.Verification.Decisions = []summaryDecision{*p.decision}
	}
	if p.assessment.ID != "" {
		r.Provenance.Assessments = []summaryAssessment{p.assessment}
	}
	r.Provenance.Sources = append([]summarySource(nil), p.sources...)
	return r
}

func (g *summaryGroup) add(p *summaryPart) {
	g.row.Targets = append(g.row.Targets, p.target)
	g.row.Provenance.Components = append(g.row.Provenance.Components, p.componentID)
	if p.decision != nil {
		g.row.Verification.Decisions = append(g.row.Verification.Decisions, *p.decision)
	}
	if p.assessment.ID != "" {
		g.row.Provenance.Assessments = append(g.row.Provenance.Assessments, p.assessment)
	}
	g.row.Provenance.Sources = appendDistinctSources(g.row.Provenance.Sources, p.sources)
	for _, conflict := range p.conflicts {
		if !containsConflict(g.row.Conflicts, conflict) {
			g.row.Conflicts = append(g.row.Conflicts, conflict)
		}
	}
	for _, reason := range p.reasons {
		if !slicesContainsString(g.row.Reasons, reason) {
			g.row.Reasons = append(g.row.Reasons, reason)
		}
	}
	g.row.NotSeen = g.row.NotSeen || p.notSeen
	g.row.Changed = g.row.Changed || p.changed
	g.row.CVEs = mergeCVEs(g.row.CVEs, p.cves)
}

func (g *summaryGroup) finish() {
	sort.SliceStable(g.row.Targets, func(i, j int) bool {
		a, b := g.row.Targets[i], g.row.Targets[j]
		if !strings.EqualFold(a.Hostname, b.Hostname) {
			return strings.ToLower(a.Hostname) < strings.ToLower(b.Hostname)
		}
		if a.AssetID != b.AssetID {
			return a.AssetID < b.AssetID
		}
		return a.ID < b.ID
	})
	sort.SliceStable(g.row.Verification.Decisions, func(i, j int) bool {
		return g.row.Verification.Decisions[i].ComponentID < g.row.Verification.Decisions[j].ComponentID
	})
	sort.Strings(g.row.Provenance.Components)
	sort.SliceStable(g.row.Provenance.Assessments, func(i, j int) bool {
		return g.row.Provenance.Assessments[i].ComponentID < g.row.Provenance.Assessments[j].ComponentID
	})
	sort.SliceStable(g.row.Provenance.Sources, func(i, j int) bool { return sourceLess(g.row.Provenance.Sources[i], g.row.Provenance.Sources[j]) })
	sort.SliceStable(g.row.Conflicts, func(i, j int) bool { return g.row.Conflicts[i].Member < g.row.Conflicts[j].Member })
	if len(g.row.Conflicts) == 0 {
		g.row.Conflicts = nil
	}
}

func appendDistinctSources(list, add []summarySource) []summarySource {
	for _, s := range add {
		if !slicesContainsSource(list, s) {
			list = append(list, s)
		}
	}
	return list
}

func sourceLess(a, b summarySource) bool {
	if a.Type != b.Type {
		return a.Type < b.Type
	}
	if a.ScanID != b.ScanID {
		return a.ScanID < b.ScanID
	}
	return a.Seen < b.Seen
}

func containsConflict(list []model.Conflict, conflict model.Conflict) bool {
	for _, item := range list {
		if item.Member == conflict.Member && sameConflict(item, conflict) {
			return true
		}
	}
	return false
}

func sameConflict(a, b model.Conflict) bool {
	ab, err := json.Marshal(a, json.Deterministic(true))
	if err != nil {
		return false
	}
	bb, err := json.Marshal(b, json.Deterministic(true))
	if err != nil {
		return false
	}
	return string(ab) == string(bb)
}

func mergeCVEs(into, add summaryCVEs) summaryCVEs {
	if into.Error == "not assessed" && add.Error != "not assessed" {
		into = add
		return into
	}
	seen := map[string]bool{}
	for _, cve := range into.Top {
		seen[cve.ID] = true
	}
	for _, cve := range add.Top {
		if !seen[cve.ID] {
			into.Top = append(into.Top, cve)
			seen[cve.ID] = true
		}
	}
	known := map[string]bool{}
	for _, id := range into.KnownExploited {
		known[id] = true
	}
	for _, id := range add.KnownExploited {
		if !known[id] {
			into.KnownExploited = append(into.KnownExploited, id)
			known[id] = true
		}
	}
	sort.Strings(into.KnownExploited)
	if into.Total < add.Total {
		into.Total = add.Total
	}
	return into
}

func slicesContainsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// sortRows orders rows by finding, product, version and the stable ID.
func sortRows(rows []summaryRow) {
	rank := map[string]int{"network-device": 0, "operating-system": 1, "hardware": 2, "software": 3}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if rank[a.Finding] != rank[b.Finding] {
			return rank[a.Finding] < rank[b.Finding]
		}
		if !strings.EqualFold(a.Product, b.Product) {
			return strings.ToLower(a.Product) < strings.ToLower(b.Product)
		}
		if a.Product != b.Product {
			return a.Product < b.Product
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return a.ID < b.ID
	})
}

// summaryRow is one report table row. Its fields are the table's six columns
// plus the finding and the provenance the report needs.
type summaryRow struct {
	Kind          string `json:"kind"`
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`

	Finding     string      `json:"finding"`
	Product     string      `json:"product"`
	Version     string      `json:"version"`
	CVEs        summaryCVEs `json:"cves"`
	Unsupported string      `json:"unsupported"`
	EOLDate     string      `json:"eol_date"`

	Support          *model.Support `json:"support,omitzero"`
	Latest           string         `json:"latest,omitzero"`
	Outdated         string         `json:"outdated,omitzero"`
	Action           string         `json:"action,omitzero"`
	Stale            bool           `json:"stale,omitzero"`
	AssessmentStatus string         `json:"assessment_status"`

	Verified     bool                `json:"verified"`
	Targets      []summaryTarget     `json:"targets"`
	Verification summaryVerification `json:"verification"`
	Provenance   summaryProvenance   `json:"provenance"`

	Conflicts []model.Conflict `json:"conflicts,omitzero"`
	NotSeen   bool             `json:"not_seen,omitzero"`
	Changed   bool             `json:"changed,omitzero"`
	Reasons   []string         `json:"reasons,omitzero"`
}

func (summaryRow) RecordKind() string       { return summaryKind }
func (summaryRow) RecordSchemaVersion() int { return summarySchemaVersion }

type summaryCVEs struct {
	CheckedAt      string       `json:"checked_at,omitzero"`
	CPE            string       `json:"cpe,omitzero"`
	Status         string       `json:"status,omitzero"`
	Seen           string       `json:"seen,omitzero"`
	Total          int          `json:"total"`
	Undetermined   int          `json:"undetermined,omitzero"`
	WorstSeverity  string       `json:"worst_severity,omitzero"`
	KnownExploited []string     `json:"known_exploited,omitzero"`
	FixedVersion   string       `json:"fixed_version,omitzero"`
	Top            []summaryCVE `json:"top,omitzero"`
	Error          string       `json:"error,omitzero"`
}

type summaryCVE struct {
	ID             string  `json:"id"`
	Name           string  `json:"name,omitzero"`
	Severity       string  `json:"severity,omitzero"`
	CVSS           float64 `json:"cvss,omitzero"`
	KnownExploited bool    `json:"known_exploited,omitzero"`
	PublicExploit  bool    `json:"public_exploit,omitzero"`
}

type summaryTarget struct {
	AssetID  string   `json:"asset_id"`
	Hostname string   `json:"hostname,omitzero"`
	IPs      []string `json:"ips,omitzero"`
	ID       string   `json:"id"`
}

type summaryVerification struct {
	State     string            `json:"state"`
	Decisions []summaryDecision `json:"decisions,omitzero"`
}

type summaryDecision struct {
	ComponentID string `json:"component_id"`
	At          string `json:"at,omitzero"`
	Note        string `json:"note,omitzero"`
}

type summaryProvenance struct {
	Components  []string            `json:"components"`
	Assessments []summaryAssessment `json:"assessments,omitzero"`
	Sources     []summarySource     `json:"sources,omitzero"`
}

type summaryAssessment struct {
	ID          string `json:"id"`
	ComponentID string `json:"component_id"`
	AssessedAt  string `json:"assessed_at,omitzero"`
	Status      string `json:"status"`
	Stale       bool   `json:"stale,omitzero"`
}

type summarySource struct {
	Type   string `json:"type"`
	ScanID string `json:"scan_id,omitzero"`
	Seen   string `json:"seen,omitzero"`
}
