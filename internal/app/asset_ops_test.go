package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyTestdata(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func show(t *testing.T, path, id string) recordView {
	t.Helper()
	got := runInvoke(t, path, "show", id)
	if got.code != 0 {
		t.Fatalf("show %s = %d, %q", id, got.code, got.stderr)
	}
	all := records(t, got.stdout)
	if len(all) != 1 {
		t.Fatalf("show %s printed %d records", id, len(all))
	}
	return all[0]
}

func listOf(t *testing.T, path, kind string) []recordView {
	t.Helper()
	got := runInvoke(t, path, "list", "--kind", kind)
	if got.code != 0 {
		t.Fatalf("list %s = %d, %q", kind, got.code, got.stderr)
	}
	return records(t, got.stdout)
}

func todoIDs(t *testing.T, path string) []string {
	t.Helper()
	got := runInvoke(t, path, "component", "get", "--todo")
	if got.code != 0 {
		t.Fatalf("component get --todo = %d, %q", got.code, got.stderr)
	}
	var ids []string
	for _, rec := range records(t, got.stdout) {
		ids = append(ids, rec.ID)
	}
	return ids
}

// TestMergeAssetsMovesEvidenceAndDecisions merges a source asset into a
// target: the source hostname becomes an alias, services at the same place
// collapse, and components, sightings, verification and rejection move with
// their history intact.
func TestMergeAssetsMovesEvidenceAndDecisions(t *testing.T) {
	path := copyTestdata(t, "merge-split.jsonl")
	if got := todoIDs(t, path); len(got) != 1 || got[0] != "C-004" {
		t.Fatalf("initial to-do = %v, want C-004", got)
	}
	if before := show(t, path, "C-002"); before.Review == nil || len(before.Review.Assessment) == 0 {
		t.Fatalf("the fixture assessment does not apply before the merge: %#v", before.Review)
	}

	got := runInvoke(t, path, "asset", "merge", "A-002", "--into", "A-001")
	if got.code != 0 {
		t.Fatalf("asset merge = %d, %q", got.code, got.stderr)
	}
	merged := records(t, got.stdout)
	if len(merged) != 9 {
		t.Fatalf("merge printed %d records, want the target, 3 components, the kept service and 4 sightings: %s", len(merged), got.stdout)
	}
	if merged[0].Kind != "inventory-asset" || merged[0].ID != "A-001" {
		t.Fatalf("merge did not print the kept asset first: %#v", merged[0])
	}

	asset := show(t, path, "A-001")
	if asset.Hostname != "web01.example.test" || asset.Site != "lab" ||
		!strings.Contains(strings.Join(asset.Aliases, ","), "web02.example.test") ||
		!strings.Contains(strings.Join(asset.Aliases, ","), "old-web02.example.test") {
		t.Fatalf("merged asset = %#v", asset)
	}
	if len(asset.IPs) != 2 || asset.IPs[0] != "192.0.2.10" || asset.IPs[1] != "192.0.2.11" {
		t.Fatalf("merged addresses = %v", asset.IPs)
	}
	if got := runInvoke(t, path, "asset", "get", "A-002"); got.code != 1 {
		t.Fatalf("merged-away asset still exists: %d, %s", got.code, got.stdout)
	}

	services := listOf(t, path, "service")
	if len(services) != 1 || services[0].ID != "SVC-001" || services[0].AssetID != "A-001" ||
		services[0].Notes != "shared port" {
		t.Fatalf("services after merge = %#v", services)
	}
	components := listOf(t, path, "component")
	if len(components) != 4 {
		t.Fatalf("components after merge = %d, want 4", len(components))
	}
	observations := listOf(t, path, "observation")
	if len(observations) != 5 {
		t.Fatalf("observations after merge = %d, want 5", len(observations))
	}
	for _, o := range observations {
		if o.AssetID != "A-001" {
			t.Errorf("%s stayed on %s after the merge", o.ID, o.AssetID)
		}
		if o.ID != "O-003" && o.ServiceID != "SVC-001" {
			t.Errorf("%s stayed at service %s after the merge", o.ID, o.ServiceID)
		}
	}

	// A component already on the target keeps its decision untouched.
	c1 := show(t, path, "C-001")
	if c1.Review == nil || c1.Review.Todo || c1.Identity.AssetID != "A-001" ||
		c1.Verification == nil || c1.Verification.State != "verified" {
		t.Fatalf("the target's own component changed: %#v, %#v", c1.Identity, c1.Review)
	}

	// The frozen decision is history: it still names the place that was
	// decided, so a verified component moves to the to-do list and a rejected
	// one stays rejected until a later sighting.
	c2 := show(t, path, "C-002")
	if c2.Identity == nil || c2.Identity.AssetID != "A-001" || c2.Identity.ServiceID != "SVC-001" {
		t.Fatalf("C-002 current identity = %#v", c2.Identity)
	}
	if c2.Verification == nil || c2.Verification.State != "verified" ||
		c2.Verification.Identity == nil || c2.Verification.Identity.AssetID != "A-002" ||
		c2.Verification.Identity.ServiceID != "SVC-002" {
		t.Fatalf("C-002 verification was rewritten: %#v", c2.Verification)
	}
	if c2.Review == nil || !c2.Review.Todo || !strings.Contains(strings.Join(c2.Review.Reasons, ","), "verified identity changed") {
		t.Fatalf("moved verification = %#v", c2.Review)
	}
	if !c2.Review.NotSeen {
		t.Error("the later complete scan no longer marks C-002 not seen")
	}
	if len(c2.Review.Assessment) != 0 {
		t.Error("an assessment of the old place still applies after the merge")
	}

	c3 := show(t, path, "C-003")
	if c3.Verification == nil || c3.Verification.State != "rejected" ||
		c3.Verification.At != "2026-02-10" || c3.Identity.AssetID != "A-001" {
		t.Fatalf("C-003 = %#v, %#v", c3.Identity, c3.Verification)
	}
	if c3.Review == nil || c3.Review.Todo {
		t.Fatalf("moving a rejected component put it back on the to-do list: %#v", c3.Review)
	}

	c4 := show(t, path, "C-004")
	if c4.Identity == nil || c4.Identity.Version != "4.0" {
		t.Fatalf("C-004 identity = %#v", c4.Identity)
	}
	if c4.Review == nil || !c4.Review.Todo || len(c4.Review.Conflicts) != 1 ||
		c4.Review.Conflicts[0].Member != "version" {
		t.Fatalf("C-004 conflict did not survive the merge: %#v", c4.Review)
	}
	if got := todoIDs(t, path); len(got) != 2 || got[0] != "C-002" || got[1] != "C-004" {
		t.Fatalf("to-do after merge = %v, want C-002 and C-004", got)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{`"id":"A-002"`, `"id":"SVC-002"`} {
		if strings.Contains(string(data), gone) {
			t.Errorf("%s is still stored", gone)
		}
	}
}

// TestSplitAssetsMovesComponentsAndObservations splits twice from the same
// asset. A service shared with a component that stays is copied; a service
// nobody else uses moves with its component.
func TestSplitAssetsMovesComponentsAndObservations(t *testing.T) {
	path := copyTestdata(t, "merge-split.jsonl")

	got := runInvoke(t, path, "asset", "split", "A-002", "C-002",
		"--hostname", "web03.example.test", "--ip", "192.0.2.12", "--site", "lab")
	if got.code != 0 {
		t.Fatalf("first split = %d, %q", got.code, got.stderr)
	}
	first := records(t, got.stdout)
	if len(first) == 0 || first[0].Kind != "inventory-asset" || first[0].ID != "A-003" ||
		first[0].Hostname != "web03.example.test" {
		t.Fatalf("first split output = %#v", first)
	}
	c2 := show(t, path, "C-002")
	if c2.Identity.AssetID != "A-003" || c2.Identity.ServiceID != "SVC-003" {
		t.Fatalf("C-002 after first split = %#v", c2.Identity)
	}
	if c2.Verification.State != "verified" || c2.Verification.Identity.AssetID != "A-002" ||
		c2.Verification.Identity.ServiceID != "SVC-002" ||
		c2.Review == nil || !c2.Review.Todo {
		t.Fatalf("C-002 decision after split = %#v, %#v", c2.Verification, c2.Review)
	}
	o2 := show(t, path, "O-002")
	if o2.AssetID != "A-003" || o2.ServiceID != "SVC-003" {
		t.Fatalf("O-002 after split = %#v", o2)
	}
	o4 := show(t, path, "O-004")
	if o4.AssetID != "A-002" || o4.ServiceID != "SVC-002" {
		t.Fatalf("O-004 moved with the wrong component: %#v", o4)
	}
	services := listOf(t, path, "service")
	if len(services) != 3 {
		t.Fatalf("services after first split = %d, want 3", len(services))
	}
	if svc := show(t, path, "SVC-002"); svc.AssetID != "A-002" {
		t.Fatalf("shared service left its asset: %#v", svc)
	}
	if got := todoIDs(t, path); len(got) != 2 || got[0] != "C-002" || got[1] != "C-004" {
		t.Fatalf("to-do after first split = %v", got)
	}

	got = runInvoke(t, path, "asset", "split", "A-002", "C-003",
		"--hostname", "web04.example.test", "--ip", "192.0.2.13")
	if got.code != 0 {
		t.Fatalf("second split = %d, %q", got.code, got.stderr)
	}
	second := records(t, got.stdout)
	if len(second) == 0 || second[0].ID != "A-004" || second[0].Hostname != "web04.example.test" {
		t.Fatalf("second split output = %#v", second)
	}
	c3 := show(t, path, "C-003")
	if c3.Identity.AssetID != "A-004" || c3.Review == nil || c3.Review.Todo {
		t.Fatalf("rejected component after split = %#v, %#v", c3.Identity, c3.Review)
	}
	if o3 := show(t, path, "O-003"); o3.AssetID != "A-004" {
		t.Fatalf("O-003 after split = %#v", o3)
	}
	if got := todoIDs(t, path); len(got) != 2 || got[0] != "C-002" || got[1] != "C-004" {
		t.Fatalf("to-do after second split = %v", got)
	}

	var assetIDs []string
	for _, a := range listOf(t, path, "asset") {
		assetIDs = append(assetIDs, a.ID)
	}
	if strings.Join(assetIDs, ",") != "A-001,A-002,A-003,A-004" {
		t.Fatalf("asset IDs after repeated splits = %v", assetIDs)
	}
	if got := runInvoke(t, path, "asset", "get", "A-002"); got.code != 0 {
		t.Fatalf("the source asset disappeared after a split: %d, %q", got.code, got.stderr)
	}
	c4 := show(t, path, "C-004")
	if c4.Identity.AssetID != "A-002" || len(c4.Review.Conflicts) != 1 {
		t.Fatalf("C-004 after the splits = %#v, %#v", c4.Identity, c4.Review)
	}
}

// TestSplitMovesAServiceNobodyElseUses checks that splitting every component
// at a service moves the service with them instead of leaving it behind.
func TestSplitMovesAServiceNobodyElseUses(t *testing.T) {
	path := copyTestdata(t, "merge-split.jsonl")
	got := runInvoke(t, path, "asset", "split", "A-002", "C-002", "C-004",
		"--hostname", "web03.example.test")
	if got.code != 0 {
		t.Fatalf("split = %d, %q", got.code, got.stderr)
	}
	service := show(t, path, "SVC-002")
	if service.AssetID != "A-003" {
		t.Fatalf("SVC-002 stayed on %s, want the new asset A-003", service.AssetID)
	}
	if c2 := show(t, path, "C-002"); c2.Identity.ServiceID != "SVC-002" {
		t.Fatalf("C-002 was given a copy instead of the moved service: %#v", c2.Identity)
	}
	for _, id := range []string{"O-004", "O-005"} {
		if o := show(t, path, id); o.AssetID != "A-003" || o.ServiceID != "SVC-002" {
			t.Errorf("%s = %#v, want A-003 at SVC-002", id, o)
		}
	}
	if c4 := show(t, path, "C-004"); c4.Identity.AssetID != "A-003" ||
		c4.Review == nil || len(c4.Review.Conflicts) != 1 {
		t.Fatalf("C-004 after moving with its service = %#v, %#v", c4.Identity, c4.Review)
	}
	if got := todoIDs(t, path); len(got) != 2 || got[0] != "C-002" || got[1] != "C-004" {
		t.Fatalf("to-do after service move = %v", got)
	}
}

// TestMergeAndSplitBadInputWritesNothing checks that every refused merge or
// split leaves the file exactly as it was.
func TestMergeAndSplitBadInputWritesNothing(t *testing.T) {
	path := copyTestdata(t, "merge-split.jsonl")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"asset", "merge", "A-002"}, 2, "--into"},
		{[]string{"asset", "merge", "A-002", "--into", "A-999"}, 1, "no asset A-999"},
		{[]string{"asset", "merge", "A-001", "--into", "A-001"}, 2, "two different"},
		{[]string{"asset", "merge", "A-999", "--into", "A-001"}, 1, "no asset A-999"},
		{[]string{"asset", "split", "A-002", "C-001", "--hostname", "web03.example.test"}, 1, "not A-002"},
		{[]string{"asset", "split", "A-002", "C-999", "--hostname", "web03.example.test"}, 1, "no component C-999"},
		{[]string{"asset", "split", "A-002", "C-002"}, 2, "needs a name"},
		{[]string{"asset", "split", "A-999", "C-002", "--hostname", "web03.example.test"}, 1, "no asset A-999"},
	}
	for _, c := range cases {
		got := runInvoke(t, path, c.args...)
		if got.code != c.code || !strings.Contains(got.stderr, c.want) {
			t.Errorf("%v = %d, %q; want %d and %q", c.args, got.code, got.stderr, c.code, c.want)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Fatalf("%v changed the inventory", c.args)
		}
	}
}

func staleRev(rev string) string {
	if rev == "" {
		return "0000000000000000"
	}
	if rev[0] == '0' {
		return "1" + rev[1:]
	}
	return "0" + rev[1:]
}

// TestMergeAndSplitRequireTheReadRevision checks the multi-record guard the
// TUI uses: a preview that saw an older source, target or component refuses
// with exit 3 and leaves the file exactly as it was.
func TestMergeAndSplitRequireTheReadRevision(t *testing.T) {
	path := copyTestdata(t, "merge-split.jsonl")
	source := show(t, path, "A-002")
	target := show(t, path, "A-001")
	component := show(t, path, "C-002")
	if source.Rev == "" || target.Rev == "" || component.Rev == "" {
		t.Fatal("fixture records have no revisions")
	}

	got := runInvoke(t, path, "asset", "merge", "A-002", "--into", "A-001",
		"--if-rev", "A-002="+staleRev(source.Rev), "--if-rev", "A-001="+target.Rev)
	if got.code != 3 || !strings.Contains(got.stderr, "A-002 changed since it was read") {
		t.Fatalf("stale merge source = %d, %q; want exit 3", got.code, got.stderr)
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got = runInvoke(t, path, "asset", "merge", "A-002", "--into", "A-001",
		"--if-rev", "A-002="+source.Rev, "--if-rev", "A-001="+target.Rev,
		"--if-rev", "C-002="+staleRev(component.Rev))
	if got.code != 3 || !strings.Contains(got.stderr, "C-002 changed since it was read") {
		t.Fatalf("stale merge component = %d, %q; want exit 3", got.code, got.stderr)
	}
	got = runInvoke(t, path, "asset", "split", "A-002", "C-002",
		"--hostname", "web03.example.test",
		"--if-rev", "A-002="+source.Rev, "--if-rev", "C-002="+staleRev(component.Rev))
	if got.code != 3 || !strings.Contains(got.stderr, "C-002 changed since it was read") {
		t.Fatalf("stale split component = %d, %q; want exit 3", got.code, got.stderr)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a stale revision changed the inventory")
	}

	got = runInvoke(t, path, "asset", "merge", "A-002", "--into", "A-001",
		"--if-rev", "A-002="+source.Rev, "--if-rev", "A-001="+target.Rev)
	if got.code != 0 {
		t.Fatalf("merge with the read revisions = %d, %q", got.code, got.stderr)
	}
}

func TestMergeAndSplitRevisionGuardUsage(t *testing.T) {
	path := copyTestdata(t, "merge-split.jsonl")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"asset", "merge", "A-002", "--into", "A-001", "--if-rev", "broken"},
		{"asset", "split", "A-002", "C-002", "--hostname", "web03.example.test", "--if-rev", "=1"},
	} {
		got := runInvoke(t, path, args...)
		if got.code != 2 || !strings.Contains(got.stderr, "ID=REV") {
			t.Errorf("%v = %d, %q; want a usage error", args, got.code, got.stderr)
		}
	}
	got := runInvoke(t, path, "asset", "merge", "A-002", "--into", "A-001", "--if-rev", "A-999=123")
	if got.code != 3 || !strings.Contains(got.stderr, "A-999 is not here any more") {
		t.Fatalf("missing guarded record = %d, %q; want exit 3", got.code, got.stderr)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused merge or split changed the inventory")
	}
}
