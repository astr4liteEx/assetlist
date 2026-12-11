package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type summaryView struct {
	Kind             string `json:"kind"`
	SchemaVersion    int    `json:"schema_version"`
	ID               string `json:"id"`
	Finding          string `json:"finding"`
	Product          string `json:"product"`
	Version          string `json:"version"`
	Unsupported      string `json:"unsupported"`
	EOLDate          string `json:"eol_date"`
	Stale            bool   `json:"stale"`
	AssessmentStatus string `json:"assessment_status"`
	Verified         bool   `json:"verified"`
	NotSeen          bool   `json:"not_seen"`
	Changed          bool   `json:"changed"`

	CVEs struct {
		Status         string   `json:"status"`
		Seen           string   `json:"seen"`
		Total          int      `json:"total"`
		WorstSeverity  string   `json:"worst_severity"`
		KnownExploited []string `json:"known_exploited"`
		FixedVersion   string   `json:"fixed_version"`
		Error          string   `json:"error"`
		Top            []struct {
			ID string `json:"id"`
		} `json:"top"`
	} `json:"cves"`
	Support *struct {
		Ends string `json:"ends"`
	} `json:"support"`
	Targets []struct {
		AssetID  string   `json:"asset_id"`
		Hostname string   `json:"hostname"`
		IPs      []string `json:"ips"`
		ID       string   `json:"id"`
	} `json:"targets"`
	Verification struct {
		State     string `json:"state"`
		Decisions []struct {
			ComponentID string `json:"component_id"`
			At          string `json:"at"`
			Note        string `json:"note"`
		} `json:"decisions"`
	} `json:"verification"`
	Provenance struct {
		Components  []string `json:"components"`
		Assessments []struct {
			ID          string `json:"id"`
			ComponentID string `json:"component_id"`
			AssessedAt  string `json:"assessed_at"`
			Status      string `json:"status"`
			Stale       bool   `json:"stale"`
		} `json:"assessments"`
		Sources []struct {
			Type   string `json:"type"`
			ScanID string `json:"scan_id"`
			Seen   string `json:"seen"`
		} `json:"sources"`
	} `json:"provenance"`
	Conflicts []struct {
		Member string `json:"member"`
	} `json:"conflicts"`
}

type summaryProblemView struct {
	Kind    string `json:"kind"`
	Rule    string `json:"rule"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

func summaryFixture(name string) string {
	return filepath.Join("..", "..", "testdata", name)
}

func summaryOutput(t *testing.T, stdout string) ([]summaryView, []summaryProblemView) {
	t.Helper()
	var rows []summaryView
	var problems []summaryProblemView
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if line == "" {
			continue
		}
		var head struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &head); err != nil {
			t.Fatalf("output line is not a record: %v\n%s", err, line)
		}
		switch head.Kind {
		case summaryKind:
			var row summaryView
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				t.Fatalf("summary row does not decode: %v\n%s", err, line)
			}
			rows = append(rows, row)
		case "problem":
			var p summaryProblemView
			if err := json.Unmarshal([]byte(line), &p); err != nil {
				t.Fatalf("problem does not decode: %v\n%s", err, line)
			}
			problems = append(problems, p)
		default:
			t.Fatalf("unexpected output kind %q: %s", head.Kind, line)
		}
	}
	return rows, problems
}

func findSummary(rows []summaryView, product, version string) *summaryView {
	for i := range rows {
		if rows[i].Product == product && rows[i].Version == version {
			return &rows[i]
		}
	}
	return nil
}

func summaryProblemsWithRule(problems []summaryProblemView, rule string) []summaryProblemView {
	var out []summaryProblemView
	for _, p := range problems {
		if p.Rule == rule {
			out = append(out, p)
		}
	}
	return out
}

func TestSummaryVerifiedRows(t *testing.T) {
	got := runInvoke(t, summaryFixture("summary.jsonl"), "summary")
	if got.code != 0 {
		t.Fatalf("summary = %d, %q", got.code, got.stderr)
	}
	rows, problems := summaryOutput(t, got.stdout)
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want 5: %s", len(rows), got.stdout)
	}
	wantFindings := []string{"network-device", "network-device", "operating-system", "hardware", "software"}
	for i, finding := range wantFindings {
		if rows[i].Finding != finding {
			t.Errorf("row %d finding = %q, want %q", i, rows[i].Finding, finding)
		}
	}
	if findSummary(rows, "OpenSSH", "9.6") != nil {
		t.Error("a rejected component is in the report")
	}
	if findSummary(rows, "nginx", "1.24.0") != nil {
		t.Error("an unverified component is in the report by default")
	}

	tomcat := findSummary(rows, "Apache Tomcat", "8.5.62")
	if tomcat == nil {
		t.Fatal("the verified software row is missing")
	}
	if tomcat.Finding != "software" || tomcat.Unsupported != "yes" || tomcat.EOLDate != "2024-03-31" {
		t.Errorf("table columns = %#v", tomcat)
	}
	if tomcat.CVEs.Total != 2 || len(tomcat.CVEs.Top) != 2 || len(tomcat.CVEs.KnownExploited) != 1 {
		t.Errorf("CVEs = %#v", tomcat.CVEs)
	}
	if !tomcat.Verified || tomcat.Verification.State != "verified" || len(tomcat.Verification.Decisions) != 2 {
		t.Errorf("verification = %#v", tomcat.Verification)
	}
	if len(tomcat.Targets) != 2 || tomcat.Targets[0].AssetID != "A-002" || tomcat.Targets[1].AssetID != "A-001" {
		t.Errorf("targets = %#v", tomcat.Targets)
	}
	if len(tomcat.Provenance.Components) != 2 || len(tomcat.Provenance.Assessments) != 2 {
		t.Errorf("provenance = %#v", tomcat.Provenance)
	}
	if len(tomcat.Provenance.Sources) != 2 {
		t.Errorf("sources = %#v", tomcat.Provenance.Sources)
	}
	if len(tomcat.Conflicts) != 1 || tomcat.Conflicts[0].Member != "version" {
		t.Errorf("conflicts = %#v", tomcat.Conflicts)
	}
	if !regexp.MustCompile(`^SUM-[0-9a-f]{16}$`).MatchString(tomcat.ID) {
		t.Errorf("id = %q, want a stable SUM- ID", tomcat.ID)
	}

	warnings := summaryProblemsWithRule(problems, "unverified")
	if len(warnings) != 1 || warnings[0].Level != "warning" || !strings.Contains(warnings[0].Message, "1 unverified component was left out") {
		t.Errorf("unverified warning = %#v", warnings)
	}
	if len(summaryProblemsWithRule(problems, "coverage")) != 0 {
		t.Error("a verifiable inventory has a coverage warning")
	}
}

func TestSummaryIncludeUnverified(t *testing.T) {
	got := runInvoke(t, summaryFixture("summary.jsonl"), "summary", "--include-unverified")
	if got.code != 0 {
		t.Fatalf("summary = %d, %q", got.code, got.stderr)
	}
	rows, problems := summaryOutput(t, got.stdout)
	if len(rows) != 6 {
		t.Fatalf("rows = %d, want 6", len(rows))
	}
	nginx := findSummary(rows, "nginx", "1.24.0")
	if nginx == nil {
		t.Fatal("--include-unverified did not print the unverified row")
	}
	if nginx.Verified || nginx.Verification.State != "unverified" || len(nginx.Verification.Decisions) != 0 {
		t.Errorf("unverified row verification = %#v", nginx.Verification)
	}
	if nginx.AssessmentStatus != "current" || nginx.Unsupported != "no" {
		t.Errorf("unverified row = %#v", nginx)
	}
	if len(summaryProblemsWithRule(problems, "unverified")) != 0 {
		t.Error("--include-unverified still warns about unverified rows")
	}
}

func TestSummaryEmptyStoreAndReadProblems(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	got := runInvoke(t, path, "summary")
	if got.code != 0 || strings.TrimSpace(got.stdout) != "" || strings.TrimSpace(got.stderr) != "" {
		t.Fatalf("empty summary = %d, %q, %q", got.code, got.stdout, got.stderr)
	}

	missing := filepath.Join(t.TempDir(), "missing.jsonl")
	got = runInvoke(t, missing, "summary")
	if got.code != 1 {
		t.Fatalf("missing inventory = %d, want 1", got.code)
	}
	rows, problems := summaryOutput(t, got.stdout)
	if len(rows) != 0 || len(problems) != 1 || problems[0].Kind != "problem" {
		t.Fatalf("missing inventory output = %#v, %#v", rows, problems)
	}

	if err := os.WriteFile(path, []byte("not json\n[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = runInvoke(t, path, "summary")
	if got.code != 1 {
		t.Fatalf("broken inventory = %d, want 1", got.code)
	}
	rows, problems = summaryOutput(t, got.stdout)
	if len(rows) != 0 || len(problems) != 2 {
		t.Fatalf("broken inventory output = %#v, %#v", rows, problems)
	}
}

func TestSummaryCoverage(t *testing.T) {
	got := runInvoke(t, summaryFixture("summary-coverage.jsonl"), "summary")
	if got.code != 0 {
		t.Fatalf("summary = %d, %q", got.code, got.stderr)
	}
	rows, problems := summaryOutput(t, got.stdout)
	if len(rows) != 1 || rows[0].Product != "nginx" {
		t.Fatalf("rows = %#v, want only nginx", rows)
	}
	warnings := summaryProblemsWithRule(problems, "coverage")
	if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "1 component was not seen") {
		t.Fatalf("coverage warning = %#v", warnings)
	}

	got = runInvoke(t, summaryFixture("summary-coverage.jsonl"), "summary", "--include-not-seen")
	if got.code != 0 {
		t.Fatalf("summary --include-not-seen = %d, %q", got.code, got.stderr)
	}
	rows, problems = summaryOutput(t, got.stdout)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	postgres := findSummary(rows, "PostgreSQL", "15.0")
	if postgres == nil || !postgres.NotSeen {
		t.Fatalf("PostgreSQL row = %#v, want not_seen", postgres)
	}
	nginx := findSummary(rows, "nginx", "1.24.0")
	if nginx == nil || nginx.NotSeen {
		t.Fatalf("nginx row = %#v, want seen after a filtered scan", nginx)
	}
	if len(summaryProblemsWithRule(problems, "coverage")) != 0 {
		t.Error("--include-not-seen still warns about missing coverage")
	}
}

func TestSummaryAssessmentRefusal(t *testing.T) {
	got := runInvoke(t, summaryFixture("summary-stale.jsonl"), "summary")
	if got.code != 1 {
		t.Fatalf("summary = %d, want 1", got.code)
	}
	rows, problems := summaryOutput(t, got.stdout)
	if len(rows) != 1 || rows[0].Product != "Redis" {
		t.Fatalf("rows = %#v, want only Redis", rows)
	}
	if findSummary(rows, "Apache Tomcat", "8.5.62") != nil || findSummary(rows, "nginx", "1.24.0") != nil {
		t.Error("a refused verified row was printed")
	}
	refusals := summaryProblemsWithRule(problems, "assessment")
	if len(refusals) != 2 || refusals[0].Level != "error" || refusals[1].Level != "error" {
		t.Fatalf("assessment problems = %#v", refusals)
	}
	if !strings.Contains(refusals[0].Message, "C-001") || !strings.Contains(refusals[0].Message, "stale") {
		t.Errorf("stale refusal = %q", refusals[0].Message)
	}
	if !strings.Contains(refusals[1].Message, "C-002") || !strings.Contains(refusals[1].Message, "missing") {
		t.Errorf("missing refusal = %q", refusals[1].Message)
	}

	got = runInvoke(t, summaryFixture("summary-stale.jsonl"), "summary", "--allow-incomplete")
	if got.code != 0 {
		t.Fatalf("summary --allow-incomplete = %d, %q", got.code, got.stderr)
	}
	rows, problems = summaryOutput(t, got.stdout)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	tomcat := findSummary(rows, "Apache Tomcat", "8.5.62")
	if tomcat == nil || !tomcat.Stale || tomcat.AssessmentStatus != "stale" {
		t.Fatalf("stale row = %#v", tomcat)
	}
	nginx := findSummary(rows, "nginx", "1.24.0")
	if nginx == nil || nginx.AssessmentStatus != "missing" || nginx.Unsupported != "unknown" ||
		nginx.CVEs.Error != "not assessed" || nginx.EOLDate != "" || nginx.Support != nil {
		t.Fatalf("missing-assessment row = %#v", nginx)
	}
	warnings := summaryProblemsWithRule(problems, "assessment")
	if len(warnings) != 1 || warnings[0].Level != "warning" || !strings.Contains(warnings[0].Message, "2 report rows use") {
		t.Fatalf("allowed assessment warning = %#v", warnings)
	}
}

func TestSummaryStableIdentity(t *testing.T) {
	path := summaryFixture("summary.jsonl")
	first := runInvoke(t, path, "summary")
	if first.code != 0 {
		t.Fatalf("summary = %d, %q", first.code, first.stderr)
	}
	rows, _ := summaryOutput(t, first.stdout)
	ids := summaryIDs(rows)
	sort.Slice(ids, func(i, j int) bool { return ids[i].key < ids[j].key })
	if len(ids) != 5 {
		t.Fatalf("ids = %#v", ids)
	}

	second := runInvoke(t, path, "summary")
	rows2, _ := summaryOutput(t, second.stdout)
	if got := summaryIDs(rows2); !sameIDs(ids, got) {
		t.Errorf("a second run changed row IDs: %#v then %#v", ids, got)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	shuffled := filepath.Join(t.TempDir(), "summary.jsonl")
	if err := os.WriteFile(shuffled, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	third := runInvoke(t, shuffled, "summary")
	if third.code != 0 {
		t.Fatalf("shuffled summary = %d, %q", third.code, third.stderr)
	}
	rows3, _ := summaryOutput(t, third.stdout)
	if got := summaryIDs(rows3); !sameIDs(ids, got) {
		t.Errorf("file order changed row IDs: %#v then %#v", ids, got)
	}
	for i := range rows {
		if rows[i].ID != rows3[i].ID {
			t.Errorf("file order changed row %d: %s then %s", i, rows[i].ID, rows3[i].ID)
		}
	}

	// Removing one component from a row must not change the row's identity.
	var kept []string
	for _, line := range lines {
		if strings.Contains(line, `"C-002"`) {
			continue
		}
		kept = append(kept, line)
	}
	smaller := filepath.Join(t.TempDir(), "summary-smaller.jsonl")
	if err := os.WriteFile(smaller, []byte(strings.Join(kept, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fourth := runInvoke(t, smaller, "summary")
	if fourth.code != 0 {
		t.Fatalf("smaller summary = %d, %q", fourth.code, fourth.stderr)
	}
	rows4, _ := summaryOutput(t, fourth.stdout)
	tomcat := findSummary(rows4, "Apache Tomcat", "8.5.62")
	if tomcat == nil || len(tomcat.Targets) != 1 || tomcat.ID != findSummary(rows, "Apache Tomcat", "8.5.62").ID {
		t.Fatalf("row identity changed when its targets shrank: %#v", tomcat)
	}
}

type rowID struct{ key, id string }

func summaryIDs(rows []summaryView) []rowID {
	out := make([]rowID, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowID{key: row.Finding + "|" + row.Product + "|" + row.Version, id: row.ID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

func sameIDs(a, b []rowID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSummarySchemaAndAdvertisement(t *testing.T) {
	got := runInvoke(t, summaryFixture("summary.jsonl"), "summary")
	if got.code != 0 {
		t.Fatalf("summary = %d, %q", got.code, got.stderr)
	}
	schemaPath := filepath.Join("..", "..", "schema", "inventory-summary.schema.json")
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			Kind struct {
				Const string `json:"const"`
			} `json:"kind"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties.Kind.Const != summaryKind || len(schema.Required) == 0 {
		t.Fatalf("schema = %#v", schema)
	}
	for _, line := range strings.Split(strings.TrimSpace(got.stdout), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record["kind"] != summaryKind {
			continue
		}
		for _, member := range schema.Required {
			if _, ok := record[member]; !ok {
				t.Errorf("summary row lacks required member %q: %s", member, line)
			}
		}
	}

	got = runInvoke(t, summaryFixture("summary.jsonl"), "summary", "--describe")
	if got.code != 0 {
		t.Fatalf("summary --describe = %d, %q", got.code, got.stderr)
	}
	var described struct {
		Summary string   `json:"summary"`
		Emits   []string `json:"emits"`
		Roles   []string `json:"roles"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &described); err != nil {
		t.Fatal(err)
	}
	if described.Summary == "" || !contains(described.Emits, summaryKind) || !contains(described.Emits, "problem") || !contains(described.Roles, "source") {
		t.Fatalf("summary description = %#v", described)
	}

	got = runInvoke(t, summaryFixture("summary.jsonl"), "--version")
	if got.code != 0 {
		t.Fatalf("--version = %d, %q", got.code, got.stderr)
	}
	var version struct {
		SchemaVersions map[string]int `json:"schema_versions"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &version); err != nil {
		t.Fatal(err)
	}
	if version.SchemaVersions[summaryKind] != summarySchemaVersion {
		t.Fatalf("version advertisement = %#v", version.SchemaVersions)
	}
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
