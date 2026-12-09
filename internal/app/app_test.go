package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type result struct {
	code           int
	stdout, stderr string
}

func runInvoke(t *testing.T, path string, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append([]string{"--file", path}, args...)
	code := Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr)
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

type identity struct {
	AssetID  string `json:"asset_id"`
	Product  string `json:"product"`
	Version  string `json:"version"`
	CPE      string `json:"cpe"`
	Path     string `json:"path"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

type verification struct {
	State    string    `json:"state"`
	At       string    `json:"at"`
	Note     string    `json:"note"`
	Identity *identity `json:"identity"`
}

type review struct {
	Todo    bool     `json:"todo"`
	Reasons []string `json:"reasons"`
}

type recordView struct {
	Kind          string        `json:"kind"`
	SchemaVersion int           `json:"schema_version"`
	ID            string        `json:"id"`
	Rev           string        `json:"rev"`
	Hostname      string        `json:"hostname"`
	Site          string        `json:"site"`
	Type          string        `json:"type"`
	AssetID       string        `json:"asset_id"`
	ServiceID     string        `json:"service_id"`
	Product       string        `json:"product"`
	Version       string        `json:"version"`
	Identity      *identity     `json:"identity"`
	Verification  *verification `json:"verification"`
	Review        *review       `json:"review"`
	Source        *struct {
		Type   string `json:"type"`
		ScanID string `json:"scan_id"`
	} `json:"source"`
}

func records(t *testing.T, data string) []recordView {
	t.Helper()
	var out []recordView
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		if line == "" {
			continue
		}
		var rec recordView
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("output line is not a record: %v\n%s", err, line)
		}
		out = append(out, rec)
	}
	return out
}

func TestInitAssetAndSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inventory.jsonl")
	got := runInvoke(t, path, "init")
	if got.code != 0 {
		t.Fatalf("init = %d, %q", got.code, got.stderr)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("inventory file = %v, want a 0600 file", err)
	}
	got = runInvoke(t, path, "init")
	if got.code != 1 || !strings.Contains(got.stderr, "already") {
		t.Fatalf("second init = %d, %q; want exit 1 and already", got.code, got.stderr)
	}

	got = runInvoke(t, path, "asset", "add", "--hostname", "web01.example.test", "--ip", "192.0.2.10", "--type", "server")
	if got.code != 0 {
		t.Fatalf("asset add = %d, %q", got.code, got.stderr)
	}
	add := records(t, got.stdout)
	if len(add) != 1 || add[0].ID != "A-001" || add[0].Kind != "inventory-asset" || add[0].Rev == "" {
		t.Fatalf("asset add output = %#v", add)
	}
	if add[0].Site != "" || add[0].Hostname != "web01.example.test" {
		t.Errorf("asset = %#v", add[0])
	}

	got = runInvoke(t, path, "asset", "set", "A-001", "site", "headquarters")
	if got.code != 0 {
		t.Fatalf("asset set = %d, %q", got.code, got.stderr)
	}
	set := records(t, got.stdout)
	if len(set) != 1 || set[0].Site != "headquarters" {
		t.Fatalf("asset set output = %#v", set)
	}
	got = runInvoke(t, path, "asset", "get", "A-001")
	if got.code != 0 || records(t, got.stdout)[0].Site != "headquarters" {
		t.Fatalf("asset get = %d, %q, %s", got.code, got.stderr, got.stdout)
	}

	got = runInvoke(t, path, "asset", "add", "--type", "server")
	if got.code != 2 {
		t.Fatalf("asset without an address = %d, want 2", got.code)
	}
	got = runInvoke(t, path, "asset", "set", "A-999", "site", "x")
	if got.code != 1 || !strings.Contains(got.stderr, "no asset A-999") {
		t.Fatalf("missing asset = %d, %q; want exit 1", got.code, got.stderr)
	}
}

func TestComponentLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inventory.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test", "--ip", "192.0.2.10")

	got := runInvoke(t, path, "component", "add",
		"--type", "software", "--asset", "A-001",
		"--product", "Apache Tomcat", "--version", "8.5.62",
		"--cpe", "cpe:/a:apache:tomcat", "--unverified")
	if got.code != 0 {
		t.Fatalf("component add = %d, %q", got.code, got.stderr)
	}
	add := records(t, got.stdout)
	if len(add) != 1 || add[0].ID != "C-001" {
		t.Fatalf("component add output = %#v", add)
	}
	if add[0].Identity == nil || add[0].Identity.Version != "8.5.62" || add[0].Identity.Product != "Apache Tomcat" {
		t.Fatalf("computed identity = %#v", add[0].Identity)
	}
	if add[0].Verification == nil || add[0].Verification.State != "unverified" {
		t.Fatalf("verification = %#v", add[0].Verification)
	}
	if add[0].Review == nil || !add[0].Review.Todo {
		t.Fatalf("unverified component is not on the to-do list: %#v", add[0].Review)
	}

	got = runInvoke(t, path, "list", "--kind", "observation")
	observations := records(t, got.stdout)
	if got.code != 0 || len(observations) != 1 || observations[0].ID != "O-001" ||
		observations[0].Source == nil || observations[0].Source.Type != "manual" {
		t.Fatalf("hand sighting = %d, %#v, %q", got.code, observations, got.stderr)
	}

	got = runInvoke(t, path, "component", "set", "C-001", "version", "8.5.63")
	if got.code != 0 {
		t.Fatalf("component set = %d, %q", got.code, got.stderr)
	}
	set := records(t, got.stdout)
	if set[0].Identity == nil || set[0].Identity.Version != "8.5.63" {
		t.Fatalf("override not shown: %#v", set[0].Identity)
	}
	got = runInvoke(t, path, "component", "unset", "C-001", "version")
	if got.code != 0 {
		t.Fatalf("component unset = %d, %q", got.code, got.stderr)
	}
	unset := records(t, got.stdout)
	if unset[0].Identity == nil || unset[0].Identity.Version != "8.5.62" {
		t.Fatalf("source value not shown after unset: %#v", unset[0].Identity)
	}
	got = runInvoke(t, path, "component", "set", "C-001", "colour", "blue")
	if got.code != 2 {
		t.Fatalf("unknown identity member = %d, want 2", got.code)
	}
}

func TestVerifiedHandAddition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inventory.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test")
	got := runInvoke(t, path, "component", "add", "--type", "os", "--asset", "A-001",
		"--product", "Debian", "--version", "13", "--verified")
	if got.code != 0 {
		t.Fatalf("component add = %d, %q", got.code, got.stderr)
	}
	rec := records(t, got.stdout)[0]
	if rec.Verification == nil || rec.Verification.State != "verified" ||
		rec.Verification.At == "" || rec.Verification.Identity == nil ||
		rec.Verification.Identity.Version != "13" {
		t.Fatalf("verification = %#v", rec.Verification)
	}
	if rec.Review == nil || rec.Review.Todo {
		t.Fatalf("a verified hand addition is on the to-do list: %#v", rec.Review)
	}
}

func TestMissingInventoryAndEveryInputProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inventory.jsonl")
	got := runInvoke(t, path, "asset", "get")
	if got.code != 1 || !strings.Contains(got.stderr, "there is no inventory here") {
		t.Fatalf("missing inventory = %d, %q", got.code, got.stderr)
	}
	problems := records(t, got.stdout)
	if len(problems) != 1 || problems[0].Kind != "problem" {
		t.Fatalf("missing inventory output = %#v", problems)
	}

	if err := os.WriteFile(path, []byte("not json\n[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = runInvoke(t, path, "asset", "get")
	if got.code != 1 {
		t.Fatalf("broken inventory = %d, want 1", got.code)
	}
	problems = records(t, got.stdout)
	if len(problems) != 2 {
		t.Fatalf("problem records = %d, want 2: %s", len(problems), got.stdout)
	}
	if problems[0].Kind != "problem" || problems[1].Kind != "problem" {
		t.Fatalf("problems = %#v", problems)
	}
}

func TestListShowAndDescribe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inventory.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test")
	mustRun(t, path, "component", "add", "--type", "software", "--asset", "A-001", "--product", "nginx", "--version", "1.24")

	got := runInvoke(t, path, "list", "--kind", "component")
	if got.code != 0 || len(records(t, got.stdout)) != 1 {
		t.Fatalf("list component = %d, %s", got.code, got.stdout)
	}
	got = runInvoke(t, path, "list")
	if got.code != 0 || len(records(t, got.stdout)) != 3 {
		t.Fatalf("list = %d, %s", got.code, got.stdout)
	}
	got = runInvoke(t, path, "show", "C-001")
	if got.code != 0 || records(t, got.stdout)[0].Identity == nil {
		t.Fatalf("show = %d, %s", got.code, got.stdout)
	}
	got = runInvoke(t, path, "show", "NOPE-001")
	if got.code != 1 {
		t.Fatalf("show unknown = %d, want 1", got.code)
	}

	got = runInvoke(t, path, "--describe")
	if got.code != 0 {
		t.Fatalf("--describe = %d, %q", got.code, got.stderr)
	}
	var described struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &described); err != nil || described.Summary == "" {
		t.Fatalf("--describe output = %q, %v", got.stdout, err)
	}
	got = runInvoke(t, path, "asset", "add", "--describe")
	if got.code != 0 || !strings.Contains(got.stdout, `"roles":["sink"]`) {
		t.Fatalf("asset add --describe = %d, %s", got.code, got.stdout)
	}

	got = runInvoke(t, path, "--version")
	if got.code != 0 {
		t.Fatalf("--version = %d, %q", got.code, got.stderr)
	}
	var version struct {
		Kind           string         `json:"kind"`
		SchemaVersions map[string]int `json:"schema_versions"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &version); err != nil {
		t.Fatal(err)
	}
	if version.Kind != "version" || version.SchemaVersions["inventory-component"] != 1 {
		t.Fatalf("version = %#v", version)
	}
}

func mustRun(t *testing.T, path string, args ...string) result {
	t.Helper()
	got := runInvoke(t, path, args...)
	if got.code != 0 {
		t.Fatalf("%v = %d, %q", args, got.code, got.stderr)
	}
	return got
}
