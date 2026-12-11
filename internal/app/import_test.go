package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// importFixture runs import on one hand-written fixture, as if the user had
// named the scan it came from.
func importFixture(t *testing.T, inventory, name string, args ...string) result {
	t.Helper()
	args = append([]string{"import", "--scan", name}, args...)
	args = append(args, filepath.Join("..", "..", "testdata", "import", name+".jsonl"))
	return runInvoke(t, inventory, args...)
}

func mustImportFixture(t *testing.T, inventory, name string, args ...string) result {
	t.Helper()
	got := importFixture(t, inventory, name, args...)
	if got.code != 0 {
		t.Fatalf("import %s = %d, %q\n%s", name, got.code, got.stderr, got.stdout)
	}
	return got
}

func newInventory(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	return path
}

func kindRecords(t *testing.T, inventory, kind string) []recordView {
	t.Helper()
	got := runInvoke(t, inventory, "list", "--kind", kind)
	if got.code != 0 {
		t.Fatalf("list %s = %d, %q", kind, got.code, got.stderr)
	}
	return records(t, got.stdout)
}

func byHostname(list []recordView, name string) *recordView {
	for i := range list {
		for _, host := range append(append([]string{list[i].Hostname}, list[i].Aliases...), list[i].IPs...) {
			if strings.EqualFold(host, name) {
				return &list[i]
			}
		}
	}
	return nil
}

func byID(list []recordView, id string) *recordView {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// TestImportSharedRecordsAndScope checks that shared hosts, components,
// services and observations become one asset, its parts and its sightings,
// and that a scope row seeds an asset and stays as its provenance.
func TestImportSharedRecordsAndScope(t *testing.T) {
	inventory := newInventory(t)

	scope := mustImportFixture(t, inventory, "scope")
	views := records(t, scope.stdout)
	assetsSeeded, warnings := 0, 0
	for _, v := range views {
		switch v.Kind {
		case "inventory-asset":
			assetsSeeded++
		case "problem":
			warnings++
		default:
			t.Errorf("scope seeded %s, want an asset or a warning", v.Kind)
		}
	}
	if assetsSeeded != 2 || warnings != 1 {
		t.Fatalf("scope output = %d assets and %d warnings, want two and one: %s", assetsSeeded, warnings, scope.stdout)
	}

	got := mustImportFixture(t, inventory, "scan-newer")
	scan := records(t, got.stdout)[0]
	if scan.Kind != "inventory-scan" || scan.File != "scan-newer" || scan.Scanner != "nessus" ||
		scan.Seen != "2026-02-10" || scan.Coverage != "complete" || scan.Depth != 1 || scan.Hosts != 1 {
		t.Fatalf("scan record = %#v", scan)
	}
	components := kindRecords(t, inventory, "inventory-component")
	if len(components) != 2 {
		t.Fatalf("components = %d, want an OS and software: %#v", len(components), components)
	}
	tomcat := records(t, mustRun(t, inventory, "component", "get", "C-002").stdout)[0]
	if tomcat.Type != "software" || tomcat.Identity == nil ||
		tomcat.Identity.Version != "8.5.63" || tomcat.Identity.CPE != "cpe:/a:apache:tomcat" {
		t.Fatalf("tomcat component = %#v", tomcat)
	}
	if tomcat.Verification == nil || tomcat.Verification.State != "unverified" ||
		tomcat.Review == nil || !tomcat.Review.Todo {
		t.Fatalf("a scan component must start unverified: %#v", tomcat)
	}
	assets := kindRecords(t, inventory, "inventory-asset")
	web01 := byHostname(assets, "web01.example.test")
	if web01 == nil || len(web01.IPs) != 1 || web01.IPs[0] != "192.0.2.10" ||
		len(web01.MACs) != 1 || len(web01.Scope) != 1 || web01.Scope[0].ID != "S-12" ||
		web01.Scope[0].Port != 443 || web01.Scope[0].Protocol != "tcp" {
		t.Fatalf("web01 = %#v", web01)
	}
	if byHostname(assets, "192.0.2.40") == nil {
		t.Fatalf("the scope address did not seed an asset: %#v", assets)
	}
	for _, a := range assets {
		for _, e := range a.Scope {
			if e.Host == "10.0.1.0/24" {
				t.Fatalf("a range scope row became an asset entry: %#v", a)
			}
		}
	}

	services := kindRecords(t, inventory, "inventory-service")
	if len(services) != 1 || services[0].Port != 8080 || services[0].Protocol != "tcp" || services[0].Name != "http-alt" {
		t.Fatalf("services = %#v", services)
	}

	observations := kindRecords(t, inventory, "inventory-observation")
	if len(observations) != 3 {
		t.Fatalf("observations = %d, want OS, software and one claim: %#v", len(observations), observations)
	}
	var claim *recordView
	for i := range observations {
		o := &observations[i]
		if o.Fingerprint == "" || o.Source == nil || o.Source.Type != "nessus" || o.Source.ScanID != scan.ID {
			t.Errorf("observation provenance = %#v", o)
		}
		if o.Claim != nil {
			claim = o
		}
	}
	if claim == nil || claim.Claim.CheckID != "plugin-1234" || claim.Claim.CVE[0] != "CVE-2026-0001" ||
		claim.Claim.Product != "Apache Tomcat" || claim.Claim.FixedVersion != "8.5.64" ||
		claim.ComponentID != "C-002" || claim.AssetID != web01.ID {
		t.Fatalf("claim = %#v", claim)
	}
}

// TestImportHardwareAndServicePlace checks an IP-only host, its hardware and
// a software component whose place is a service rather than a path.
func TestImportHardwareAndServicePlace(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-device")

	assets := kindRecords(t, inventory, "inventory-asset")
	if len(assets) != 1 || assets[0].Hostname != "" || len(assets[0].IPs) != 1 ||
		assets[0].IPs[0] != "192.0.2.1" || assets[0].Type != "network-device" {
		t.Fatalf("IP-only asset = %#v", assets)
	}
	services := kindRecords(t, inventory, "inventory-service")
	if len(services) != 1 || services[0].Port != 443 || services[0].Name != "https" {
		t.Fatalf("service = %#v", services)
	}
	components := kindRecords(t, inventory, "inventory-component")
	if len(components) != 3 {
		t.Fatalf("components = %#v", components)
	}
	software := byID(components, "C-003")
	if software == nil || software.ServiceID != services[0].ID || software.Path != "" {
		t.Fatalf("software place = %#v, want the service", software)
	}
	if got := len(kindRecords(t, inventory, "inventory-observation")); got != 3 {
		t.Fatalf("observations = %d, want OS, hardware and software", got)
	}
}

// TestImportIsIdempotent checks that importing the same scan or scope file
// twice appends no sighting, component, service or scope entry twice.
func TestImportIsIdempotent(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scope")
	mustImportFixture(t, inventory, "scan-newer")

	counts := func() map[string]int {
		out := map[string]int{}
		for _, kind := range []string{"inventory-scan", "inventory-asset", "inventory-component", "inventory-service", "inventory-observation"} {
			out[kind] = len(kindRecords(t, inventory, kind))
		}
		return out
	}
	mustRun(t, inventory, "component", "verify", "C-002", "--note", "checked the installed version")
	before := counts()

	second := mustImportFixture(t, inventory, "scan-newer")
	if strings.Contains(second.stdout, `"kind":"inventory-observation"`) ||
		strings.Contains(second.stdout, `"kind":"inventory-component"`) {
		t.Fatalf("a repeat import printed changed parts: %s", second.stdout)
	}
	mustImportFixture(t, inventory, "scope")
	after := counts()
	for kind, n := range before {
		if after[kind] != n {
			t.Errorf("%s = %d after a repeat import, want %d", kind, after[kind], n)
		}
	}
	web01 := byHostname(kindRecords(t, inventory, "inventory-asset"), "web01.example.test")
	if web01 == nil || len(web01.Scope) != 1 {
		t.Fatalf("repeat scope rows were duplicated: %#v", web01)
	}
	verified := records(t, mustRun(t, inventory, "component", "get", "C-002").stdout)[0]
	if verified.Verification == nil || verified.Verification.State != "verified" ||
		verified.Verification.Note != "checked the installed version" {
		t.Fatalf("a repeat import changed the verification: %#v", verified.Verification)
	}
}

// TestImportKeepsVerificationAndOverride checks that an import appends a
// sighting but never changes the person's verification or correction.
func TestImportKeepsVerificationAndOverride(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustRun(t, inventory, "component", "set", "C-002", "version", "8.5.62")
	mustRun(t, inventory, "component", "verify", "C-002", "--note", "checked the installed version")
	verified := records(t, mustRun(t, inventory, "component", "get", "C-002").stdout)[0]
	if verified.Identity.Version != "8.5.62" || verified.Verification.Identity.Version != "8.5.62" {
		t.Fatalf("hand correction was not verified: %#v", verified)
	}
	mustImportFixture(t, inventory, "scan-other-scanner")
	after := records(t, mustRun(t, inventory, "component", "get", "C-002").stdout)[0]
	if after.Identity.Version != "8.5.62" || after.Overrides["version"] != "8.5.62" {
		t.Fatalf("import changed the override: %#v", after)
	}
	if after.Verification.State != "verified" || after.Verification.Identity.Version != "8.5.62" ||
		after.Verification.Note != "checked the installed version" {
		t.Fatalf("import changed the verification: %#v", after.Verification)
	}
}

// TestImportJoinsAssetsAndResultsForOneScan checks that two invocations for
// one scan, assets and then claims, append to one scan record.
func TestImportJoinsAssetsAndResultsForOneScan(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	if got := len(kindRecords(t, inventory, "inventory-scan")); got != 1 {
		t.Fatalf("scans = %d, want one", got)
	}
	got := runInvoke(t, inventory, "import", "--scan", "scan-newer", "--seen", "2026-02-10",
		filepath.Join("..", "..", "testdata", "import", "claims-only.jsonl"))
	if got.code != 0 {
		t.Fatalf("claims import = %d, %q\n%s", got.code, got.stderr, got.stdout)
	}
	scans := kindRecords(t, inventory, "inventory-scan")
	if len(scans) != 1 {
		t.Fatalf("a claims-only import made a second scan: %#v", scans)
	}
	claims := 0
	for _, o := range kindRecords(t, inventory, "inventory-observation") {
		if o.Claim != nil && o.Claim.CheckID == "plugin-9999" {
			claims++
		}
	}
	if claims != 1 {
		t.Fatalf("the later claim was not appended to the scan: %d", claims)
	}
}

// TestImportResultsBeforeAssets checks that a scan first seen through results
// is filled in, not duplicated, when its assets arrive later.
func TestImportResultsBeforeAssets(t *testing.T) {
	inventory := newInventory(t)
	got := runInvoke(t, inventory, "import", "--scan", "scan.nessus", "--seen", "2026-02-10",
		filepath.Join("..", "..", "testdata", "import", "claims-only.jsonl"))
	if got.code != 0 {
		t.Fatalf("claims import = %d, %q\n%s", got.code, got.stderr, got.stdout)
	}
	scan := kindRecords(t, inventory, "inventory-scan")[0]
	if scan.Hosts != 0 || len(scan.Started) != len("2026-02-10") {
		t.Fatalf("results-only scan = %#v", scan)
	}
	mustImportFixture(t, inventory, "scan-newer", "--scan", "scan.nessus")
	scans := kindRecords(t, inventory, "inventory-scan")
	if len(scans) != 1 {
		t.Fatalf("assets made a second scan: %#v", scans)
	}
	if scans[0].Hosts != 1 || scans[0].Started != "2026-02-10T10:00:00Z" ||
		scans[0].Ended != "2026-02-10T10:00:00Z" {
		t.Fatalf("scan metadata was not filled in: %#v", scans[0])
	}
	if got := len(kindRecords(t, inventory, "inventory-observation")); got != 4 {
		t.Fatalf("observations = %d, want the claim plus three asset sightings", got)
	}
}

// TestImportOlderScanImportedLate checks that source dates, not arrival
// order, decide the current value, and that both sightings survive.
func TestImportOlderScanImportedLate(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustImportFixture(t, inventory, "scan-older")

	got := runInvoke(t, inventory, "component", "get", "C-002")
	view := records(t, got.stdout)[0]
	if view.Identity == nil || view.Identity.Version != "8.5.63" {
		t.Fatalf("the older scan became current: %#v", view.Identity)
	}
	if view.Review == nil || len(view.Review.Conflicts) == 0 {
		t.Fatalf("the two versions are not reported as a disagreement: %#v", view.Review)
	}
	observed := kindRecords(t, inventory, "inventory-observation")
	var versions []string
	for _, o := range observed {
		if o.ComponentID == "C-002" && o.Claim == nil && o.Identity != nil && o.Seen != "" {
			versions = append(versions, o.Seen+":"+o.Identity.Version)
		}
	}
	slices.Sort(versions)
	want := []string{"2026-01-10:8.5.62", "2026-02-10:8.5.63"}
	if !slices.Equal(versions, want) {
		t.Fatalf("sightings = %v, want %v", versions, want)
	}
}

// TestImportTwoScannersDisagree checks that both scanners' evidence stays,
// the newest value is deterministic and a verification keeps its own identity.
func TestImportTwoScannersDisagree(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustRun(t, inventory, "component", "verify", "C-002", "--note", "checked the installed version")
	mustImportFixture(t, inventory, "scan-other-scanner")

	got := runInvoke(t, inventory, "component", "get", "C-002")
	view := records(t, got.stdout)[0]
	if view.Identity == nil || view.Identity.Version != "8.5.64" {
		t.Fatalf("the newest scanner value is not current: %#v", view.Identity)
	}
	if view.Verification == nil || view.Verification.State != "verified" ||
		view.Verification.Identity == nil || view.Verification.Identity.Version != "8.5.63" {
		t.Fatalf("the verification was rewritten: %#v", view.Verification)
	}
	if view.Review == nil || !view.Review.Todo ||
		!slices.Contains(view.Review.Reasons, "verified identity changed") ||
		!slices.Contains(view.Review.Reasons, "sources disagree") {
		t.Fatalf("review after a disagreeing scanner = %#v", view.Review)
	}
	var scanners []string
	for _, o := range kindRecords(t, inventory, "inventory-observation") {
		if o.ComponentID == "C-002" && o.Claim == nil {
			scanners = append(scanners, o.Source.Type)
		}
	}
	slices.Sort(scanners)
	if !slices.Equal(scanners, []string{"nessus", "nmap"}) {
		t.Fatalf("component sightings = %v, want both scanners'", scanners)
	}
}

// TestImportReusedAddress checks that an address seen with another MAC and
// another full name is a second asset, not the first one changed.
func TestImportReusedAddress(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustImportFixture(t, inventory, "scan-reused-address")

	assets := kindRecords(t, inventory, "inventory-asset")
	if len(assets) != 2 {
		t.Fatalf("assets = %d, want two machines sharing an address: %#v", len(assets), assets)
	}
	web01 := byHostname(assets, "web01.example.test")
	db01 := byHostname(assets, "db01.example.test")
	if web01 == nil || db01 == nil || web01.ID == db01.ID {
		t.Fatalf("reused address merged two machines: %#v", assets)
	}
	if !slices.Contains(web01.IPs, "192.0.2.10") || !slices.Contains(db01.IPs, "192.0.2.10") {
		t.Fatalf("the address evidence was lost: %#v", assets)
	}
	for _, c := range kindRecords(t, inventory, "inventory-component") {
		if c.Product == "PostgreSQL" && c.AssetID != db01.ID {
			t.Errorf("PostgreSQL belongs to %s, not %s", c.AssetID, db01.ID)
		}
	}
}

// TestImportFilteredScanDoesNotProveAbsence checks the ADR's rule: only a
// later complete scan of equal or greater depth marks a component not seen.
func TestImportFilteredScanDoesNotProveAbsence(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")

	review := func() review {
		got := runInvoke(t, inventory, "component", "get", "C-002")
		if got.code != 0 {
			t.Fatalf("component get = %d, %q", got.code, got.stderr)
		}
		return *records(t, got.stdout)[0].Review
	}
	mustImportFixture(t, inventory, "scan-filtered", "--coverage", "filtered")
	if review().NotSeen {
		t.Fatal("a filtered scan proved absence")
	}
	mustImportFixture(t, inventory, "scan-complete-missing", "--coverage", "complete")
	if !review().NotSeen {
		t.Fatal("a later complete scan of equal depth did not mark the component not seen")
	}
}

// TestImportKeepsRejection checks that a rejected component is reused by its
// later sighting, not recreated, and goes back on the to-do list.
func TestImportKeepsRejection(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustRun(t, inventory, "component", "reject", "C-002", "--note", "wrong product for this host")
	components := len(kindRecords(t, inventory, "inventory-component"))

	mustImportFixture(t, inventory, "scan-after-rejection")
	if got := len(kindRecords(t, inventory, "inventory-component")); got != components+1 {
		t.Fatalf("components = %d after a later scan, want one more for the new product only: got %d", got, components)
	}
	got := runInvoke(t, inventory, "component", "get", "C-002")
	view := records(t, got.stdout)[0]
	if view.Verification == nil || view.Verification.State != "rejected" ||
		view.Verification.Note != "wrong product for this host" {
		t.Fatalf("rejection was rewritten: %#v", view.Verification)
	}
	if view.Review == nil || !view.Review.Todo || !slices.Contains(view.Review.Reasons, "rejected and seen again") {
		t.Fatalf("a later sighting did not return the rejection to the to-do list: %#v", view.Review)
	}
}

// TestImportUpstreamProblemsAreAtomic checks that an upstream error changes
// nothing, is passed on, and that a warning alone does not stop the import.
func TestImportUpstreamProblemsAreAtomic(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}

	got := importFixture(t, inventory, "upstream-error")
	if got.code != 1 {
		t.Fatalf("upstream error = %d, want 1", got.code)
	}
	if !strings.Contains(got.stdout, `"level":"error"`) || !strings.Contains(got.stdout, `"command":"scanparse"`) {
		t.Fatalf("the upstream error record was not passed on: %s", got.stdout)
	}
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("an upstream error changed the inventory")
	}

	got = importFixture(t, inventory, "upstream-warning")
	if got.code != 0 {
		t.Fatalf("upstream warning = %d, %q", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, `"level":"warning"`) || !strings.Contains(got.stdout, `"hostname":"web02.example.test"`) {
		t.Fatalf("warning was not passed on or the good host was lost: %s", got.stdout)
	}

	before, err = os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	got = importFixture(t, inventory, "bad-records")
	if got.code != 1 {
		t.Fatalf("bad records = %d, want 1", got.code)
	}
	problems := 0
	for _, line := range strings.Split(strings.TrimSpace(got.stdout), "\n") {
		if strings.Contains(line, `"kind":"problem"`) {
			problems++
		}
	}
	if problems != 3 {
		t.Fatalf("bad records produced %d problems, want 3: %s", problems, got.stdout)
	}
	after, err = os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a bad input line changed the inventory")
	}
}

// TestImportScopeProvenanceIsStable checks that a reissued scope ID updates
// the row's provenance instead of adding a second row.
func TestImportScopeProvenanceIsStable(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scope")
	rewritten := filepath.Join(t.TempDir(), "scope.jsonl")
	data := `{"kind":"scope","schema_version":3,"id":"S-99","host":"web01.example.test","port":443,"protocol":"tcp"}` + "\n"
	if err := os.WriteFile(rewritten, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, inventory, "import", "--scan", "scope", rewritten)
	if got.code != 0 {
		t.Fatalf("scope rewrite = %d, %q", got.code, got.stderr)
	}
	web01 := byHostname(kindRecords(t, inventory, "inventory-asset"), "web01.example.test")
	if web01 == nil || len(web01.Scope) != 1 || web01.Scope[0].ID != "S-99" {
		t.Fatalf("scope entry = %#v, want one row with the new ID", web01)
	}
}

// TestImportUsageAndInputErrors checks the usage and identity rules.
func TestImportUsageAndInputErrors(t *testing.T) {
	inventory := newInventory(t)

	if got := runInvoke(t, inventory, "import", "--coverage", "sideways", "x.jsonl"); got.code != 2 {
		t.Fatalf("bad coverage = %d, want 2", got.code)
	}
	if got := runInvoke(t, inventory, "import", "--depth", "-1", "x.jsonl"); got.code != 2 {
		t.Fatalf("bad depth = %d, want 2", got.code)
	}
	if got := runInvoke(t, inventory, "import", "--seen", "yesterday", "x.jsonl"); got.code != 2 {
		t.Fatalf("bad date = %d, want 2", got.code)
	}
	if got := runInvoke(t, inventory, "import", "no-such-file.jsonl"); got.code != 1 {
		t.Fatalf("missing input = %d, want 1", got.code)
	}

	empty := filepath.Join(t.TempDir(), "empty.jsonl")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runInvoke(t, inventory, "import", empty); got.code != 1 ||
		!strings.Contains(got.stderr, "no host, component, service, observation, scope, assessment or resolution") {
		t.Fatalf("empty input = %d, %q", got.code, got.stderr)
	}

	noDate := filepath.Join(t.TempDir(), "no-date.jsonl")
	data := `{"kind":"host","hostname":"nodate.example.test","scanner":"nessus","schema_version":1}` + "\n"
	if err := os.WriteFile(noDate, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runInvoke(t, inventory, "import", noDate); got.code != 1 ||
		!strings.Contains(got.stderr, "--seen") {
		t.Fatalf("no date = %d, %q", got.code, got.stderr)
	}
	if got := runInvoke(t, inventory, "import", "--seen", "2026-02-14", "--scanner", "nessus", noDate); got.code != 0 {
		t.Fatalf("--seen did not supply a date = %d, %q", got.code, got.stderr)
	}

	mixed := filepath.Join(t.TempDir(), "mixed.jsonl")
	data = `{"kind":"host","hostname":"one.example.test","scanner":"nessus","observed_at":"2026-02-14T10:00:00Z","schema_version":1}` + "\n" +
		`{"kind":"host","hostname":"two.example.test","scanner":"nmap","observed_at":"2026-02-14T10:00:00Z","schema_version":1}` + "\n"
	if err := os.WriteFile(mixed, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runInvoke(t, inventory, "import", mixed); got.code != 1 ||
		!strings.Contains(got.stderr, "one scanner at a time") {
		t.Fatalf("mixed scanners = %d, %q", got.code, got.stderr)
	}
}

type assessmentView struct {
	Kind          string   `json:"kind"`
	SchemaVersion int      `json:"schema_version"`
	ID            string   `json:"id"`
	SubjectID     string   `json:"subject_id"`
	Outdated      string   `json:"outdated"`
	Unsupported   string   `json:"unsupported"`
	Action        string   `json:"action"`
	Latest        string   `json:"latest"`
	Reasons       []string `json:"reasons"`
	AssessedAt    string   `json:"assessed_at"`
	Assessed      identity `json:"assessed"`
	Asset         *struct {
		ID        string   `json:"id"`
		ServiceID string   `json:"service_id"`
		Hostname  string   `json:"hostname"`
		IPs       []string `json:"ips"`
	} `json:"asset"`
	Evidence *struct {
		Observations []struct {
			Kind          string `json:"kind"`
			CheckID       string `json:"check_id"`
			ComponentID   string `json:"component_id"`
			ObservationID string `json:"observation_id"`
			Product       struct {
				Name         string `json:"name"`
				FixedVersion string `json:"fixed_version"`
			} `json:"product"`
		} `json:"observations"`
	} `json:"evidence"`
	Support *struct {
		Phase        string `json:"phase"`
		Ends         string `json:"ends"`
		Extended     string `json:"extended"`
		ExtendedEnds string `json:"extended_ends"`
	} `json:"support"`
	Vulnx *struct {
		CheckedAt      string   `json:"checked_at"`
		CPE            string   `json:"cpe"`
		Status         string   `json:"status"`
		Seen           string   `json:"seen"`
		Total          int      `json:"total"`
		Undetermined   int      `json:"undetermined"`
		WorstSeverity  string   `json:"worst_severity"`
		KnownExploited []string `json:"known_exploited"`
		FixedVersion   string   `json:"fixed_version"`
		Top            []struct {
			ID string `json:"id"`
		} `json:"top"`
		Error string `json:"error"`
	} `json:"vulnx"`
}

// TestImportAssetcycleAssessment maps the checker's own kind onto the
// inventory's assessment kind, keeping the judged identity and attaching it
// to the assetlist component named by subject_id.
func TestImportAssetcycleAssessment(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")

	got := mustImportFixture(t, inventory, "assessment")
	var stored assessmentView
	for _, line := range strings.Split(strings.TrimSpace(got.stdout), "\n") {
		var head struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &head); err != nil {
			t.Fatalf("output line is not a record: %v\n%s", err, line)
		}
		if head.Kind == "inventory-assessment" {
			if err := json.Unmarshal([]byte(line), &stored); err != nil {
				t.Fatalf("assessment does not decode: %v\n%s", err, line)
			}
		}
	}
	if stored.Kind != "inventory-assessment" || stored.ID != "AS-001" || stored.SubjectID != "C-002" {
		t.Fatalf("assessment = %#v", stored)
	}
	if stored.Outdated != "yes" || stored.Unsupported != "no" || stored.Action != "update" ||
		stored.Latest != "8.5.64" || len(stored.Reasons) != 1 || stored.AssessedAt != "2026-02-11T09:00:00Z" {
		t.Fatalf("verdict was not translated: %#v", stored)
	}
	if stored.Assessed.AssetID != "A-001" || stored.Assessed.Product != "Apache Tomcat" ||
		stored.Assessed.Version != "8.5.63" || stored.Assessed.Path != "/opt/tomcat" ||
		stored.Assessed.Port != 8080 || stored.Assessed.Protocol != "tcp" {
		t.Fatalf("assessed identity = %#v", stored.Assessed)
	}

	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	mustImportFixture(t, inventory, "assessment")
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("importing the same assessment twice changed the inventory")
	}
	if got := kindRecords(t, inventory, "inventory-assessment"); len(got) != 1 {
		t.Fatalf("assessments = %d, want one after a repeat import", len(got))
	}
}

// TestImportAssessmentNeedsAnInventoryComponent refuses an assessment that
// cannot be attached; nothing is written.
func TestImportAssessmentNeedsAnInventoryComponent(t *testing.T) {
	inventory := newInventory(t)
	bad := filepath.Join(t.TempDir(), "bad-assessment.jsonl")
	data := `{"kind":"assetcycle-assessment","schema_version":1,"subject_id":"C-999","subject":{"kind":"component","schema_version":1,"type":"software","product":"Invented Tool","version":"1"},"outdated":"no","unsupported":"no","action":"none","reasons":["invented"],"assessed_at":"2026-02-11T09:00:00Z"}` + "\n"
	if err := os.WriteFile(bad, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, inventory, "import", bad)
	if got.code != 1 || !strings.Contains(got.stderr, "not a component in this inventory") {
		t.Fatalf("unknown subject = %d, %q", got.code, got.stderr)
	}
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused assessment changed the inventory")
	}

	noID := filepath.Join(t.TempDir(), "no-subject.jsonl")
	data = `{"kind":"assetcycle-assessment","schema_version":1,"subject":{"kind":"component","schema_version":1,"type":"software","product":"Invented Tool","version":"1"},"outdated":"no","unsupported":"no","action":"none","reasons":["invented"],"assessed_at":"2026-02-11T09:00:00Z"}` + "\n"
	if err := os.WriteFile(noID, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got = runInvoke(t, inventory, "import", noID)
	if got.code != 1 || !strings.Contains(got.stderr, "no subject_id") {
		t.Fatalf("no subject ID = %d, %q", got.code, got.stderr)
	}
}

// sharedObservationView is one shared observation `component get` prints.
type sharedObservationView struct {
	Kind          string `json:"kind"`
	CheckID       string `json:"check_id"`
	Title         string `json:"title"`
	ComponentID   string `json:"component_id"`
	ObservationID string `json:"observation_id"`
	Target        struct {
		Host string `json:"host"`
		IP   string `json:"ip"`
	} `json:"target"`
	Product struct {
		Name         string `json:"name"`
		CPE          string `json:"cpe"`
		Version      string `json:"version"`
		FixedVersion string `json:"fixed_version"`
	} `json:"product"`
}

// componentGet reads one `component get` stream: the component and the
// shared observation records that follow it.
func componentGet(t *testing.T, inventory, id string) (recordView, []sharedObservationView) {
	t.Helper()
	got := mustRun(t, inventory, "component", "get", id)
	var component recordView
	var evidence []sharedObservationView
	for _, line := range strings.Split(strings.TrimSpace(got.stdout), "\n") {
		if line == "" {
			continue
		}
		var head struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &head); err != nil {
			t.Fatalf("component get line is not JSON: %v\n%s", err, line)
		}
		switch head.Kind {
		case "observation":
			var observation sharedObservationView
			if err := json.Unmarshal([]byte(line), &observation); err != nil {
				t.Fatalf("evidence observation does not decode: %v\n%s", err, line)
			}
			evidence = append(evidence, observation)
		case "inventory-component":
			if err := json.Unmarshal([]byte(line), &component); err != nil {
				t.Fatalf("component does not decode: %v\n%s", err, line)
			}
		default:
			t.Fatalf("unexpected component get kind %q: %s", head.Kind, line)
		}
	}
	return component, evidence
}

// TestImportTwoHostsKeepsClaimOnTheRightComponent is the two-host fixture:
// both hosts run the same product and version, only web01 has a scanner
// claim. The claim must stay attached to web01's component, and component get
// must carry the asset context and the related shared observation.
func TestImportTwoHostsKeepsClaimOnTheRightComponent(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-two-hosts")

	components := kindRecords(t, inventory, "inventory-component")
	if len(components) != 2 {
		t.Fatalf("components = %d, want one on each host: %#v", len(components), components)
	}
	views := map[string]recordView{}
	evidence := map[string][]sharedObservationView{}
	for _, c := range components {
		view, obs := componentGet(t, inventory, c.ID)
		views[c.ID], evidence[c.ID] = view, obs
	}
	byHost := func(host string) (string, recordView) {
		for id, view := range views {
			if view.Asset != nil && view.Asset.Hostname == host {
				return id, view
			}
		}
		t.Fatalf("no component on %s: %#v", host, views)
		return "", recordView{}
	}
	web01ID, web01 := byHost("web01.example.test")
	web02ID, web02 := byHost("web02.example.test")
	if web01ID == web02ID {
		t.Fatalf("both hosts share component %s", web01ID)
	}
	if web01.ViewVersion != 1 || web02.ViewVersion != 1 {
		t.Fatalf("component view version = %d and %d, want 1", web01.ViewVersion, web02.ViewVersion)
	}
	if web01.Asset == nil || len(web01.Asset.IPs) != 1 || web01.Asset.IPs[0] != "192.0.2.10" ||
		web02.Asset == nil || len(web02.Asset.IPs) != 1 || web02.Asset.IPs[0] != "192.0.2.11" {
		t.Fatalf("asset context = %#v and %#v", web01.Asset, web02.Asset)
	}
	var claim *sharedObservationView
	for i := range evidence[web01ID] {
		if evidence[web01ID][i].Product.FixedVersion != "" {
			claim = &evidence[web01ID][i]
		}
	}
	if claim == nil {
		t.Fatalf("web01 evidence = %#v, want its scanner claim", evidence[web01ID])
	}
	if claim.ComponentID != web01ID || claim.ObservationID == "" ||
		claim.Product.Name != "Apache Tomcat" || claim.Product.FixedVersion != "8.5.63" ||
		claim.Target.Host != "web01.example.test" {
		t.Fatalf("web01 claim = %#v", claim)
	}
	for _, observation := range evidence[web02ID] {
		if observation.Product.FixedVersion != "" {
			t.Fatalf("the claim leaked to web02: %#v", observation)
		}
	}
	for _, o := range kindRecords(t, inventory, "inventory-observation") {
		if o.Claim != nil {
			if o.ComponentID != web01ID || o.AssetID != web01.Asset.ID {
				t.Fatalf("claim attached to %s on %s, want %s on %s", o.ComponentID, o.AssetID, web01ID, web01.Asset.ID)
			}
		}
	}
}

// TestComponentGetUsesProjectedIdentityInEvidence checks that the shared
// observation's product comes from the component's current identity, not from
// the older scanner claim, so assetcheck relates the evidence to this exact
// installed version.
func TestComponentGetUsesProjectedIdentityInEvidence(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	view, evidence := componentGet(t, inventory, "C-002")
	if view.Asset == nil || view.Asset.ID != "A-001" || view.Asset.Hostname != "web01.example.test" {
		t.Fatalf("asset context = %#v", view.Asset)
	}
	if view.Identity == nil || view.Identity.Version != "8.5.63" {
		t.Fatalf("projected identity = %#v", view.Identity)
	}
	var claim *sharedObservationView
	for i := range evidence {
		if evidence[i].Product.FixedVersion != "" {
			claim = &evidence[i]
		}
	}
	if claim == nil {
		t.Fatalf("evidence = %#v, want the scanner claim", evidence)
	}
	if claim.Product.Name != "Apache Tomcat" || claim.Product.Version != "8.5.63" ||
		claim.Product.CPE != "cpe:/a:apache:tomcat" || claim.Product.FixedVersion != "8.5.64" {
		t.Fatalf("evidence product = %#v, want the projected identity", claim.Product)
	}
	if claim.ComponentID != "C-002" || claim.Target.Host != "web01.example.test" {
		t.Fatalf("evidence relation = %#v", claim)
	}
}

// TestImportResolutionSavesDecisionsWithoutScanOrHost checks that a resolve
// decision names an existing component and changes only that component: no
// scan, asset or sighting is invented.
func TestImportResolutionSavesDecisionsWithoutScanOrHost(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-two-hosts")
	assetsBefore := len(kindRecords(t, inventory, "inventory-asset"))
	scansBefore := len(kindRecords(t, inventory, "inventory-scan"))
	hardware := records(t, mustRun(t, inventory, "component", "add", "--type", "hardware",
		"--asset", "A-001", "--manufacturer", "Example Networks", "--model", "Example Switch 2960",
		"--unverified").stdout)[0]

	path := filepath.Join(t.TempDir(), "resolution.jsonl")
	data := `{"kind":"assetcheck-resolution","schema_version":1,"subject_id":"C-001","product_id":"apache:tomcat","release":"8.5"}` + "\n" +
		`{"kind":"assetcheck-resolution","schema_version":1,"subject_id":"` + hardware.ID + `","approved_model":"Example Switch 2960"}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, inventory, "import", path)
	if got.code != 0 {
		t.Fatalf("resolution import = %d, %q\n%s", got.code, got.stderr, got.stdout)
	}
	view := records(t, mustRun(t, inventory, "component", "get", "C-001").stdout)[0]
	if fmt.Sprint(view.Overrides["product_id"]) != "apache:tomcat" || fmt.Sprint(view.Overrides["release"]) != "8.5" {
		t.Fatalf("resolution was not saved: %#v", view.Overrides)
	}
	if view.Identity == nil || view.Identity.ProductID != "apache:tomcat" || view.Identity.Release != "8.5" {
		t.Fatalf("projection does not use the resolution: %#v", view.Identity)
	}
	if got := len(kindRecords(t, inventory, "inventory-asset")); got != assetsBefore {
		t.Fatalf("resolution imported an asset: %d, want %d", got, assetsBefore)
	}
	if got := len(kindRecords(t, inventory, "inventory-scan")); got != scansBefore {
		t.Fatalf("resolution imported a scan: %d, want %d", got, scansBefore)
	}
	hardwareView := records(t, mustRun(t, inventory, "component", "get", hardware.ID).stdout)[0]
	if hardwareView.ApprovedModel != "Example Switch 2960" {
		t.Fatalf("approved model = %q, want the resolution's approval", hardwareView.ApprovedModel)
	}
	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if second := runInvoke(t, inventory, "import", path); second.code != 0 {
		t.Fatalf("second resolution import = %d, %q", second.code, second.stderr)
	}
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("importing the same resolution twice changed the inventory")
	}
}

// TestImportAssessmentV2CarriesAssetContextAndEvidence maps the v2 contract
// onto the stored assessment: the asset context and the shared observation
// the checker used survive, and the evidence keeps the inventory relation.
func TestImportAssessmentV2CarriesAssetContextAndEvidence(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-two-hosts")
	observations := kindRecords(t, inventory, "inventory-observation")
	var claim *recordView
	for i := range observations {
		if observations[i].Claim != nil && observations[i].ComponentID == "C-001" {
			claim = &observations[i]
			break
		}
	}
	if claim == nil {
		t.Fatal("the two-host fixture has no claim to import")
	}
	path := filepath.Join(t.TempDir(), "assessment-v2.jsonl")
	data := fmt.Sprintf(`{"kind":"assetcycle-assessment","schema_version":2,"subject_id":"C-001","subject":{"kind":"component","schema_version":1,"type":"software","product":"Apache Tomcat","version":"8.5.62","cpe":"cpe:/a:apache:tomcat"},"asset":{"id":"A-001","hostname":"web01.example.test","ips":["192.0.2.10"]},"evidence":{"observations":[{"kind":"observation","schema_version":1,"scanner":"nessus","check_id":"100003","title":"Apache Tomcat missing update","target":{"host":"web01.example.test"},"product":{"name":"Apache Tomcat","version":"8.5.62","fixed_version":"8.5.63"},"component_id":"C-001","observation_id":%q}]},"outdated":"unknown","unsupported":"unknown","action":"review","reasons":["the vulnerability source reports no matching CVEs; support and outdated are unproven"],"assessed_at":"2026-02-11T09:00:00Z"}`+"\n", claim.ID)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, inventory, "import", path)
	if got.code != 0 {
		t.Fatalf("v2 assessment import = %d, %q\n%s", got.code, got.stderr, got.stdout)
	}
	var stored *assessmentView
	for _, row := range kindRecords(t, inventory, "inventory-assessment") {
		if row.SubjectID == "C-001" {
			var a assessmentView
			if err := json.Unmarshal([]byte(mustRun(t, inventory, "show", row.ID).stdout), &a); err != nil {
				t.Fatalf("stored assessment does not decode: %v", err)
			}
			stored = &a
			break
		}
	}
	if stored == nil || stored.Asset == nil || stored.Asset.ID != "A-001" ||
		stored.Asset.Hostname != "web01.example.test" {
		t.Fatalf("stored assessment asset context = %#v", stored)
	}
	if stored.Evidence == nil || len(stored.Evidence.Observations) != 1 {
		t.Fatalf("stored assessment evidence = %#v", stored.Evidence)
	}
	observation := stored.Evidence.Observations[0]
	if observation.CheckID != "100003" || observation.ComponentID != "C-001" ||
		observation.ObservationID != claim.ID || observation.Product.FixedVersion != "8.5.63" {
		t.Fatalf("stored evidence observation = %#v", observation)
	}
	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if again := runInvoke(t, inventory, "import", path); again.code != 0 {
		t.Fatalf("repeat v2 import = %d, %q", again.code, again.stderr)
	}
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("importing the same v2 assessment twice changed the inventory")
	}
}

// TestImportAssessmentV2RejectsEvidenceFromAnotherComponent refuses a
// relation that would attach one host's evidence to another component.
func TestImportAssessmentV2RejectsEvidenceFromAnotherComponent(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-two-hosts")
	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "wrong-relation.jsonl")
	data := `{"kind":"assetcycle-assessment","schema_version":2,"subject_id":"C-001","subject":{"kind":"component","schema_version":1,"type":"software","product":"Apache Tomcat","version":"8.5.62"},"asset":{"id":"A-001"},"evidence":{"observations":[{"kind":"observation","schema_version":1,"check_id":"x","title":"x","target":{"host":"web02.example.test"},"component_id":"C-002","observation_id":"O-999"}]},"outdated":"unknown","unsupported":"unknown","action":"review","reasons":["x"],"assessed_at":"2026-02-11T09:00:00Z"}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, inventory, "import", path)
	if got.code != 1 || !strings.Contains(got.stderr, "is about component C-002, not C-001") {
		t.Fatalf("wrong evidence relation = %d, %q", got.code, got.stderr)
	}
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused assessment changed the inventory")
	}
}

// TestImportAssessmentEvidenceFeedsSummary is the producer-to-consumer case:
// the version 2 assessment assetcheck emits with support and vulnx evidence is
// imported into an inventory, and summary prints the EoL and CVE columns from
// it. The fixture is a recorded assetcheck assessment for the scan-newer
// inventory; the producer test in assetcheck asserts the same members.
func TestImportAssessmentEvidenceFeedsSummary(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustRun(t, inventory, "component", "verify", "C-002", "--note", "checked the package list")
	got := mustImportFixture(t, inventory, "assessment-evidence-v2")
	if got.stderr != "" {
		t.Fatalf("unexpected stderr: %q", got.stderr)
	}

	var stored *assessmentView
	for _, row := range kindRecords(t, inventory, "inventory-assessment") {
		if row.SubjectID != "C-002" {
			continue
		}
		var a assessmentView
		if err := json.Unmarshal([]byte(mustRun(t, inventory, "show", row.ID).stdout), &a); err != nil {
			t.Fatalf("stored assessment does not decode: %v", err)
		}
		stored = &a
	}
	if stored == nil {
		t.Fatal("the version 2 assessment was not stored")
	}
	if stored.Support == nil || stored.Support.Phase != "general support" ||
		stored.Support.Ends != "2027-06-30" || stored.Support.Extended != "extended support" ||
		stored.Support.ExtendedEnds != "2031-06-30" {
		t.Fatalf("stored support = %#v", stored.Support)
	}
	if stored.Vulnx == nil || stored.Vulnx.Total != 3 || stored.Vulnx.Undetermined != 1 ||
		stored.Vulnx.Status != "affected" || stored.Vulnx.Seen != "version" ||
		stored.Vulnx.WorstSeverity != "high" || stored.Vulnx.FixedVersion != "8.5.64" ||
		len(stored.Vulnx.KnownExploited) != 1 || stored.Vulnx.KnownExploited[0] != "CVE-2099-0002" {
		t.Fatalf("stored vulnx = %#v", stored.Vulnx)
	}
	if len(stored.Vulnx.Top) != 2 || stored.Vulnx.Top[0].ID != "CVE-2099-0001" ||
		stored.Vulnx.Top[1].ID != "CVE-2099-0002" {
		t.Errorf("stored top CVEs = %#v", stored.Vulnx.Top)
	}
	if stored.Vulnx.CheckedAt != "2026-12-08T12:00:00Z" {
		t.Errorf("checked_at = %q", stored.Vulnx.CheckedAt)
	}

	summary := mustRun(t, inventory, "summary")
	rows, _ := summaryOutput(t, summary.stdout)
	row := findSummary(rows, "Apache Tomcat", "8.5.63")
	if row == nil {
		t.Fatalf("no summary row for the verified component: %s", summary.stdout)
	}
	if row.EOLDate != "2027-06-30" {
		t.Errorf("eol_date = %q, want the source date", row.EOLDate)
	}
	if row.CVEs.Error != "" || row.CVEs.Total != 3 || row.CVEs.WorstSeverity != "high" ||
		len(row.CVEs.KnownExploited) != 1 || row.CVEs.Status != "affected" ||
		row.CVEs.Seen != "version" || row.CVEs.FixedVersion != "8.5.64" {
		t.Errorf("CVEs column = %#v", row.CVEs)
	}

	before, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	mustImportFixture(t, inventory, "assessment-evidence-v2")
	after, err := os.ReadFile(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("importing the same evidence-bearing assessment twice changed the inventory")
	}
}

// TestVerdictOnlyAssessmentShowsNotChecked accepts the legacy version 1
// assessment and keeps the summary honest: no producer supplied support or
// vulnerability evidence, so the EoL cell is empty and CVEs says not checked.
func TestVerdictOnlyAssessmentShowsNotChecked(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustRun(t, inventory, "component", "verify", "C-002", "--note", "checked the package list")
	mustImportFixture(t, inventory, "assessment")

	summary := mustRun(t, inventory, "summary")
	rows, _ := summaryOutput(t, summary.stdout)
	row := findSummary(rows, "Apache Tomcat", "8.5.63")
	if row == nil {
		t.Fatalf("no summary row for the verified component: %s", summary.stdout)
	}
	if row.EOLDate != "" {
		t.Errorf("eol_date = %q, want empty for a verdict-only assessment", row.EOLDate)
	}
	if row.CVEs.Error != "not checked" || row.CVEs.Total != 0 {
		t.Errorf("CVEs column = %#v, want not checked", row.CVEs)
	}
}

// TestImportCleanAssessmentWithReasons accepts the complete clean-only
// assessment assetcheck now emits: unknown/unknown, action review and a
// non-empty reason.
func TestImportCleanAssessmentWithReasons(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-two-hosts")
	path := filepath.Join(t.TempDir(), "clean-assessment.jsonl")
	data := `{"kind":"assetcycle-assessment","schema_version":2,"subject_id":"C-001","subject":{"kind":"component","schema_version":1,"type":"software","hostname":"web01.example.test","product":"Apache Tomcat","version":"8.5.62"},"asset":{"id":"A-001","hostname":"web01.example.test","ips":["192.0.2.10"]},"evidence":{"observations":[]},"outdated":"unknown","unsupported":"unknown","action":"review","reasons":["the vulnerability source reports no matching CVEs; support and outdated are unproven"],"assessed_at":"2026-02-11T09:00:00Z"}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, inventory, "import", path)
	if got.code != 0 {
		t.Fatalf("clean assessment import = %d, %q\n%s", got.code, got.stderr, got.stdout)
	}
	var stored *recordView
	for _, a := range kindRecords(t, inventory, "inventory-assessment") {
		if a.SubjectID == "C-001" {
			stored = &a
			break
		}
	}
	if stored == nil || stored.Action != "review" || len(stored.Reasons) != 1 {
		t.Fatalf("clean assessment = %#v", stored)
	}
}

// TestImportRefusesUnknownSharedVersions checks the inbound contract: a host,
// component, service, observation or scope row from a newer schema is one
// problem and no write, never a v1 decode that drops the new members.
func TestImportRefusesUnknownSharedVersions(t *testing.T) {
	cases := []struct {
		name string
		line string
		args []string
	}{
		{
			"host",
			`{"kind":"host","schema_version":2,"hostname":"web01.example.test","scanner":"nessus","observed_at":"2026-01-01"}`,
			[]string{"--scan", "scan-newer"},
		},
		{
			"component",
			`{"kind":"component","schema_version":2,"type":"software","hostname":"web01.example.test","product":"nginx","scanner":"nessus","observed_at":"2026-01-01"}`,
			[]string{"--scan", "scan-newer"},
		},
		{
			"service",
			`{"kind":"service","schema_version":2,"hostname":"web01.example.test","port":443,"protocol":"tcp","scanner":"nessus","observed_at":"2026-01-01"}`,
			[]string{"--scan", "scan-newer"},
		},
		{
			"observation",
			`{"kind":"observation","schema_version":2,"scanner":"nessus","check_id":"1","title":"a claim","target":{"host":"web01.example.test"},"observed_at":"2026-01-01"}`,
			[]string{"--scan", "scan-newer"},
		},
		{
			"scope",
			`{"kind":"scope","schema_version":2,"id":"S-001","host":"web01.example.test"}`,
			nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inventory := newInventory(t)
			before, err := os.ReadFile(inventory)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "input.jsonl")
			if err := os.WriteFile(path, []byte(c.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"import"}, c.args...)
			args = append(args, path)
			got := runInvoke(t, inventory, args...)
			if got.code != 1 || !strings.Contains(got.stderr, "schema version 2 is not known") {
				t.Fatalf("import = %d, %q; want one unknown-version problem", got.code, got.stderr)
			}
			if problems := records(t, got.stdout); len(problems) != 1 || problems[0].Kind != "problem" {
				t.Fatalf("output = %#v, want one problem record", problems)
			}
			after, err := os.ReadFile(inventory)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatal("a refused version changed the inventory")
			}
		})
	}
}

// TestImportExpectRecords checks A3's sink-side completeness manifest: a
// stream shorter than the count the caller expected writes nothing.
func TestImportExpectRecords(t *testing.T) {
	inventory := newInventory(t)
	path := filepath.Join("..", "..", "testdata", "import", "scan-two-hosts.jsonl")
	short := runInvoke(t, inventory, "import", "--scan", "scan-two-hosts", "--expect-records", "6", path)
	if short.code != 1 || !strings.Contains(short.stdout, `"rule":"records"`) || !strings.Contains(short.stderr, "expected 6 records, read 5") {
		t.Fatalf("short stream = %d %q %q", short.code, short.stderr, short.stdout)
	}
	if scans := kindRecords(t, inventory, "inventory-scan"); len(scans) != 0 {
		t.Fatalf("a short stream wrote %d scans", len(scans))
	}
	exact := runInvoke(t, inventory, "import", "--scan", "scan-two-hosts", "--expect-records", "5", path)
	if exact.code != 0 {
		t.Fatalf("exact stream = %d %q %q", exact.code, exact.stderr, exact.stdout)
	}
	if scans := kindRecords(t, inventory, "inventory-scan"); len(scans) != 1 {
		t.Fatalf("an exact stream wrote %d scans, want 1", len(scans))
	}
}
