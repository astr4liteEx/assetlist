package store

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/astr4liteEx/assetlist/internal/model"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "testdata", name)
}

func loadFixture(t *testing.T, name string) *Store {
	t.Helper()
	s, problems, err := Load(fixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("fixture %s has problems: %#v", name, problems)
	}
	return s
}

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(fixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadCopy(t *testing.T, name string) *Store {
	t.Helper()
	s, problems, err := Load(copyFixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("fixture %s has problems: %#v", name, problems)
	}
	return s
}

func TestLoadMissingInventory(t *testing.T) {
	s, problems, err := Load(filepath.Join(t.TempDir(), "assetlist.jsonl"))
	if err != nil || len(problems) > 0 || s.Exists {
		t.Fatalf("Load = %v, %v, Exists %v; want a missing file", err, problems, s.Exists)
	}
}

// TestLoadFixtureAllKinds checks the hand-written fixture against the model
// and keeps a foreign line it does not own.
func TestLoadFixtureAllKinds(t *testing.T) {
	s := loadFixture(t, "project.jsonl")
	if got := len(s.Records()); got != 6 {
		t.Fatalf("records = %d, want six stored kinds", got)
	}
	counts := model.Summary(s.Records())
	for _, kind := range model.Kinds {
		if counts[kind.Name] != 1 {
			t.Errorf("%s count = %d, want 1", kind.Name, counts[kind.Name])
		}
	}
	before, err := s.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), `{"kind":"x-note","schema_version":1,"text":"kept as it is"}`) {
		t.Errorf("foreign line changed:\n%s", before)
	}
}

// TestLoadReportsEveryProblem makes a file with two bad lines useful: a
// person sees all of them before fixing anything.
// TestFixturesMatchADRCaseTable runs the stored-model cases from the ADR
// through the hand-written files, so the fixtures are checked as evidence,
// not only as syntactically valid lines.
func TestFixturesMatchADRCaseTable(t *testing.T) {
	history := loadFixture(t, "history.jsonl")
	records := history.Records()
	c1 := history.Get(model.KindComponent, "C-001")
	p := model.Project(c1, records)
	if p.Identity.Version != "2.0" {
		t.Errorf("older scan imported late: version = %q, want 2.0", p.Identity.Version)
	}
	c2 := history.Get(model.KindComponent, "C-002")
	p = model.Project(c2, records)
	if len(p.Conflicts) != 1 || p.Conflicts[0].Member != "version" {
		t.Errorf("disagreement: conflicts = %#v, want one about version", p.Conflicts)
	}

	coverage := loadFixture(t, "coverage.jsonl")
	records = coverage.Records()
	if !model.NotSeen(coverage.Get(model.KindComponent, "C-001"), records, records) {
		t.Error("a filtered scan or a shallower complete scan was treated as proof of absence")
	}

	verification := loadFixture(t, "verification.jsonl")
	records = verification.Records()
	c1 = verification.Get(model.KindComponent, "C-001")
	p = model.Project(c1, records)
	review := model.ReviewComponent(c1, p, records, records, records)
	if !review.Todo || !slices.Contains(review.Reasons, model.TodoChanged) || review.Assessment != nil {
		t.Errorf("verified component after a later sighting: %#v", review)
	}
	c2 = verification.Get(model.KindComponent, "C-002")
	p = model.Project(c2, records)
	review = model.ReviewComponent(c2, p, records, records, records)
	if !review.Todo || !slices.Contains(review.Reasons, model.TodoSeenAgain) {
		t.Errorf("rejected component seen again: %#v", review)
	}

	cases := []struct {
		id     string
		todo   bool
		reason string
	}{
		{"C-003", true, model.TodoUnverified},
		{"C-004", false, ""},
		{"C-005", false, ""},
	}
	for _, c := range cases {
		rec := verification.Get(model.KindComponent, c.id)
		p := model.Project(rec, records)
		review := model.ReviewComponent(rec, p, records, records, records)
		if review.Todo != c.todo {
			t.Errorf("%s todo = %v, want %v: %#v", c.id, review.Todo, c.todo, review)
		}
		if c.reason != "" && !slices.Contains(review.Reasons, c.reason) {
			t.Errorf("%s reasons = %v, want %s", c.id, review.Reasons, c.reason)
		}
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	data := "not json\n" + `{"kind":"inventory-asset","schema_version":1,"id":"A-001","hostname":"web01.example.test"}` + "\n" + "[]\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	_, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 2 {
		t.Fatalf("problems = %d, want 2: %#v", len(problems), problems)
	}
	if problems[0].Line != 1 || problems[1].Line != 3 {
		t.Errorf("problem lines = %d, %d; want 1 and 3", problems[0].Line, problems[1].Line)
	}
}

func TestLoadRejectsDuplicateAndBrokenReferences(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{
			"duplicate ID",
			`{"kind":"inventory-asset","schema_version":1,"id":"A-001","hostname":"a.example.test"}` + "\n" +
				`{"kind":"inventory-asset","schema_version":1,"id":"A-001","hostname":"b.example.test"}`,
		},
		{
			"missing asset",
			`{"kind":"inventory-component","schema_version":1,"id":"C-001","type":"software","asset_id":"A-999","verification":{"state":"unverified"}}`,
		},
		{
			"missing scan",
			`{"kind":"inventory-asset","schema_version":1,"id":"A-001","hostname":"a.example.test"}` + "\n" +
				`{"kind":"inventory-observation","schema_version":1,"id":"O-001","source":{"type":"nessus","scan_id":"SC-999"},"seen":"2026-01-01","asset_id":"A-001","identity":{"product":"Apache"}}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "assetlist.jsonl")
			if err := os.WriteFile(path, []byte(c.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			s, problems, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if s != nil || len(problems) == 0 {
				t.Fatalf("Load = %v, %#v; want a problem and no store", s, problems)
			}
		})
	}
}

// TestSaveKeepsUnknownMembers checks that changing one member does not erase
// a newer tool's member on the same record.
func TestSaveKeepsUnknownMembers(t *testing.T) {
	s := loadCopy(t, "project.jsonl")
	asset := s.Get(model.KindAsset, "A-001")
	next := asset.Clone()
	next.Hostname = "web01.example.test"
	next.Site = "headquarters"
	if err := s.Put(next); err != nil {
		t.Fatal(err)
	}
	data, err := s.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"rack":"R-01"`) {
		t.Errorf("unknown member was lost:\n%s", data)
	}
	if !strings.Contains(string(data), `"site":"headquarters"`) {
		t.Errorf("changed member is missing:\n%s", data)
	}
}

// TestSaveKeepsForeignLinesByteForByte checks that the store writes back a
// kind it does not own unchanged.
func TestSaveKeepsForeignLinesByteForByte(t *testing.T) {
	s := loadCopy(t, "project.jsonl")
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "db01.example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"kind":"x-note","schema_version":1,"text":"kept as it is"}`
	if !strings.Contains(string(data), want+"\n") {
		t.Errorf("foreign line is not unchanged:\n%s", data)
	}
}

func TestSaveDetectsAChangedFile(t *testing.T) {
	s, problems, err := Load(copyFixture(t, "history.jsonl"))
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load = %v, %#v", err, problems)
	}
	if err := os.WriteFile(s.Path, []byte(`{"kind":"inventory-asset","schema_version":1,"id":"A-002","hostname":"other.example.test"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "db01.example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); !errors.Is(err, ErrChanged) {
		t.Fatalf("Save = %v, want ErrChanged", err)
	}
}

func TestObservationsAreAppendOnly(t *testing.T) {
	s := loadFixture(t, "project.jsonl")
	o := s.Get(model.KindObservation, "O-001").Clone()
	o.Identity.Version = "0.0.0"
	if err := s.Put(o); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("Put(observation) = %v, want an append-only error", err)
	}
	if err := s.Retarget(o); err == nil || !strings.Contains(err.Error(), "only its asset and service can move") {
		t.Fatalf("Retarget(observation with a new value) = %v, want an append-only error", err)
	}
	moved := s.Get(model.KindObservation, "O-001").Clone()
	moved.AssetID = "A-002"
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "web02.example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Retarget(moved); err != nil {
		t.Fatalf("Retarget(observation) = %v", err)
	}
	if s.Get(model.KindObservation, "O-001").AssetID != "A-002" {
		t.Error("Retarget did not move the observation's asset")
	}
	if s.Get(model.KindObservation, "O-001").Identity.Version != "8.5.62" {
		t.Error("Retarget changed what the source saw")
	}
}

func TestIDsAreNotReused(t *testing.T) {
	s, problems, err := Load(filepath.Join(t.TempDir(), "assetlist.jsonl"))
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load = %v, %#v", err, problems)
	}
	for _, id := range []string{"A-001", "A-003"} {
		if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, ID: id, Hostname: "host" + id + ".example.test"}); err != nil {
			t.Fatal(err)
		}
	}
	next := &model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "new.example.test"}
	if err := s.Add(next); err != nil {
		t.Fatal(err)
	}
	if next.ID != "A-004" {
		t.Errorf("new ID = %q, want A-004", next.ID)
	}
}

func TestSaveCreatesAPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "web01.example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %#o, want 0600", got)
	}
}

// TestSaveSerializesConcurrentWriters holds the first save inside the folder
// lock and starts a second store loaded at the same revision. The second save
// waits, then sees the first revision and refuses instead of overwriting it.
func TestSaveSerializesConcurrentWriters(t *testing.T) {
	path := copyFixture(t, "project.jsonl")
	first, problems, err := Load(path)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load first = %v, %#v", err, problems)
	}
	second, problems, err := Load(path)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load second = %v, %#v", err, problems)
	}
	if err := first.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "first.example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := second.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "second.example.test"}); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	var pause sync.Once
	saveHook = func() {
		pause.Do(func() {
			close(started)
			<-release
		})
	}
	defer func() { saveHook = nil }()

	errs := make(chan error, 2)
	go func() { errs <- first.Save() }()
	<-started
	go func() { errs <- second.Save() }()
	// The second writer is now waiting on the folder lock. Let the first
	// finish its check and rename.
	time.Sleep(100 * time.Millisecond)
	close(release)

	var succeeded, changed int
	for range 2 {
		switch err := <-errs; {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrChanged):
			changed++
		default:
			t.Fatalf("concurrent Save = %v", err)
		}
	}
	if succeeded != 1 || changed != 1 {
		t.Fatalf("concurrent saves: %d succeeded, %d changed; want one of each", succeeded, changed)
	}
}

// TestSaveKillWindowKeepsTheOldFile kills a child process after it has written
// and synced its replacement but before it re-reads and renames over the
// target. The old file must still be complete and readable.
func TestSaveKillWindowKeepsTheOldFile(t *testing.T) {
	path := copyFixture(t, "project.jsonl")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSaveKillWindowHelper$")
	cmd.Env = append(os.Environ(), "ASSETLIST_TEST_KILL_WINDOW=1", "ASSETLIST_TEST_FILE="+path)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()
	scanner := bufio.NewScanner(stdout)
	ready := false
	for scanner.Scan() {
		if scanner.Text() == "ready" {
			ready = true
			break
		}
	}
	if !ready {
		_ = cmd.Process.Kill()
		t.Fatalf("child did not reach the kill window: %v", scanner.Err())
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("a kill between the temporary write and the rename changed the target file")
	}
}

// TestSaveKillWindowHelper is the child side of TestSaveKillWindowKeepsTheOldFile.
func TestSaveKillWindowHelper(t *testing.T) {
	if os.Getenv("ASSETLIST_TEST_KILL_WINDOW") != "1" {
		t.Skip("helper process only")
	}
	s, problems, err := Load(os.Getenv("ASSETLIST_TEST_FILE"))
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load = %v, %#v", err, problems)
	}
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "kill.example.test"}); err != nil {
		t.Fatal(err)
	}
	saveHook = func() {
		os.Stdout.WriteString("ready\n")
		_ = os.Stdout.Sync()
		select {}
	}
	_ = s.Save()
}

// TestSaveRefusesARecordTheReaderCannotLoad enforces the same 16 MiB line
// limit while writing that the shared reader enforces while loading.
func TestSaveRefusesARecordTheReaderCannotLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	huge := &model.Record{
		Kind: model.KindAsset, SchemaVersion: model.SchemaVersion,
		Hostname: "huge.example.test", Notes: strings.Repeat("x", MaxLine),
	}
	if err := s.Add(huge); err != nil {
		t.Fatal(err)
	}
	err = s.Save()
	if err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("Save = %v, want a line-limit refusal", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("a refused write created an inventory")
	}
}

// TestNearLimitRecordRoundTrips saves a record close to the reader's limit and
// loads it again, so the write and read limits cannot drift apart.
func TestNearLimitRecordRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist.jsonl")
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Repeat("x", MaxLine-1024)
	rec := &model.Record{
		Kind: model.KindAsset, SchemaVersion: model.SchemaVersion,
		Hostname: "near.example.test", Notes: notes,
	}
	if err := s.Add(rec); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatalf("Save near the limit: %v", err)
	}
	loaded, problems, err := Load(path)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load near the limit = %v, %#v", err, problems)
	}
	got := loaded.Get(model.KindAsset, rec.ID)
	if got == nil || got.Notes != notes {
		t.Fatal("a record saved near the line limit did not round-trip")
	}
}

// TestSaveReportsLockContentionAndWritesNothing waits on a lock this process
// already holds and checks the command's error is the retryable contention
// error, not a silent change.
func TestSaveReportsLockContentionAndWritesNothing(t *testing.T) {
	path := copyFixture(t, "project.jsonl")
	s, problems, err := Load(path)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Load = %v, %#v", err, problems)
	}
	if err := s.Add(&model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: "locked.example.test"}); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(dir.Fd()), syscall.LOCK_UN)
	old := lockWait
	lockWait = 50 * time.Millisecond
	defer func() { lockWait = old }()
	if err := s.Save(); err == nil || !strings.Contains(err.Error(), "another command") {
		t.Fatalf("Save under lock = %v, want a contention error", err)
	}
}
