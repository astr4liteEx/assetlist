package app

import (
	"encoding/json"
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
		!strings.Contains(got.stderr, "no host, component, service, observation or scope") {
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
	Kind        string   `json:"kind"`
	ID          string   `json:"id"`
	SubjectID   string   `json:"subject_id"`
	Outdated    string   `json:"outdated"`
	Unsupported string   `json:"unsupported"`
	Action      string   `json:"action"`
	Latest      string   `json:"latest"`
	Reasons     []string `json:"reasons"`
	AssessedAt  string   `json:"assessed_at"`
	Assessed    identity `json:"assessed"`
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
	data := `{"kind":"assetcycle-assessment","schema_version":1,"subject_id":"C-999","subject":{"kind":"component","schema_version":1,"type":"software","product":"Invented Tool","version":"1"},"outdated":"no","unsupported":"no","action":"none","reasons":[],"assessed_at":"2026-02-11T09:00:00Z"}` + "\n"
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
	data = `{"kind":"assetcycle-assessment","schema_version":1,"subject":{"kind":"component","schema_version":1,"type":"software","product":"Invented Tool","version":"1"},"outdated":"no","unsupported":"no","action":"none","reasons":[],"assessed_at":"2026-02-11T09:00:00Z"}` + "\n"
	if err := os.WriteFile(noID, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got = runInvoke(t, inventory, "import", noID)
	if got.code != 1 || !strings.Contains(got.stderr, "no subject_id") {
		t.Fatalf("no subject ID = %d, %q", got.code, got.stderr)
	}
}
