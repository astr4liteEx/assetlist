package model

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Sighting is one observation's vote for an identity member.
type Sighting struct {
	ObservationID string `json:"observation_id"`
	Seen          string `json:"seen"`
	Source        string `json:"source"`
	Value         any    `json:"value"`
}

// MemberSource says where a projected member's current value came from.
type MemberSource struct {
	Override      bool   `json:"override,omitzero"`
	ObservationID string `json:"observation_id,omitzero"`
	Seen          string `json:"seen,omitzero"`
	Source        string `json:"source,omitzero"`
}

// Conflict is one member two sources disagreed about.
type Conflict struct {
	Member    string     `json:"member"`
	Sightings []Sighting `json:"sightings"`
}

// Projection is a component's identity as it is now. It is computed from
// the component's place, its overrides and its observations, and never
// stored.
type Projection struct {
	Identity  Identity                `json:"identity"`
	Sources   map[string]MemberSource `json:"sources,omitzero"`
	Conflicts []Conflict              `json:"conflicts,omitzero"`
}

// Project computes a component's current identity. Observations are all
// observations in the inventory; those about another component are ignored.
// The newest carrying observation wins for each member, with overrides first.
// Order of arrival never matters.
func Project(c *Record, observations []*Record) Projection {
	p := Projection{
		Identity: Identity{AssetID: c.AssetID, ServiceID: c.ServiceID, Path: c.Path, Port: c.Port, Protocol: c.Protocol},
		Sources:  map[string]MemberSource{},
	}
	for _, name := range []string{"path", "port", "protocol"} {
		p.Sources[name] = MemberSource{}
	}
	for _, name := range IdentityMembers {
		if value, ok := c.Overrides[name]; ok {
			if err := p.Identity.SetMember(name, value); err != nil {
				// Validation refuses these, so a stored record cannot get here.
				continue
			}
			p.Sources[name] = MemberSource{Override: true}
			continue
		}
		var sightings []Sighting
		for _, o := range related(c, observations) {
			if o.Identity == nil {
				continue
			}
			value := o.Identity.GetMember(name)
			if value == nil {
				continue
			}
			sightings = append(sightings, Sighting{
				ObservationID: o.ID,
				Seen:          o.Seen,
				Source:        sourceName(o),
				Value:         value,
			})
		}
		sortSightings(sightings)
		if len(sightings) > 0 {
			newest := sightings[len(sightings)-1]
			if err := p.Identity.SetMember(name, newest.Value); err != nil {
				continue
			}
			p.Sources[name] = MemberSource{
				ObservationID: newest.ObservationID,
				Seen:          newest.Seen,
				Source:        newest.Source,
			}
			if distinct(sightings) > 1 {
				conflict := Conflict{Member: name}
				conflict.Sightings = lastByValue(sightings)
				p.Conflicts = append(p.Conflicts, conflict)
			}
		}
	}
	return p
}

// related returns the observations about c, oldest first and deterministic.
func related(c *Record, observations []*Record) []*Record {
	var out []*Record
	for _, o := range observations {
		if o.Kind == KindObservation && o.ComponentID == c.ID {
			out = append(out, o)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Seen != out[j].Seen {
			return out[i].Seen < out[j].Seen
		}
		if sourceName(out[i]) != sourceName(out[j]) {
			return sourceName(out[i]) < sourceName(out[j])
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// sortSightings orders votes oldest first by seen, then source and ID.
func sortSightings(s []Sighting) {
	sort.SliceStable(s, func(i, j int) bool {
		if s[i].Seen != s[j].Seen {
			return s[i].Seen < s[j].Seen
		}
		if s[i].Source != s[j].Source {
			return s[i].Source < s[j].Source
		}
		return s[i].ObservationID < s[j].ObservationID
	})
}

// distinct counts the different values among sightings.
func distinct(s []Sighting) int {
	var values []string
	for _, item := range s {
		v := fmt.Sprint(item.Value)
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	return len(values)
}

// lastByValue keeps the newest sighting for each distinct value, so a
// conflict reads as "what each source says now".
func lastByValue(s []Sighting) []Sighting {
	var out []Sighting
	index := map[string]int{}
	for _, item := range s {
		v := fmt.Sprint(item.Value)
		if i, ok := index[v]; ok {
			out[i] = item
			continue
		}
		index[v] = len(out)
		out = append(out, item)
	}
	return out
}

func sourceName(o *Record) string {
	if o.Source == nil {
		return ""
	}
	if o.Source.ScanID != "" {
		return o.Source.Type + "/" + o.Source.ScanID
	}
	return o.Source.Type
}

// Matches reports whether a sighting is about the component as it is now.
// Non-empty claimed members and the sighting's asset and service must agree
// with the projection. Import uses it to attach a sighting to the existing
// component, including a rejected one, instead of creating a new record.
func Matches(c *Record, p Projection, claim Identity) bool {
	if claim.AssetID != "" && claim.AssetID != c.AssetID {
		return false
	}
	if claim.ServiceID != "" && claim.ServiceID != c.ServiceID {
		return false
	}
	for _, name := range IdentityMembers {
		value := claim.GetMember(name)
		if value == nil {
			continue
		}
		if !sameValue(value, p.Identity.GetMember(name)) {
			return false
		}
	}
	return true
}

// Applies reports whether an assessment is still about the computed
// identity. An assessment whose identity no longer matches does not apply.
func Applies(a *Record, current Identity) bool {
	return a != nil && a.Kind == KindAssessment && a.Assessed != nil && a.Assessed.Same(current)
}

func sameValue(a, b any) bool {
	return fmt.Sprint(a) == fmt.Sprint(b)
}

// ToDo reasons.
const (
	TodoUnverified = "unverified"
	TodoChanged    = "verified identity changed"
	TodoSeenAgain  = "rejected and seen again"
	TodoDisagrees  = "sources disagree"
)

// Review is the derived to-do state of one component. None of it is stored.
// The typed flags are what a consumer groups and filters by; Reasons is the
// same information written for a person, never a second source of truth.
type Review struct {
	Todo       bool       `json:"todo"`
	Reasons    []string   `json:"reasons,omitzero"`
	Unverified bool       `json:"unverified,omitzero"`
	Changed    bool       `json:"changed,omitzero"`
	SeenAgain  bool       `json:"seen_again,omitzero"`
	Stale      bool       `json:"stale,omitzero"`
	Conflicts  []Conflict `json:"conflicts,omitzero"`
	NotSeen    bool       `json:"not_seen,omitzero"`
	Assessment *Record    `json:"assessment,omitzero"`
}

// ReviewComponent derives whether a person still has to look at a component.
// A state and its note never change on their own. A verified state goes back
// on the list when the computed identity no longer matches the frozen one or
// sources disagree; a rejected one when a later sighting appears. The newest
// applicable assessment is included; Stale says the newest assessment no
// longer applies. A rejection is compared by date because observations keep
// the scan date: a same-day rescan is not distinguished as later.
func ReviewComponent(c *Record, projection Projection, observations, scans, assessments []*Record) Review {
	r := Review{
		Conflicts:  projection.Conflicts,
		NotSeen:    NotSeen(c, observations, scans),
		Assessment: FindAssessment(c.ID, projection.Identity, assessments),
	}
	if r.Assessment == nil && NewestAssessment(c.ID, assessments) != nil {
		r.Stale = true
	}
	state := "unverified"
	if c.Verification != nil {
		state = c.Verification.State
	}
	switch state {
	case "unverified":
		r.Todo, r.Unverified, r.Reasons = true, true, []string{TodoUnverified}
	case "verified":
		if c.Verification.Identity == nil || !c.Verification.Identity.Same(projection.Identity) {
			r.Todo = true
			r.Changed = true
			r.Reasons = append(r.Reasons, TodoChanged)
		}
		if len(projection.Conflicts) > 0 {
			r.Todo = true
			r.Reasons = append(r.Reasons, TodoDisagrees)
		}
	case "rejected":
		decided := datePart(c.Verification.At)
		for _, o := range observations {
			if o.Kind == KindObservation && o.ComponentID == c.ID && o.Seen > decided {
				r.Todo = true
				r.SeenAgain = true
				r.Reasons = append(r.Reasons, TodoSeenAgain)
				break
			}
		}
	}
	return r
}

func datePart(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// NotSeen reports whether a later complete scan of equal or greater depth
// missed the component. A filtered scan never counts as complete. A
// component no complete scan ever saw is not judged absent.
func NotSeen(c *Record, observations, scans []*Record) bool {
	seen := map[string]bool{}
	for _, o := range observations {
		if o.Kind == KindObservation && o.ComponentID == c.ID && o.Source != nil && o.Source.ScanID != "" {
			seen[o.Source.ScanID] = true
		}
	}
	byID := map[string]*Record{}
	for _, scan := range scans {
		if scan.Kind == KindScan {
			byID[scan.ID] = scan
		}
	}
	var seenScans []*Record
	for id := range seen {
		if scan := byID[id]; scan != nil && scan.Coverage == "complete" {
			seenScans = append(seenScans, scan)
		}
	}
	if len(seenScans) == 0 {
		return false
	}
	sortScans(seenScans)
	depth := 0
	for _, scan := range seenScans {
		depth = max(depth, scan.Depth)
	}
	latest := seenScans[len(seenScans)-1]
	var complete []*Record
	for _, scan := range byID {
		if scan.Coverage == "complete" && !seen[scan.ID] && scan.Depth >= depth && later(scan, latest) {
			complete = append(complete, scan)
		}
	}
	return len(complete) > 0
}

func sortScans(s []*Record) {
	sort.SliceStable(s, func(i, j int) bool {
		if s[i].Seen != s[j].Seen {
			return s[i].Seen < s[j].Seen
		}
		return s[i].ID < s[j].ID
	})
}

func later(a, b *Record) bool {
	if a.Seen != b.Seen {
		return a.Seen > b.Seen
	}
	return a.ID > b.ID
}

// NewestAssessment returns the newest assessment for a component, whether or
// not its identity still applies. The order is assessed_at descending, then ID
// descending, so file order never decides.
func NewestAssessment(subjectID string, assessments []*Record) *Record {
	var newest *Record
	for _, a := range assessments {
		if a.Kind != KindAssessment || a.SubjectID != subjectID {
			continue
		}
		if newest == nil || assessmentNewer(a, newest) {
			newest = a
		}
	}
	return newest
}

// FindAssessment returns the newest assessment whose identity still applies to
// the component. Callers that also need to know whether older evidence exists
// compare it with NewestAssessment.
func FindAssessment(subjectID string, identity Identity, assessments []*Record) *Record {
	var newest *Record
	for _, a := range assessments {
		if a.Kind != KindAssessment || a.SubjectID != subjectID || !Applies(a, identity) {
			continue
		}
		if newest == nil || assessmentNewer(a, newest) {
			newest = a
		}
	}
	return newest
}

func assessmentNewer(a, b *Record) bool {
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
}

// Summary is the number of records by kind.
func Summary(records []*Record) map[string]int {
	out := map[string]int{}
	for _, r := range records {
		out[r.Kind]++
	}
	return out
}

// Describe is a one-line description of a record for a listing.
func (r *Record) Describe() string {
	title := r.Title()
	if title == "" {
		title = r.ID
	}
	return strings.TrimSpace(fmt.Sprintf("%s %s", r.ID, title))
}
