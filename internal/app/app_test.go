package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/chainkit/cli"

	"github.com/astr4liteEx/assetlist/internal/model"
	"github.com/astr4liteEx/assetlist/internal/store"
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
	AssetID   string `json:"asset_id"`
	ServiceID string `json:"service_id"`
	Product   string `json:"product"`
	Version   string `json:"version"`
	CPE       string `json:"cpe"`
	ProductID string `json:"product_id"`
	Release   string `json:"release"`
	Path      string `json:"path"`
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"`
}

type verification struct {
	State    string    `json:"state"`
	At       string    `json:"at"`
	Note     string    `json:"note"`
	Identity *identity `json:"identity"`
}

type review struct {
	Todo       bool            `json:"todo"`
	Reasons    []string        `json:"reasons"`
	Unverified bool            `json:"unverified"`
	Changed    bool            `json:"changed"`
	SeenAgain  bool            `json:"seen_again"`
	Stale      bool            `json:"stale"`
	NotSeen    bool            `json:"not_seen"`
	Assessment json.RawMessage `json:"assessment"`
	Conflicts  []struct {
		Member string `json:"member"`
	} `json:"conflicts"`
}

type recordView struct {
	Kind          string   `json:"kind"`
	SchemaVersion int      `json:"schema_version"`
	ViewVersion   int      `json:"view_version"`
	ID            string   `json:"id"`
	Rev           string   `json:"rev"`
	Hostname      string   `json:"hostname"`
	Aliases       []string `json:"aliases"`
	IPs           []string `json:"ips"`
	MACs          []string `json:"macs"`
	Site          string   `json:"site"`
	Scope         []struct {
		Source   string `json:"source"`
		ID       string `json:"id"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Protocol string `json:"protocol"`
	} `json:"scope"`
	Type          string         `json:"type"`
	AssetID       string         `json:"asset_id"`
	ServiceID     string         `json:"service_id"`
	ComponentID   string         `json:"component_id"`
	Seen          string         `json:"seen"`
	Fingerprint   string         `json:"fingerprint"`
	File          string         `json:"file"`
	Scanner       string         `json:"scanner"`
	Started       string         `json:"started"`
	Ended         string         `json:"ended"`
	Hosts         int            `json:"hosts"`
	Coverage      string         `json:"coverage"`
	Depth         int            `json:"depth"`
	Path          string         `json:"path"`
	Port          int            `json:"port"`
	Protocol      string         `json:"protocol"`
	Name          string         `json:"name"`
	Product       string         `json:"product"`
	Version       string         `json:"version"`
	Notes         string         `json:"notes"`
	Overrides     map[string]any `json:"overrides"`
	Identity      *identity      `json:"identity"`
	Verification  *verification  `json:"verification"`
	SubjectID     string         `json:"subject_id"`
	Action        string         `json:"action"`
	ApprovedModel string         `json:"approved_model"`
	Reasons       []string       `json:"reasons"`
	Claim         *struct {
		CheckID      string   `json:"check_id"`
		Title        string   `json:"title"`
		Severity     string   `json:"severity"`
		Product      string   `json:"product"`
		CPE          string   `json:"cpe"`
		Version      string   `json:"version"`
		CVE          []string `json:"cve"`
		FixedVersion string   `json:"fixed_version"`
	} `json:"claim"`
	Asset *struct {
		ID        string   `json:"id"`
		ServiceID string   `json:"service_id"`
		Hostname  string   `json:"hostname"`
		Aliases   []string `json:"aliases"`
		IPs       []string `json:"ips"`
		MACs      []string `json:"macs"`
		Site      string   `json:"site"`
		Type      string   `json:"type"`
	} `json:"asset"`
	Review *review `json:"review"`
	Source *struct {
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
		var head struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &head); err != nil {
			t.Fatalf("output line is not a record: %v\n%s", err, line)
		}
		// `component get` carries the related evidence as shared
		// observation records; component readers skip them.
		if head.Kind == "observation" {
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
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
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
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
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
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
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
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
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
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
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

func TestVerifyRejectAndTodo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test", "--ip", "192.0.2.10")
	mustRun(t, path, "component", "add", "--type", "software", "--asset", "A-001",
		"--product", "nginx", "--version", "1.0", "--unverified")

	got := runInvoke(t, path, "component", "get", "--todo")
	if got.code != 0 || len(records(t, got.stdout)) != 1 {
		t.Fatalf("unverified to-do = %d, %s", got.code, got.stdout)
	}
	got = runInvoke(t, path, "component", "verify", "C-001", "--note", "checked the version page")
	if got.code != 0 {
		t.Fatalf("verify = %d, %q", got.code, got.stderr)
	}
	rec := records(t, got.stdout)[0]
	if rec.Verification == nil || rec.Verification.State != "verified" ||
		rec.Verification.Note != "checked the version page" || rec.Verification.At == "" ||
		rec.Verification.Identity == nil || rec.Verification.Identity.Version != "1.0" {
		t.Fatalf("verification = %#v", rec.Verification)
	}
	if rec.Review == nil || rec.Review.Todo {
		t.Fatalf("verified component is still to do: %#v", rec.Review)
	}
	got = runInvoke(t, path, "component", "get", "--todo")
	if got.code != 0 || len(records(t, got.stdout)) != 0 {
		t.Fatalf("verified component stays on the to-do list: %s", got.stdout)
	}

	got = runInvoke(t, path, "component", "verify", "C-001", "--version", "1.1", "--note", "corrected")
	if got.code != 0 {
		t.Fatalf("verify --version = %d, %q", got.code, got.stderr)
	}
	rec = records(t, got.stdout)[0]
	if rec.Overrides["version"] != "1.1" || rec.Identity.Version != "1.1" ||
		rec.Verification.Identity.Version != "1.1" {
		t.Fatalf("verify --version = %#v, %#v", rec.Overrides, rec.Identity)
	}
	got = runInvoke(t, path, "component", "unset", "C-001", "version")
	if got.code != 0 {
		t.Fatalf("unset = %d, %q", got.code, got.stderr)
	}
	rec = records(t, got.stdout)[0]
	if rec.Identity.Version != "1.0" || rec.Review == nil || !rec.Review.Todo ||
		!strings.Contains(strings.Join(rec.Review.Reasons, ","), "verified identity changed") {
		t.Fatalf("changed verified identity = %#v, %#v", rec.Identity, rec.Review)
	}

	got = runInvoke(t, path, "component", "reject", "C-001", "--note", "stale registry entry")
	if got.code != 0 {
		t.Fatalf("reject = %d, %q", got.code, got.stderr)
	}
	rec = records(t, got.stdout)[0]
	if rec.Verification == nil || rec.Verification.State != "rejected" ||
		rec.Verification.Note != "stale registry entry" || rec.Verification.Identity == nil {
		t.Fatalf("rejection = %#v", rec.Verification)
	}
	if rec.Review == nil {
		t.Fatalf("rejection has no derived review: %#v", rec)
	}
	got = runInvoke(t, path, "list", "--kind", "component")
	if got.code != 0 || len(records(t, got.stdout)) != 1 {
		t.Fatalf("rejection removed the component: %s", got.stdout)
	}
	got = runInvoke(t, path, "list", "--kind", "observation")
	if got.code != 0 || len(records(t, got.stdout)) != 1 {
		t.Fatalf("rejection changed the sightings: %s", got.stdout)
	}

	for _, command := range []string{"verify", "reject"} {
		got = runInvoke(t, path, "component", command, "C-001")
		if got.code != 2 || !strings.Contains(got.stderr, "needs --note") {
			t.Fatalf("%s without a note = %d, %q", command, got.code, got.stderr)
		}
		got = runInvoke(t, path, "component", command, "C-999", "--note", "checked")
		if got.code != 1 || !strings.Contains(got.stderr, "no component C-999") {
			t.Fatalf("%s unknown = %d, %q", command, got.code, got.stderr)
		}
	}
}

func TestIfRevRefusesStaleChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test")
	mustRun(t, path, "component", "add", "--type", "software", "--asset", "A-001",
		"--product", "nginx", "--version", "1.0", "--unverified")

	got := runInvoke(t, path, "component", "get", "C-001")
	rev := records(t, got.stdout)[0].Rev
	if rev == "" {
		t.Fatal("component get printed no rev")
	}
	stale := "0" + rev[1:]
	if stale == rev {
		stale = "1" + rev[1:]
	}

	got = runInvoke(t, path, "component", "verify", "C-001", "--if-rev", stale, "--note", "checked")
	if got.code != 3 || !strings.Contains(got.stderr, "changed since it was read") {
		t.Fatalf("stale verify = %d, %q; want exit 3 and changed since it was read", got.code, got.stderr)
	}
	got = runInvoke(t, path, "component", "get", "C-001")
	if rec := records(t, got.stdout)[0]; rec.Verification == nil || rec.Verification.State != "unverified" {
		t.Fatalf("stale verify changed the decision: %#v", rec.Verification)
	}

	got = runInvoke(t, path, "component", "verify", "C-001", "--if-rev", rev, "--note", "checked the version page")
	if got.code != 0 {
		t.Fatalf("verify with the read rev = %d, %q", got.code, got.stderr)
	}
	got = runInvoke(t, path, "component", "get", "C-001")
	rec := records(t, got.stdout)[0]
	if rec.Verification == nil || rec.Verification.State != "verified" {
		t.Fatalf("verify with the read rev = %#v", rec.Verification)
	}

	got = runInvoke(t, path, "component", "set", "C-001", "version", "1.1", "--if-rev", stale)
	if got.code != 3 || !strings.Contains(got.stderr, "changed since it was read") {
		t.Fatalf("stale set = %d, %q; want exit 3", got.code, got.stderr)
	}
	got = runInvoke(t, path, "component", "set", "C-001", "version", "1.1", "--if-rev", rec.Rev)
	if got.code != 0 {
		t.Fatalf("set with the read rev = %d, %q", got.code, got.stderr)
	}
	got = runInvoke(t, path, "component", "reject", "C-001", "C-002", "--if-rev", rev, "--note", "checked")
	if got.code != 2 || !strings.Contains(got.stderr, "one component at a time") {
		t.Fatalf("verify several with --if-rev = %d, %q; want exit 2", got.code, got.stderr)
	}
}

// TestWriteFailuresUseTheUnavailableExit checks the command's own outcome
// rule: a target that changed after the load, or a write that cannot complete,
// exits 3 and writes nothing.
func TestWriteFailuresUseTheUnavailableExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test")
	s, problems, err := store.Load(path)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load = %v, %#v", err, problems)
	}
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "db01.example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"kind":"inventory-asset","schema_version":1,"id":"A-002","hostname":"other.example.test"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := command("test", "", "")
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err = finish(cmd, s, s.Records()...)
	var exit *cli.ExitError
	if !errors.As(err, &exit) || exit.Code != cli.ExitUnavailable {
		t.Fatalf("finish on a changed file = %v, want exit 3", err)
	}
	if !strings.Contains(stdout.String(), `"rule":"rev"`) {
		t.Errorf("problem record = %s, want the rev rule", stdout.String())
	}

	missingDir := filepath.Join(t.TempDir(), "missing")
	broken := &store.Store{Path: missingDir}
	err = finish(cmd, broken)
	if !errors.As(err, &exit) || exit.Code != cli.ExitUnavailable {
		t.Fatalf("finish on an unusable target = %v, want exit 3", err)
	}
}

// TestComponentViewCarriesTypedReviewFlags pins the component view's review
// contract: the booleans a consumer groups by travel with the words a person
// reads, and the newest applicable assessment is the one attached.
func TestComponentViewCarriesTypedReviewFlags(t *testing.T) {
	path := copyTestdata(t, "verification.jsonl")
	changed := show(t, path, "C-001")
	if changed.ViewVersion != ComponentViewVersion || changed.Review == nil ||
		!changed.Review.Todo || !changed.Review.Changed || !changed.Review.Stale {
		t.Fatalf("changed verified component review = %#v", changed.Review)
	}
	seenAgain := show(t, path, "C-002")
	if seenAgain.Review == nil || !seenAgain.Review.SeenAgain || seenAgain.Review.Unverified {
		t.Fatalf("rejected component seen again review = %#v", seenAgain.Review)
	}
	unverified := show(t, path, "C-003")
	if unverified.Review == nil || !unverified.Review.Unverified || !unverified.Review.Todo {
		t.Fatalf("unverified component review = %#v", unverified.Review)
	}
}

func TestComponentViewUsesTheNewestApplicableAssessment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	data := strings.Join([]string{
		`{"kind":"inventory-asset","schema_version":1,"id":"A-001","hostname":"web01.example.test"}`,
		`{"kind":"inventory-component","schema_version":1,"id":"C-001","type":"software","asset_id":"A-001","verification":{"state":"verified","at":"2026-01-02","note":"checked","identity":{"asset_id":"A-001","product":"nginx","version":"1.0"}}}`,
		`{"kind":"inventory-observation","schema_version":1,"id":"O-001","source":{"type":"nessus"},"seen":"2026-01-01","asset_id":"A-001","component_id":"C-001","identity":{"product":"nginx","version":"1.0"}}`,
		// File order is deliberately newest first: the command still picks
		// the newest by assessed_at, not the first line.
		`{"kind":"inventory-assessment","schema_version":1,"id":"AS-002","subject_id":"C-001","assessed":{"asset_id":"A-001","product":"nginx","version":"1.0"},"action":"upgrade","assessed_at":"2026-03-01T10:00:00Z"}`,
		`{"kind":"inventory-assessment","schema_version":1,"id":"AS-001","subject_id":"C-001","assessed":{"asset_id":"A-001","product":"nginx","version":"1.0"},"action":"update","assessed_at":"2026-01-01T10:00:00Z"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	got := show(t, path, "C-001")
	if got.Review == nil || len(got.Review.Assessment) == 0 {
		t.Fatalf("no assessment attached: %#v", got.Review)
	}
	var a struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal(got.Review.Assessment, &a); err != nil {
		t.Fatal(err)
	}
	if a.ID != "AS-002" || a.Action != "upgrade" {
		t.Fatalf("attached assessment = %#v, want the newest", a)
	}
}

func TestComponentNoteThroughSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test")
	mustRun(t, path, "component", "add", "--type", "software", "--asset", "A-001",
		"--product", "nginx", "--version", "1.0", "--unverified")

	got := runInvoke(t, path, "component", "set", "C-001", "notes", "asked the owner")
	if got.code != 0 {
		t.Fatalf("set notes = %d, %q", got.code, got.stderr)
	}
	rec := records(t, got.stdout)[0]
	if rec.Notes != "asked the owner" || rec.Verification.State != "unverified" ||
		rec.Identity == nil || rec.Identity.Version != "1.0" {
		t.Fatalf("set notes = %#v", rec)
	}
	got = runInvoke(t, path, "component", "unset", "C-001", "notes")
	if got.code != 0 || records(t, got.stdout)[0].Notes != "" {
		t.Fatalf("unset notes = %d, %q, %s", got.code, got.stderr, got.stdout)
	}
}

func TestBulkAddFromFile(t *testing.T) {
	fixture := filepath.Join("..", "..", "testdata", "bulk-components.jsonl")
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, path, "init")
	mustRun(t, path, "asset", "add", "--hostname", "web01.example.test")

	got := runInvoke(t, path, "component", "add", "--from", fixture)
	if got.code != 2 || !strings.Contains(got.stderr, "--verified or --unverified") {
		t.Fatalf("bulk add without a terminal = %d, %q", got.code, got.stderr)
	}
	got = runInvoke(t, path, "component", "get")
	if got.code != 0 || len(records(t, got.stdout)) != 0 {
		t.Fatalf("a refused bulk addition wrote components: %s", got.stdout)
	}

	got = runInvoke(t, path, "component", "add", "--from", fixture, "--unverified")
	if got.code != 0 {
		t.Fatalf("bulk add = %d, %q", got.code, got.stderr)
	}
	added := records(t, got.stdout)
	if len(added) != 2 || added[0].Verification.State != "unverified" || added[1].Verification.State != "unverified" {
		t.Fatalf("bulk unverified = %#v", added)
	}
	got = runInvoke(t, path, "component", "get", "--todo")
	if got.code != 0 || len(records(t, got.stdout)) != 2 {
		t.Fatalf("bulk unverified to-do = %s", got.stdout)
	}

	verifiedPath := filepath.Join(t.TempDir(), "assetlist.jsonl")
	mustRun(t, verifiedPath, "init")
	mustRun(t, verifiedPath, "asset", "add", "--hostname", "web01.example.test")
	got = runInvoke(t, verifiedPath, "component", "add", "--from", fixture, "--verified")
	if got.code != 0 {
		t.Fatalf("bulk verified add = %d, %q", got.code, got.stderr)
	}
	added = records(t, got.stdout)
	if len(added) != 2 {
		t.Fatalf("bulk verified = %#v", added)
	}
	for _, rec := range added {
		if rec.Verification.State != "verified" || rec.Review == nil || rec.Review.Todo {
			t.Fatalf("bulk verified component = %#v", rec)
		}
	}
	got = runInvoke(t, verifiedPath, "component", "get", "--todo")
	if got.code != 0 || len(records(t, got.stdout)) != 0 {
		t.Fatalf("bulk verified to-do = %s", got.stdout)
	}
}

func TestAskBulk(t *testing.T) {
	cases := []struct {
		answer        string
		verified, run bool
	}{
		{"y\n", true, true},
		{"yes\n", true, true},
		{"n\n", false, true},
		{"no\n", false, true},
		{"\n", false, true},
		{"", false, false},
	}
	for _, c := range cases {
		var out bytes.Buffer
		verified, run := askBulk(3, strings.NewReader(c.answer), &out)
		if verified != c.verified || run != c.run {
			t.Errorf("askBulk(%q) = %v, %v; want %v, %v", c.answer, verified, run, c.verified, c.run)
		}
		if !strings.Contains(out.String(), "Add 3 items as verified?") {
			t.Errorf("question = %q", out.String())
		}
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

// TestComponentViewMatchesPublishedSchema keeps the emitted view and the
// published schema in step: every required member is present, view_version is
// 1, and the review flags are booleans a consumer can group by.
func TestComponentViewMatchesPublishedSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "inventory-component-view.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	got := runInvoke(t, copyTestdata(t, "verification.jsonl"), "component", "get")
	if got.code != 0 {
		t.Fatalf("component get = %d, %q", got.code, got.stderr)
	}
	seen := 0
	for _, line := range strings.Split(strings.TrimSpace(got.stdout), "\n") {
		var object map[string]any
		if err := json.Unmarshal([]byte(line), &object); err != nil {
			t.Fatal(err)
		}
		if object["kind"] != "inventory-component" {
			continue
		}
		seen++
		for _, member := range schema.Required {
			if _, ok := object[member]; !ok {
				t.Errorf("view lacks required member %q: %s", member, line)
			}
		}
		if object["view_version"] != float64(ComponentViewVersion) {
			t.Errorf("view_version = %v", object["view_version"])
		}
		review, ok := object["review"].(map[string]any)
		if !ok {
			t.Fatalf("review is not an object: %s", line)
		}
		for _, field := range []string{"todo", "unverified", "changed", "seen_again", "stale", "not_seen"} {
			if value, ok := review[field]; ok {
				if _, boolValue := value.(bool); !boolValue {
					t.Errorf("review.%s = %T, want a boolean", field, value)
				}
			}
		}
	}
	if seen != 5 {
		t.Fatalf("checked %d component views, want 5", seen)
	}
}
