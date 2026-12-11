package app

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestSummaryReportOutputIsStructuredAndStable covers the assetlist side of
// the report output contract: the six columns are typed, every asset a
// renderer or redactor must mask is a structured target rather than prose, and
// repeating the read produces the same lines.
func TestSummaryReportOutputIsStructuredAndStable(t *testing.T) {
	first := mustRun(t, summaryFixture("summary.jsonl"), "summary")
	second := mustRun(t, summaryFixture("summary.jsonl"), "summary")
	if first.stdout != second.stdout {
		t.Fatal("summary output is not stable across two reads")
	}
	checkReportRows(t, first.stdout)
}

// TestSummaryReportOutputAfterTheProducerPath keeps the same contract on rows
// that came from the recorded assetcheck v2 assessment, not only hand-written
// summary fixtures.
func TestSummaryReportOutputAfterTheProducerPath(t *testing.T) {
	inventory := newInventory(t)
	mustImportFixture(t, inventory, "scan-newer")
	mustRun(t, inventory, "component", "verify", "C-002", "--note", "checked the package list")
	mustImportFixture(t, inventory, "assessment-evidence-v2")
	got := mustRun(t, inventory, "summary")
	checkReportRows(t, got.stdout)
	rows, _ := summaryOutput(t, got.stdout)
	row := findSummary(rows, "Apache Tomcat", "8.5.63")
	if row == nil || row.CVEs.Total != 3 || row.EOLDate != "2027-06-30" {
		t.Fatalf("producer row = %#v", row)
	}
}

// TestSummaryReportOutputCarriesTheTableContract checks the members report's
// six-column layout reads. It deliberately does not duplicate the layout: the
// row stays typed, and report owns the section, columns and fallbacks.
func TestSummaryReportOutputCarriesTheTableContract(t *testing.T) {
	got := mustRun(t, summaryFixture("summary.jsonl"), "summary")
	rows, _ := summaryOutput(t, got.stdout)
	if len(rows) == 0 {
		t.Fatal("summary printed no report rows")
	}
	findings := map[string]bool{"network-device": true, "operating-system": true, "hardware": true, "software": true}
	unsupported := map[string]bool{"yes": true, "no": true, "unless-extended": true, "unknown": true}
	for _, row := range rows {
		if !findings[row.Finding] || row.Product == "" || row.Version == "" {
			t.Errorf("row %s identity = %#v", row.ID, row)
		}
		if !unsupported[row.Unsupported] {
			t.Errorf("row %s unsupported = %q", row.ID, row.Unsupported)
		}
		if row.CVEs.Total < 0 {
			t.Errorf("row %s cves.total = %d", row.ID, row.CVEs.Total)
		}
		for _, cve := range row.CVEs.Top {
			if cve.ID == "" {
				t.Errorf("row %s has a CVE without an id", row.ID)
			}
		}
		if row.Support != nil && row.Support.Ends != "" && row.EOLDate != row.Support.Ends {
			t.Errorf("row %s eol_date = %q, support.ends = %q", row.ID, row.EOLDate, row.Support.Ends)
		}
		for _, target := range row.Targets {
			if target.AssetID == "" || target.ID == "" || (target.Hostname == "" && len(target.IPs) == 0) {
				t.Errorf("row %s target = %#v", row.ID, target)
			}
		}
	}
}

func checkReportRows(t *testing.T, stdout string) {
	t.Helper()
	rows, _ := summaryOutput(t, stdout)
	if len(rows) == 0 {
		t.Fatal("summary printed no report rows")
	}
	for _, row := range rows {
		if row.Kind != summaryKind || row.SchemaVersion != summarySchemaVersion || row.ID == "" {
			t.Errorf("row identity = %#v", row)
		}
		if row.Product == "" || row.Version == "" || row.Unsupported == "" || row.AssessmentStatus == "" {
			t.Errorf("row %s lacks a column: %#v", row.ID, row)
		}
		if row.CVEs.Total < 0 || (row.CVEs.Error == "" && row.CVEs.Status == "" && row.CVEs.Total == 0 && len(row.CVEs.Top) == 0) {
			t.Errorf("row %s has no usable CVEs column: %#v", row.ID, row.CVEs)
		}
		if len(row.Targets) == 0 {
			t.Errorf("row %s has no affected targets", row.ID)
		}
		for _, target := range row.Targets {
			if target.AssetID == "" || target.ID == "" {
				t.Errorf("row %s target is not structured: %#v", row.ID, target)
			}
		}
	}
	// A JSON Lines consumer must never have to split or parse a second shape
	// out of a row.
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var object map[string]any
		if err := json.Unmarshal([]byte(line), &object); err != nil {
			t.Fatalf("summary line is not one JSON object: %v", err)
		}
	}
}
