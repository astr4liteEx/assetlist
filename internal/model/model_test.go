package model

import (
	"slices"
	"testing"
)

func testComponent(id string) *Record {
	return &Record{
		Kind: KindComponent, SchemaVersion: SchemaVersion, ID: id, Type: "software",
		AssetID: "A-001", Verification: &Verification{State: "unverified"},
	}
}

func testObservation(id, component, seen, source, version string) *Record {
	return &Record{
		Kind: KindObservation, SchemaVersion: SchemaVersion, ID: id,
		Source: &Source{Type: source}, Seen: seen,
		AssetID: "A-001", ComponentID: component,
		Identity: &Identity{Product: "Apache Tomcat", Version: version},
	}
}

func testScan(id, seen, coverage string, depth int) *Record {
	return &Record{
		Kind: KindScan, SchemaVersion: SchemaVersion, ID: id,
		Seen: seen, Coverage: coverage, Depth: depth,
	}
}

// TestProjectOlderScanImportedLate checks that arrival order does not decide
// the current value: the sighting with the later seen date wins even when it
// was already in the file before the older one.
func TestProjectOlderScanImportedLate(t *testing.T) {
	c := testComponent("C-001")
	newer := testObservation("O-001", c.ID, "2026-02-15", "nessus", "2.0")
	older := testObservation("O-002", c.ID, "2026-01-15", "nessus", "1.0")
	for _, order := range [][]*Record{{newer, older}, {older, newer}} {
		p := Project(c, order)
		if p.Identity.Version != "2.0" {
			t.Errorf("version = %q, want the newer 2.0", p.Identity.Version)
		}
		if p.Sources["version"].ObservationID != "O-001" {
			t.Errorf("version source = %q, want O-001", p.Sources["version"].ObservationID)
		}
	}
}

// TestProjectReportsDisagreement keeps both sightings and names the member
// two sources disagree about.
func TestProjectReportsDisagreement(t *testing.T) {
	c := testComponent("C-001")
	nessus := testObservation("O-001", c.ID, "2026-02-15", "nessus", "1.0")
	nmap := testObservation("O-002", c.ID, "2026-02-15", "nmap", "2.0")
	p := Project(c, []*Record{nessus, nmap})
	if p.Identity.Version != "2.0" {
		t.Errorf("version = %q, want the deterministic nmap value 2.0", p.Identity.Version)
	}
	if len(p.Conflicts) != 1 || p.Conflicts[0].Member != "version" {
		t.Fatalf("conflicts = %#v, want one about version", p.Conflicts)
	}
	var ids []string
	for _, s := range p.Conflicts[0].Sightings {
		ids = append(ids, s.ObservationID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"O-001", "O-002"}) {
		t.Errorf("conflict sightings = %v, want both observations", ids)
	}
}

// TestOverrideAppliedRemovedReapplied checks that removing an override
// exposes the source value again and that reapplying it loses no evidence.
func TestOverrideAppliedRemovedReapplied(t *testing.T) {
	c := testComponent("C-001")
	source := testObservation("O-001", c.ID, "2026-02-15", "nessus", "1.0")
	records := []*Record{source}
	c.Overrides = map[string]any{"version": "9.9"}
	p := Project(c, records)
	if p.Identity.Version != "9.9" || !p.Sources["version"].Override {
		t.Fatalf("override not used: %#v", p.Identity)
	}
	delete(c.Overrides, "version")
	p = Project(c, records)
	if p.Identity.Version != "1.0" {
		t.Fatalf("cleared override left version %q, want 1.0", p.Identity.Version)
	}
	c.Overrides["version"] = "8.8"
	p = Project(c, records)
	if p.Identity.Version != "8.8" {
		t.Fatalf("reapplied override left version %q, want 8.8", p.Identity.Version)
	}
	if source.Identity.Version != "1.0" {
		t.Fatalf("the source sighting changed to %q", source.Identity.Version)
	}
}

// TestVerifiedStaysDecidedUntilTheIdentityChanges checks the frozen identity
// and the derived to-do reason after a later, disagreeing sighting.
func TestVerifiedStaysDecidedUntilTheIdentityChanges(t *testing.T) {
	c := testComponent("C-001")
	decided := Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "1.0"}
	c.Verification = &Verification{State: "verified", At: "2026-02-01", Note: "checked", Identity: &decided}
	agree := testObservation("O-001", c.ID, "2026-01-15", "nessus", "1.0")
	p := Project(c, []*Record{agree})
	review := ReviewComponent(c, p, []*Record{agree}, nil, nil)
	if review.Todo || c.Verification.State != "verified" {
		t.Fatalf("agreeing sighting changed a verified component: %#v", review)
	}
	changed := testObservation("O-002", c.ID, "2026-03-01", "nessus", "2.0")
	p = Project(c, []*Record{agree, changed})
	review = ReviewComponent(c, p, []*Record{agree, changed}, nil, nil)
	if !review.Todo || !slices.Contains(review.Reasons, TodoChanged) {
		t.Fatalf("changed identity is not on the to-do list: %#v", review)
	}
	if c.Verification.State != "verified" || c.Verification.At != "2026-02-01" {
		t.Fatalf("review changed the decision: %#v", c.Verification)
	}
}

// TestRejectedSeenAgain checks rejection survives a later sighting and that
// the sighting does not turn the record into a new unverified one.
func TestRejectedSeenAgain(t *testing.T) {
	c := testComponent("C-001")
	decided := Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "1.0"}
	c.Verification = &Verification{State: "rejected", At: "2026-02-01", Note: "not this product", Identity: &decided}
	before := testObservation("O-001", c.ID, "2026-01-15", "nessus", "1.0")
	p := Project(c, []*Record{before})
	review := ReviewComponent(c, p, []*Record{before}, nil, nil)
	if review.Todo {
		t.Fatalf("a sighting from before the rejection put it on the to-do list: %#v", review)
	}
	after := testObservation("O-002", c.ID, "2026-03-01", "nessus", "1.0")
	p = Project(c, []*Record{before, after})
	review = ReviewComponent(c, p, []*Record{before, after}, nil, nil)
	if !review.Todo || !slices.Contains(review.Reasons, TodoSeenAgain) {
		t.Fatalf("a later sighting is not on the to-do list: %#v", review)
	}
	if !Matches(c, p, Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "1.0"}) {
		t.Error("the same sighting does not match the rejected component")
	}
	if Matches(c, p, Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "2.0"}) {
		t.Error("a different product version matched the rejected component")
	}
}

// TestNotSeenOnlyAfterACompleteEqualScan checks absence: a filtered scan
// proves nothing, and a complete scan must be later and at least as deep.
func TestNotSeenOnlyAfterACompleteEqualScan(t *testing.T) {
	c := testComponent("C-001")
	seen := testScan("SC-001", "2026-01-01", "complete", 2)
	observation := testObservation("O-001", c.ID, "2026-01-01", "nessus", "1.0")
	observation.Source.ScanID = seen.ID
	filtered := testScan("SC-002", "2026-02-01", "filtered", 3)
	records := []*Record{seen, filtered, observation}
	if NotSeen(c, records, records) {
		t.Fatal("a filtered scan marked the component not seen")
	}
	equal := testScan("SC-003", "2026-03-01", "complete", 2)
	records = append(records, equal)
	if !NotSeen(c, records, records) {
		t.Fatal("a later complete scan of equal depth did not mark it not seen")
	}
	shallow := testScan("SC-004", "2026-04-01", "complete", 1)
	records = []*Record{seen, filtered, observation, shallow}
	if NotSeen(c, records, records) {
		t.Fatal("a shallower complete scan marked the component not seen")
	}
	earlier := testScan("SC-000", "2025-12-01", "complete", 5)
	records = []*Record{seen, observation, earlier}
	if NotSeen(c, records, records) {
		t.Fatal("a complete scan from before the sighting marked it not seen")
	}
}

// TestAssessmentAppliesOnlyToTheSameIdentity makes stale evidence visible as
// stale instead of silently attaching it to a changed component.
func TestAssessmentAppliesOnlyToTheSameIdentity(t *testing.T) {
	c := testComponent("C-001")
	c.Verification = &Verification{State: "verified", At: "2026-02-01", Note: "checked"}
	assessed := Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "1.0"}
	c.Verification.Identity = &assessed
	a := &Record{
		Kind: KindAssessment, SchemaVersion: SchemaVersion, ID: "AS-001", SubjectID: c.ID,
		Assessed: &assessed, Action: "upgrade",
	}
	agree := testObservation("O-001", c.ID, "2026-01-15", "nessus", "1.0")
	p := Project(c, []*Record{agree})
	if !Applies(a, p.Identity) {
		t.Fatal("an assessment of the same identity does not apply")
	}
	review := ReviewComponent(c, p, []*Record{agree}, nil, []*Record{a})
	if review.Assessment == nil {
		t.Fatal("an applicable assessment is missing from review")
	}
	changed := testObservation("O-002", c.ID, "2026-03-01", "nessus", "2.0")
	p = Project(c, []*Record{agree, changed})
	if Applies(a, p.Identity) {
		t.Fatal("an assessment of an old identity still applies")
	}
	review = ReviewComponent(c, p, []*Record{agree, changed}, nil, []*Record{a})
	if review.Assessment != nil {
		t.Fatal("a stale assessment is still shown as applicable")
	}
	if !review.Stale {
		t.Fatal("a non-applicable assessment is not marked stale")
	}
}

// TestNewestApplicableAssessmentIgnoresANewerStaleOne keeps the choice one
// rule: the newest assessment that applies wins even when a newer assessment
// is already stale, and Stale only says no assessment applies.
func TestNewestApplicableAssessmentIgnoresANewerStaleOne(t *testing.T) {
	c := testComponent("C-001")
	agree := testObservation("O-001", c.ID, "2026-01-15", "nessus", "1.0")
	p := Project(c, []*Record{agree})
	current := Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "1.0"}
	stale := Identity{AssetID: c.AssetID, Product: "Apache Tomcat", Version: "2.0"}
	older := &Record{
		Kind: KindAssessment, SchemaVersion: SchemaVersion, ID: "AS-001", SubjectID: c.ID,
		Assessed: &current, Action: "update", AssessedAt: "2026-01-01T10:00:00Z",
	}
	newer := &Record{
		Kind: KindAssessment, SchemaVersion: SchemaVersion, ID: "AS-002", SubjectID: c.ID,
		Assessed: &stale, Action: "upgrade", AssessedAt: "2026-03-01T10:00:00Z",
	}
	list := []*Record{newer, older}
	if got := NewestAssessment(c.ID, list); got == nil || got.ID != "AS-002" {
		t.Fatalf("newest assessment = %#v", got)
	}
	if got := FindAssessment(c.ID, p.Identity, list); got == nil || got.ID != "AS-001" {
		t.Fatalf("newest applicable assessment = %#v", got)
	}
	review := ReviewComponent(c, p, []*Record{agree}, nil, list)
	if review.Assessment == nil || review.Assessment.ID != "AS-001" || review.Stale {
		t.Fatalf("review assessment = %#v stale=%v", review.Assessment, review.Stale)
	}
}

func TestVerificationValidate(t *testing.T) {
	identity := &Identity{Product: "Apache Tomcat"}
	cases := []struct {
		name string
		v    Verification
		ok   bool
	}{
		{"unverified", Verification{State: "unverified"}, true},
		{"unverified with a decided identity", Verification{State: "unverified", Identity: identity}, false},
		{"verified without a date", Verification{State: "verified", Identity: identity}, false},
		{"verified without an identity", Verification{State: "verified", At: "2026-02-01"}, false},
		{"verified", Verification{State: "verified", At: "2026-02-01", Identity: identity}, true},
		{"unknown state", Verification{State: "maybe"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.v.Validate()
			if c.ok && err != nil {
				t.Errorf("Validate = %v, want nil", err)
			}
			if !c.ok && err == nil {
				t.Error("Validate = nil, want an error")
			}
		})
	}
}

func TestIDsAreNotReused(t *testing.T) {
	ids := IDs{}
	ids.Use("A-001")
	ids.Use("A-003")
	if got := ids.Next(KindAsset); got != "A-004" {
		t.Errorf("Next = %q, want A-004", got)
	}
	if got := ids.Next(KindComponent); got != "C-001" {
		t.Errorf("Next component = %q, want C-001", got)
	}
}
