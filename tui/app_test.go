package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	shared "github.com/astr4liteEx/chainkit/tui"
)

var update = flag.Bool("update", false, "rewrite the text goldens")

type fakeRunner struct {
	outputs map[string]Result
	calls   [][]string
	fail    func(args []string) (Result, bool)
}

func (f *fakeRunner) Run(_ context.Context, args []string) Result {
	f.calls = append(f.calls, append([]string(nil), args...))
	if f.fail != nil {
		if result, ok := f.fail(args); ok {
			result.Args = append([]string(nil), args...)
			return result
		}
	}
	if result, ok := f.outputs[key(args)]; ok {
		result.Args = append([]string(nil), args...)
		return result
	}
	return Result{Args: append([]string(nil), args...)}
}

func key(args []string) string { return strings.Join(args, " ") }

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func fixtureOutputs(t *testing.T) map[string]Result {
	t.Helper()
	return map[string]Result{
		"component get":                     {Stdout: readFixture(t, "components.jsonl")},
		"asset get":                         {Stdout: readFixture(t, "assets.jsonl")},
		"list --kind inventory-service":     {Stdout: readFixture(t, "services.jsonl")},
		"list --kind inventory-observation": {Stdout: readFixture(t, "observations.jsonl")},
		"list --kind inventory-scan":        {Stdout: readFixture(t, "scans.jsonl")},
		"summary":                           {Stdout: readFixture(t, "summary.jsonl")},
	}
}

func fixtureData(t *testing.T) Data {
	t.Helper()
	var data Data
	for _, step := range []struct {
		name string
		into any
	}{
		{"components.jsonl", &data.Components},
		{"assets.jsonl", &data.Assets},
		{"services.jsonl", &data.Services},
		{"observations.jsonl", &data.Observations},
		{"scans.jsonl", &data.Scans},
		{"summary.jsonl", &data.Summaries},
	} {
		if _, err := decodeLines(readFixture(t, step.name), step.into); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}
	data.Index()
	return data
}

func testTheme(t *testing.T) shared.Theme {
	t.Helper()
	theme, problems := shared.ThemeByName("terminal", t.TempDir(), shared.ProfileNone)
	if len(problems) > 0 {
		t.Fatalf("theme problems: %v", problems)
	}
	return theme
}

func newTestApp(t *testing.T) (*App, *fakeRunner) {
	t.Helper()
	runner := &fakeRunner{outputs: fixtureOutputs(t)}
	a := New(runner, testTheme(t))
	a.SetSize(100, 32)
	a.SetFile("assetlist.jsonl")
	a.SetClip(&bytes.Buffer{})
	a.applyLoaded(loadedMsg{data: fixtureData(t)})
	return a, runner
}

func screen(a *App) string { return ansi.Strip(a.View().Content) }

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v (run `go test -update`)", path, err)
	}
	if got != string(want) {
		t.Errorf("%s does not match the golden (run `go test -update` if the change is intended)\ngot:\n%s", name, got)
	}
}

func TestLoadUsesThePublicCommands(t *testing.T) {
	runner := &fakeRunner{outputs: fixtureOutputs(t)}
	data, warnings, err := loadWith(runner, context.Background(), SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"component get",
		"asset get",
		"list --kind inventory-service",
		"list --kind inventory-observation",
		"list --kind inventory-scan",
		"summary",
	}
	if len(runner.calls) != len(want) {
		t.Fatalf("calls = %v, want %v", runner.calls, want)
	}
	for i, call := range runner.calls {
		if key(call) != want[i] {
			t.Errorf("call %d = %v, want %s", i, call, want[i])
		}
	}
	if len(warnings) != 0 {
		t.Errorf("base warnings = %v", warnings)
	}
	if len(data.SummaryWarnings) != 1 || !strings.Contains(data.SummaryWarnings[0], "unverified component was left out") {
		t.Errorf("summary warnings = %v", data.SummaryWarnings)
	}
	if len(data.Components) != 4 || len(data.Assets) != 2 || len(data.Services) != 1 || len(data.Observations) != 5 || len(data.Scans) != 2 || len(data.Summaries) != 2 {
		t.Fatalf("loaded %d components, %d assets, %d services, %d observations, %d summary rows",
			len(data.Components), len(data.Assets), len(data.Services), len(data.Observations), len(data.Summaries))
	}
	if data.Summaries[0].Product != "Debian" || data.Summaries[0].Targets[0].Hostname != "db01.example.test" {
		t.Errorf("first summary row = %#v", data.Summaries[0])
	}
	if got := data.Summaries[0].Title(); got != "Debian 12" {
		t.Errorf("summary title = %q", got)
	}
	if got := data.Summaries[0].CVEsText(); got != "1 · worst medium" {
		t.Errorf("CVEs text = %q", got)
	}
	if got := data.Summaries[1].EOL(); got != "2024-03-31" {
		t.Errorf("EOL = %q", got)
	}
	if got := data.Component("C-002").Title(); got != "nginx 1.24.0" {
		t.Errorf("title = %q", got)
	}
	if got := data.ComponentPlace(data.Component("C-001")); !strings.Contains(got, "web01.example.test") || !strings.Contains(got, "tcp/443") {
		t.Errorf("place = %q", got)
	}
	if severity, rank := data.WorstSeverity("C-001"); severity != "high" || rank != 1 {
		t.Errorf("severity = %q, %d", severity, rank)
	}
	if got := data.ComponentsOn("A-001"); len(got) != 3 {
		t.Errorf("components on A-001 = %d", len(got))
	}
}

func TestLoadSkipsProblemRecordsAndReportsBadLines(t *testing.T) {
	runner := &fakeRunner{outputs: map[string]Result{
		"component get":                     {Stdout: readFixture(t, "components.jsonl") + `{"kind":"problem","rule":"input","message":"one bad line"}` + "\n"},
		"asset get":                         {Stdout: readFixture(t, "assets.jsonl")},
		"list --kind inventory-service":     {Stdout: readFixture(t, "services.jsonl")},
		"list --kind inventory-observation": {Stdout: readFixture(t, "observations.jsonl")},
	}}
	data, warnings, err := loadWith(runner, context.Background(), SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Components) != 4 || len(warnings) != 1 || !strings.Contains(warnings[0], "one bad line") {
		t.Fatalf("components = %d, warnings = %v", len(data.Components), warnings)
	}

	bad := &fakeRunner{outputs: map[string]Result{"component get": {Stdout: "not a record\n"}}}
	if _, _, err := loadWith(bad, context.Background(), SummaryOptions{}); err == nil || !strings.Contains(err.Error(), "component get") {
		t.Fatalf("bad line error = %v", err)
	}
}

func TestViewsGolden(t *testing.T) {
	cases := []struct {
		name string
		set  func(*App)
		file string
	}{
		{"Review", func(a *App) { a.switchSpace(SpaceReview) }, "review.golden"},
		{"Inventory assets", func(a *App) {
			a.switchView(ViewAssets)
			a.inv.expanded["A-001"] = true
			a.buildInventory()
			a.selectInventory("A-001")
		}, "inventory-assets.golden"},
		{"Inventory components", func(a *App) { a.switchView(ViewComponents) }, "inventory-components.golden"},
		{"Report", func(a *App) { a.switchView(ViewReport) }, "report.golden"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, _ := newTestApp(t)
			c.set(a)
			checkGolden(t, c.file, screen(a))
		})
	}
}

func TestInspectGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchSpace(SpaceReview)
	a.review.table.Select(1)
	a.inspect()
	if !a.inspectOpen {
		t.Fatal("inspect did not open the inspector")
	}
	if text := screen(a); !strings.Contains(text, "╭─ C-003  OpenSSH 9.3") || !strings.Contains(text, "Evidence (1)") {
		t.Fatalf("the on-demand inspector is missing:\n%s", text)
	}
	checkGolden(t, "review-inspect.golden", screen(a))
}

func TestInventoryInspectGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.inspect()
	if text := screen(a); !strings.Contains(text, "╭─ A-001  web01.example.test") {
		t.Fatalf("the Inventory inspector is missing:\n%s", text)
	}
	checkGolden(t, "assetlist-inspect.golden", screen(a))
}

func TestReportInspectGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewReport)
	a.inspect()
	if text := screen(a); !strings.Contains(text, "╭─ SUM-48edab0a35c2a35a  Debian 12") {
		t.Fatalf("the Report inspector is missing:\n%s", text)
	}
	checkGolden(t, "report-inspect.golden", screen(a))
}

func TestReportNarrowGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.SetSize(50, 20)
	a.switchView(ViewReport)
	if text := screen(a); !strings.Contains(text, "AFFECTED ASSETS") || strings.Contains(text, "UNSUPPORTED") {
		t.Fatalf("the narrow Report does not fit its columns:\n%s", text)
	}
	checkGolden(t, "report-narrow.golden", screen(a))
}

func TestFormGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchSpace(SpaceReview)
	a.handleAction(ActionVerify)
	if a.form == nil {
		t.Fatal("verify opened no form")
	}
	checkGolden(t, "form.golden", screen(a))
}

func TestErrorGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.applyLoaded(loadedMsg{err: fmt.Errorf("component get: assetlist: there is no inventory here: make one with assetlist init")})
	checkGolden(t, "error.golden", screen(a))
}

func TestNavigationAndFocus(t *testing.T) {
	a, _ := newTestApp(t)
	if a.space != SpaceReview {
		t.Fatal("Review was not the default space")
	}
	a.handleAction(shared.ActionDown)
	if _, row, _ := a.review.table.Selected(); row.ID != "C-003" {
		t.Fatalf("down selected %s", row.ID)
	}
	a.handleAction(ActionViewReport)
	if a.space != SpaceReport {
		t.Fatal("3 did not switch to Report")
	}
	if text := screen(a); !strings.Contains(text, "SOFTWARE") || !strings.Contains(text, "Debian") {
		t.Errorf("report rows are not shown:\n%s", text)
	}
	a.handleAction(ActionViewReview)
	a.handleAction(shared.ActionFocusNext)
	if !a.inspectOpen || a.focus != focusDetail {
		t.Fatal("tab did not open and focus the inspector")
	}
	a.handleAction(shared.ActionBack)
	if a.inspectOpen || a.focus != focusList {
		t.Fatal("esc did not close the inspector")
	}
}

func TestFilterAndSelection(t *testing.T) {
	a, _ := newTestApp(t)
	a.handleAction(ActionFilter)
	if a.form == nil {
		t.Fatal("filter opened no form")
	}
	a.form.form.SetValue(0, "product:nginx")
	cmd := a.submitForm()
	if cmd != nil {
		t.Fatal("filter ran a command")
	}
	if got := a.review.table.Len(); got != 1 {
		t.Fatalf("filtered rows = %d", got)
	}
	if !strings.Contains(screen(a), "filter: product:nginx") {
		t.Error("filter is not visible in the header")
	}
	a.handleAction(ActionClearFilter)
	if a.review.filter != "" || a.review.table.Len() != 2 {
		t.Fatalf("clear filter = %q, %d rows", a.review.filter, a.review.table.Len())
	}

	a.handleAction(ActionToggleSelect)
	if !a.review.table.IsSelected("C-002") {
		t.Fatal("space did not select C-002")
	}
	if !strings.Contains(screen(a), "1 selected") || !strings.Contains(screen(a), "[x]") {
		t.Errorf("the selection is not visible:\n%s", screen(a))
	}
	a.handleAction(ActionToggleSelect)
	if !a.review.table.IsSelected("C-002") || !a.review.table.IsSelected("C-003") {
		t.Fatal("second space did not select the next row")
	}
	a.handleAction(shared.ActionBack)
	if a.review.table.SelectionCount() != 0 {
		t.Fatal("esc did not clear the selection")
	}
}

func TestBulkVerifyAsksFirstAndNamesEachRevision(t *testing.T) {
	a, runner := newTestApp(t)
	a.handleAction(ActionToggleSelect)
	a.handleAction(ActionToggleSelect)
	a.handleAction(ActionVerify)
	if a.confirm == nil {
		t.Fatal("bulk verify did not ask first")
	}
	if !strings.Contains(screen(a), "Verify 2 components") ||
		!strings.Contains(screen(a), "C-002  nginx 1.24.0") ||
		!strings.Contains(screen(a), "C-003  OpenSSH 9.3") {
		t.Fatalf("confirmation does not name the identities:\n%s", screen(a))
	}
	if _, cmd := a.Update(keyMsg('y')); cmd != nil {
		t.Fatal("yes should only open the note form")
	}
	if a.form == nil {
		t.Fatal("yes did not open the note form")
	}
	a.form.form.SetValue(0, "checked by the reviewer")
	cmd := a.submitForm()
	if cmd == nil {
		t.Fatal("verify submitted no command")
	}
	msg := cmd()
	a.Update(msg)

	if len(runner.calls) != 2 {
		t.Fatalf("calls = %v", runner.calls)
	}
	for i, wantID := range []string{"C-002", "C-003"} {
		call := key(runner.calls[i])
		if !strings.HasPrefix(call, "component verify "+wantID+" --if-rev ") ||
			!strings.Contains(call, "--note checked by the reviewer") {
			t.Errorf("call %d = %s", i, call)
		}
	}
	if !strings.Contains(key(runner.calls[0]), "2222222222222222") ||
		!strings.Contains(key(runner.calls[1]), "3333333333333333") {
		t.Errorf("calls do not name the revisions they read: %v", runner.calls)
	}
}

func TestRejectAndVersionCorrection(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewComponents)
	a.inv.table.Select(1)
	a.handleAction(ActionSetVersion)
	if a.form == nil {
		t.Fatal("set version opened no form")
	}
	a.form.form.SetValue(0, "1.24.1")
	a.form.form.SetValue(1, "vendor advisory")
	cmd := a.submitForm()
	if cmd == nil {
		t.Fatal("set version submitted no command")
	}
	a.Update(cmd())
	if len(runner.calls) != 1 {
		t.Fatalf("calls = %v", runner.calls)
	}
	want := "component verify C-002 --if-rev 2222222222222222 --version 1.24.1 --note vendor advisory"
	if key(runner.calls[0]) != want {
		t.Errorf("set version = %q, want %q", key(runner.calls[0]), want)
	}

	a, runner = newTestApp(t)
	a.switchView(ViewComponents)
	a.inv.table.Select(2)
	a.handleAction(ActionReject)
	if a.form == nil {
		t.Fatal("reject opened no form")
	}
	a.form.form.SetValue(0, "stale registry entry")
	cmd = a.submitForm()
	if cmd == nil {
		t.Fatal("reject submitted no command")
	}
	a.Update(cmd())
	if len(runner.calls) != 1 {
		t.Fatalf("calls = %v", runner.calls)
	}
	want = "component reject C-003 --if-rev 3333333333333333 --note stale registry entry"
	if key(runner.calls[0]) != want {
		t.Errorf("reject = %q, want %q", key(runner.calls[0]), want)
	}
}

func TestAddAssetAndComponent(t *testing.T) {
	a, runner := newTestApp(t)
	a.handleAction(ActionAdd)
	a.form.form.SetValue(0, "component")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("the add choice ran a command")
	}
	if a.form == nil || a.form.kind != formAddComponent {
		t.Fatal("the choice did not open the component form")
	}
	a.form.form.SetValue(1, "A-001")
	a.form.form.SetValue(2, "OpenSSL")
	a.form.form.SetValue(3, "3.0.13")
	cmd := a.submitForm()
	if cmd == nil {
		t.Fatal("add component submitted no command")
	}
	a.Update(cmd())
	want := "component add --type software --asset A-001 --product OpenSSL --version 3.0.13"
	if key(runner.calls[0]) != want {
		t.Errorf("add component = %q, want %q", key(runner.calls[0]), want)
	}

	a, runner = newTestApp(t)
	a.handleAction(ActionAdd)
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("the add choice ran a command")
	}
	if a.form.kind != formAddAsset {
		t.Fatal("the choice did not open the asset form")
	}
	a.form.form.SetValue(0, "web02.example.test")
	a.form.form.SetValue(1, "192.0.2.12, 192.0.2.13")
	cmd = a.submitForm()
	if cmd == nil {
		t.Fatal("add asset submitted no command")
	}
	a.Update(cmd())
	want = "asset add --hostname web02.example.test --type server --ip 192.0.2.12 --ip 192.0.2.13"
	if key(runner.calls[0]) != want {
		t.Errorf("add asset = %q, want %q", key(runner.calls[0]), want)
	}
}

func TestNoteUsesSetWithTheReadRevision(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewComponents)
	a.inv.table.Select(1)
	a.handleAction(ActionNote)
	if a.form == nil || a.form.form.Value(0) != "needs a person" {
		t.Fatal("note form did not start from the component's note")
	}
	a.form.form.SetValue(0, "asked the owner")
	cmd := a.submitForm()
	if cmd == nil {
		t.Fatal("note submitted no command")
	}
	a.Update(cmd())
	want := "component set C-002 notes asked the owner --if-rev 2222222222222222"
	if key(runner.calls[0]) != want {
		t.Errorf("note = %q, want %q", key(runner.calls[0]), want)
	}

	a, runner = newTestApp(t)
	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.handleAction(ActionNote)
	if a.form == nil {
		t.Fatal("asset note opened no form")
	}
	a.form.form.SetValue(0, "rack 2")
	cmd = a.submitForm()
	if cmd == nil {
		t.Fatal("asset note submitted no command")
	}
	a.Update(cmd())
	want = "asset set A-001 notes rack 2 --if-rev aaaa000000000001"
	if key(runner.calls[0]) != want {
		t.Errorf("asset note = %q, want %q", key(runner.calls[0]), want)
	}
}

func TestMergeAndSplitAskFirst(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.handleAction(ActionMerge)
	if a.form == nil {
		t.Fatal("merge opened no form")
	}
	a.form.form.SetValue(0, "A-002")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("merge ran before confirmation")
	}
	text := screen(a)
	if a.confirm == nil || !strings.Contains(text, "Merge A-001 into A-002") {
		t.Fatal("merge did not ask for confirmation")
	}
	for _, rev := range []string{"aaaa000000000001", "aaaa000000000002", "1111111111111111", "2222222222222222", "3333333333333333"} {
		if !strings.Contains(text, rev) {
			t.Errorf("merge confirmation lacks revision %s:\n%s", rev, text)
		}
	}
	_, cmd := a.Update(keyMsg('y'))
	if cmd == nil {
		t.Fatal("yes did not return the merge command")
	}
	a.Update(cmd())
	want := "asset merge A-001 --into A-002 --if-rev A-001=aaaa000000000001 --if-rev A-002=aaaa000000000002 --if-rev C-001=1111111111111111 --if-rev C-002=2222222222222222 --if-rev C-003=3333333333333333"
	if key(runner.calls[0]) != want {
		t.Errorf("merge = %q, want %q", key(runner.calls[0]), want)
	}

	a, runner = newTestApp(t)
	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.handleAction(ActionSplit)
	if a.form == nil {
		t.Fatal("split opened no form")
	}
	a.form.form.SetValue(0, "web02.example.test")
	a.form.form.SetValue(1, "192.0.2.12")
	a.form.form.SetValue(3, "C-002,C-003")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("split ran before confirmation")
	}
	text = screen(a)
	if a.confirm == nil || !strings.Contains(text, "Split from A-001") {
		t.Fatal("split did not ask for confirmation")
	}
	for _, rev := range []string{"aaaa000000000001", "2222222222222222", "3333333333333333"} {
		if !strings.Contains(text, rev) {
			t.Errorf("split confirmation lacks revision %s:\n%s", rev, text)
		}
	}
	_, cmd = a.Update(keyMsg('y'))
	if cmd == nil {
		t.Fatal("yes did not return the split command")
	}
	a.Update(cmd())
	want = "asset split A-001 C-002 C-003 --hostname web02.example.test --ip 192.0.2.12 --type server --if-rev A-001=aaaa000000000001 --if-rev C-002=2222222222222222 --if-rev C-003=3333333333333333"
	if key(runner.calls[0]) != want {
		t.Errorf("split = %q, want %q", key(runner.calls[0]), want)
	}
}

func TestCommandFailureIsVisible(t *testing.T) {
	runner := &fakeRunner{outputs: fixtureOutputs(t)}
	runner.fail = func(args []string) (Result, bool) {
		if key(args) == "component verify C-002 --if-rev 2222222222222222 --note checked" {
			return Result{Stderr: "assetlist: C-002 changed since it was read; refreshed, try again", Code: 1, Err: fmt.Errorf("exit 1")}, true
		}
		return Result{}, false
	}
	a := New(runner, testTheme(t))
	a.SetSize(100, 32)
	a.SetClip(&bytes.Buffer{})
	a.applyLoaded(loadedMsg{data: fixtureData(t)})
	a.switchView(ViewTodo)
	a.handleAction(ActionVerify)
	a.form.form.SetValue(0, "checked")
	cmd := a.submitForm()
	a.Update(cmd())
	text := screen(a)
	if !strings.Contains(text, "The command did not finish") ||
		!strings.Contains(text, "C-002 changed since it was read") {
		t.Fatalf("command failure is not visible:\n%s", text)
	}
}

func TestMergeAndSplitShowAStalePreview(t *testing.T) {
	t.Run("merge", func(t *testing.T) {
		a, runner := newTestApp(t)
		a.switchView(ViewAssets)
		a.selectInventory("A-001")
		a.handleAction(ActionMerge)
		a.form.form.SetValue(0, "A-002")
		if cmd := a.submitForm(); cmd != nil {
			t.Fatal("merge ran before confirmation")
		}
		runner.fail = func(args []string) (Result, bool) {
			if strings.HasPrefix(key(args), "asset merge A-001 ") {
				return Result{Stderr: "assetlist: A-001 changed since it was read; refreshed, try again", Code: 3, Err: fmt.Errorf("exit 3")}, true
			}
			return Result{}, false
		}
		_, cmd := a.Update(keyMsg('y'))
		if cmd == nil {
			t.Fatal("yes did not return the merge command")
		}
		a.Update(cmd())
		text := screen(a)
		for _, want := range []string{"The command did not finish", "nothing was written (exit 3)", "A-001 changed since it was read"} {
			if !strings.Contains(text, want) {
				t.Errorf("stale merge screen lacks %q:\n%s", want, text)
			}
		}
	})

	t.Run("split", func(t *testing.T) {
		a, runner := newTestApp(t)
		a.switchView(ViewAssets)
		a.selectInventory("A-001")
		a.handleAction(ActionSplit)
		a.form.form.SetValue(0, "web02.example.test")
		a.form.form.SetValue(3, "C-002,C-003")
		if cmd := a.submitForm(); cmd != nil {
			t.Fatal("split ran before confirmation")
		}
		runner.fail = func(args []string) (Result, bool) {
			if strings.HasPrefix(key(args), "asset split A-001 ") {
				return Result{Stderr: "assetlist: C-002 changed since it was read; refreshed, try again", Code: 3, Err: fmt.Errorf("exit 3")}, true
			}
			return Result{}, false
		}
		_, cmd := a.Update(keyMsg('y'))
		if cmd == nil {
			t.Fatal("yes did not return the split command")
		}
		a.Update(cmd())
		text := screen(a)
		for _, want := range []string{"The command did not finish", "nothing was written (exit 3)", "C-002 changed since it was read"} {
			if !strings.Contains(text, want) {
				t.Errorf("stale split screen lacks %q:\n%s", want, text)
			}
		}
	})
}

func TestEmptyAndLargeLists(t *testing.T) {
	a, _ := newTestApp(t)
	a.applyLoaded(loadedMsg{data: Data{}})
	for _, c := range []struct {
		name string
		set  func(*App)
	}{
		{"Review", func(a *App) { a.switchSpace(SpaceReview) }},
		{"Inventory assets", func(a *App) { a.switchView(ViewAssets) }},
		{"Inventory components", func(a *App) { a.switchView(ViewComponents) }},
		{"Report", func(a *App) { a.switchView(ViewReport) }},
	} {
		c.set(a)
		text := screen(a)
		if !strings.Contains(text, "No ") && !strings.Contains(text, "Nothing needs") {
			t.Errorf("%s has no empty message:\n%s", c.name, text)
		}
	}

	var data Data
	for i := 0; i < 3000; i++ {
		id := fmt.Sprintf("C-%04d", i+1)
		data.Components = append(data.Components, &Component{
			ID: id, Type: "software",
			Identity: Identity{Product: "Product", Version: fmt.Sprint(i + 1)},
			Review:   Review{Todo: true, Unverified: true, Reasons: []string{"unverified"}},
		})
	}
	data.Index()
	a.applyLoaded(loadedMsg{data: data})
	a.switchSpace(SpaceReview)
	text := screen(a)
	if !strings.Contains(text, "3000 to decide") {
		t.Errorf("large list count is not visible:\n%s", text)
	}
	if got := len(lines(text)); got != 32 {
		t.Errorf("view has %d lines, want the screen height 32", got)
	}
	a.jump(true)
	if _, row, ok := a.review.table.Selected(); !ok || row.ID != "C-3000" {
		t.Errorf("bottom selected %v", row.ID)
	}
}

func selectReport(t *testing.T, a *App, id string) {
	t.Helper()
	for i, row := range a.report.table.Rows() {
		if row.ID == id {
			a.report.table.Select(i)
			return
		}
	}
	t.Fatalf("report row %s is missing", id)
}

func TestReportRowsShowTheSixColumns(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewReport)
	text := screen(a)
	for _, want := range []string{
		"SOFTWARE", "VERSION", "CVES", "UNSUPPORTED", "EOL DATE", "AFFECTED ASSETS",
		"Debian", "12", "1 · medium", "2028-06-30",
		"Apache Tomcat", "2 · critical", "2024-03-31",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Report table lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "╭─ SUM-") {
		t.Errorf("Report opened a permanent inspector:\n%s", text)
	}
	if got := a.report.table.Len(); got != 2 {
		t.Fatalf("report rows = %d", got)
	}
	if _, row, ok := a.report.table.Selected(); !ok || row.ID != "SUM-48edab0a35c2a35a" {
		t.Fatalf("stable row identity = %q", row.ID)
	}

	a.inspect()
	text = screen(a)
	for _, want := range []string{
		"╭─ SUM-48edab0a35c2a35a  Debian 12",
		"Provenance (1 components)", "Verification", "Assessment",
		"State: verified", "C-004", "AS-004",
		"Components: C-004", "Status: current", "a point release exists",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Report inspector lacks %q:\n%s", want, text)
		}
	}
	a.jumpInspectorSection(3)
	if text = screen(a); !strings.Contains(text, "scanparse/SC-001") {
		t.Errorf("Report provenance lacks its source:\n%s", text)
	}
	a.jumpInspectorSection(1)
	if text = screen(a); !strings.Contains(text, "Coverage") {
		t.Errorf("Report inspector lacks Coverage:\n%s", text)
	}
	if len(runner.calls) != 0 {
		t.Errorf("viewing and inspecting ran commands: %v", runner.calls)
	}
}

func TestReportFilterSortGroupAndSearch(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewReport)

	a.report.filter = "cves:2"
	a.buildReport()
	if got := a.report.table.Len(); got != 1 || a.report.table.Rows()[0].ID != "SUM-b07e1ab9c26c1e93" {
		t.Fatalf("CVE filter = %d rows", got)
	}
	a.report.filter = "asset:db01"
	a.buildReport()
	if got := a.report.table.Len(); got != 1 || a.report.table.Rows()[0].ID != "SUM-48edab0a35c2a35a" {
		t.Fatalf("target filter = %d rows", got)
	}
	a.report.filter = "is:unknown"
	a.buildReport()
	if got := a.report.table.Len(); got != 0 {
		t.Fatalf("unknown filter = %d rows", got)
	}
	a.report.filter = "cves:none"
	a.buildReport()
	if got := a.report.table.Len(); got != 0 {
		t.Fatalf("empty CVE filter = %d rows", got)
	}
	a.report.filter = ""
	a.report.search = "tomcat"
	a.buildReport()
	if got := a.report.table.Len(); got != 1 || a.report.table.Rows()[0].ID != "SUM-b07e1ab9c26c1e93" {
		t.Fatalf("quick search = %d rows", got)
	}
	a.report.search = ""
	a.buildReport()

	a.report.sortField = "software"
	a.report.sortAsc = false
	a.buildReport()
	if _, row, _ := a.report.table.Selected(); row.ID != "SUM-b07e1ab9c26c1e93" {
		t.Fatalf("software sort first row = %s", row.ID)
	}
	a.report.groupField = "finding"
	a.buildReport()
	text := screen(a)
	if !strings.Contains(text, "finding · operating-system") || !strings.Contains(text, "finding · software") {
		t.Errorf("group headings are missing:\n%s", text)
	}
	a.report.groupField = ""
	a.buildReport()
}

func TestReportMarkersAndCounts(t *testing.T) {
	var data Data
	data.Summaries = []*SummaryRow{
		{
			Kind: "inventory-summary", SchemaVersion: 1, ID: "SUM-0000000000000001",
			Finding: "software", Product: "Flagged", Version: "1",
			Unsupported: "unknown", EOLDate: "",
			AssessmentStatus: "missing", Stale: true, NotSeen: true,
			Verified: true, Verification: SummaryVerification{State: "verified"},
			Targets:    []SummaryTarget{{AssetID: "A-001", ID: "C-001"}},
			Provenance: SummaryProvenance{Components: []string{"C-001"}},
			Conflicts: []Conflict{{Member: "version", Sightings: []Sighting{
				{ObservationID: "O-001", Seen: "2026-12-01", Source: "scanparse", Value: "1"},
				{ObservationID: "O-002", Seen: "2026-12-02", Source: "scanner", Value: "2"},
			}}},
		},
		{
			Kind: "inventory-summary", SchemaVersion: 1, ID: "SUM-0000000000000002",
			Finding: "software", Product: "Clean", Version: "2",
			Unsupported: "no", EOLDate: "2030-01-01",
			AssessmentStatus: "current", Verified: true,
			Verification: SummaryVerification{State: "verified"},
			Targets:      []SummaryTarget{{AssetID: "A-002", ID: "C-002"}},
			Provenance:   SummaryProvenance{Components: []string{"C-002"}},
		},
	}
	data.Index()
	a := New(&fakeRunner{}, testTheme(t))
	a.SetSize(180, 34)
	a.SetClip(&bytes.Buffer{})
	a.applyLoaded(loadedMsg{data: data})
	a.switchView(ViewReport)
	text := screen(a)
	for _, want := range []string{"2 rows", "1 conflict", "1 stale", "1 incomplete", "1 not seen", "1 unknown",
		"!~?∅ Flagged"} {
		if !strings.Contains(text, want) {
			t.Errorf("Report markers/counts lack %q:\n%s", want, text)
		}
	}
	selectReport(t, a, "SUM-0000000000000001")
	a.inspect()
	_ = screen(a)
	a.jumpInspectorSection(5)
	text = screen(a)
	for _, want := range []string{"Conflicts (1)", "version", "scanparse", "scanner"} {
		if !strings.Contains(text, want) {
			t.Errorf("conflict inspector lacks %q:\n%s", want, text)
		}
	}
	a.jumpInspectorSection(-1)
	if text = screen(a); !strings.Contains(text, "Not seen: yes") {
		t.Errorf("coverage inspector lacks the not-seen flag:\n%s", text)
	}
}

func TestReportScopeFlagsRunSummaryWithFlags(t *testing.T) {
	a, runner := newTestApp(t)
	a.SetSize(160, 34)
	a.switchView(ViewReport)

	run := func(action shared.Action) []string {
		t.Helper()
		before := len(runner.calls)
		_, cmd := a.handleAction(action)
		if cmd == nil {
			t.Fatalf("%s returned no refresh command", action)
		}
		a.Update(cmd())
		for _, call := range runner.calls[before:] {
			if len(call) > 0 && call[0] == "summary" {
				return call
			}
		}
		t.Fatalf("%s ran no summary command: %v", action, runner.calls[before:])
		return nil
	}

	if got := key(run(ActionReportUnverified)); got != "summary --include-unverified" {
		t.Errorf("unverified scope = %q", got)
	}
	if text := screen(a); !strings.Contains(text, "include unverified") {
		t.Errorf("the active scope is not in the header:\n%s", text)
	}
	if got := key(run(ActionReportIncomplete)); !strings.Contains(got, "--allow-incomplete") {
		t.Errorf("incomplete scope = %q", got)
	}
	if got := key(run(ActionReportNotSeen)); !strings.Contains(got, "--include-not-seen") {
		t.Errorf("not-seen scope = %q", got)
	}
	if got := key(run(ActionReportUnverified)); strings.Contains(got, "--include-unverified") ||
		!strings.Contains(got, "--allow-incomplete") || !strings.Contains(got, "--include-not-seen") {
		t.Errorf("default after toggling unverified back = %q", got)
	}
	if got := key(run(ActionReportIncomplete)); strings.Contains(got, "--allow-incomplete") {
		t.Errorf("default after toggling incomplete back = %q", got)
	}
	if got := key(run(ActionReportNotSeen)); got != "summary" {
		t.Errorf("verified-only scope = %q", got)
	}
}

func decodeClipboard(t *testing.T, text string) string {
	t.Helper()
	const prefix = "\x1b]52;c;"
	start := strings.Index(text, prefix)
	if start < 0 {
		t.Fatalf("no OSC 52 sequence: %q", text)
	}
	rest := text[start+len(prefix):]
	end := strings.Index(rest, "\a")
	if end < 0 {
		t.Fatalf("no OSC 52 terminator: %q", text)
	}
	decoded, err := base64.StdEncoding.DecodeString(rest[:end])
	if err != nil {
		t.Fatal(err)
	}
	return string(decoded)
}

func TestReportCopyActions(t *testing.T) {
	a, _ := newTestApp(t)
	var clip bytes.Buffer
	a.SetClip(&clip)
	a.switchView(ViewReport)

	a.handleAction(ActionCopyRow)
	row := decodeClipboard(t, clip.String())
	for _, want := range []string{"SUM-48edab0a35c2a35a", "finding=operating-system", "software=Debian", "version=12", "assets=1"} {
		if !strings.Contains(row, want) {
			t.Errorf("copied row lacks %q: %q", want, row)
		}
	}
	if !strings.Contains(screen(a), "copied SUM-48edab0a35c2a35a") {
		t.Errorf("copy row has no toast:\n%s", screen(a))
	}

	clip.Reset()
	a.handleAction(shared.ActionCopyRef)
	if got := decodeClipboard(t, clip.String()); got != "SUM-48edab0a35c2a35a" {
		t.Errorf("copied reference = %q", got)
	}

	clip.Reset()
	a.inspect()
	a.handleAction(shared.ActionCopy)
	if got := decodeClipboard(t, clip.String()); !strings.Contains(got, "Provenance") {
		t.Errorf("copied detail lacks provenance: %q", got)
	}
}

func TestReportIsReadOnly(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewReport)
	before := len(a.data.Summaries)
	for _, action := range []shared.Action{ActionVerify, ActionSetVersion, ActionReject, ActionToggleSelect, ActionNote, ActionAdd} {
		a.handleAction(action)
		if a.form != nil || a.confirm != nil {
			t.Errorf("%s opened a change form on a report row", action)
		}
	}
	if len(runner.calls) != 0 {
		t.Errorf("read-only actions ran commands: %v", runner.calls)
	}
	if len(a.data.Summaries) != before {
		t.Error("a read-only action changed the report rows")
	}
	if !strings.Contains(screen(a), a.notice) {
		t.Errorf("the refusal is not visible: %q", a.notice)
	}
}

func TestReportEmptyAndLarge(t *testing.T) {
	a, _ := newTestApp(t)
	a.applyLoaded(loadedMsg{data: Data{}})
	a.switchView(ViewReport)
	if text := screen(a); !strings.Contains(text, "No verified report rows yet") {
		t.Errorf("empty report message is missing:\n%s", text)
	}

	var data Data
	for i := 0; i < 3000; i++ {
		data.Summaries = append(data.Summaries, &SummaryRow{
			Kind: "inventory-summary", SchemaVersion: 1,
			ID:      fmt.Sprintf("SUM-%016d", i+1),
			Finding: "software", Product: "Product", Version: fmt.Sprint(i + 1),
			Unsupported: "no", EOLDate: "2030-01-01",
			AssessmentStatus: "current",
			Verification:     SummaryVerification{State: "verified"},
			Targets:          []SummaryTarget{{AssetID: "A-001", Hostname: "host.example.test", ID: "C-001"}},
			Provenance:       SummaryProvenance{Components: []string{"C-001"}},
		})
	}
	data.Index()
	a.applyLoaded(loadedMsg{data: data})
	a.switchView(ViewReport)
	text := screen(a)
	if !strings.Contains(text, "3000 rows") {
		t.Errorf("large report count is not visible")
	}
	if got := len(lines(text)); got != 32 {
		t.Errorf("view has %d lines, want the screen height 32", got)
	}
	a.jump(true)
	rows := a.report.table.Rows()
	if len(rows) != 3000 {
		t.Fatalf("report table rows = %d", len(rows))
	}
	if _, row, ok := a.report.table.Selected(); !ok || row.ID != rows[len(rows)-1].ID {
		t.Errorf("bottom selected %v, want %v", row.ID, rows[len(rows)-1].ID)
	}
}

func TestReportNarrowLayout(t *testing.T) {
	a, _ := newTestApp(t)
	a.SetSize(50, 24)
	a.switchView(ViewReport)
	text := screen(a)
	for _, want := range []string{"SOFTWARE", "VERSION", "AFFECTED ASSETS", "Debian"} {
		if !strings.Contains(text, want) {
			t.Errorf("narrow Report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "UNSUPPORTED") {
		t.Errorf("narrow Report did not drop the support column:\n%s", text)
	}
	a.inspect()
	text = screen(a)
	if !strings.Contains(text, "╭─ SUM-48edab0a35c2a35a") || strings.Contains(text, "╭─ Report") {
		t.Errorf("narrow inspector is not full screen:\n%s", text)
	}
}

func TestReportMouseSortsAndSelectsBelowTheWarningStrip(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewReport)
	a.data.SummaryWarnings = []string{"1 unverified component was left out"}
	_ = screen(a)
	// Two header lines, one warning line, then the table: header row y=4,
	// first data row y=6.
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 3, Y: 6, Button: tea.MouseLeft})
	if _, row, ok := a.report.table.Selected(); !ok || row.ID != "SUM-48edab0a35c2a35a" {
		t.Fatalf("click selected %q", row.ID)
	}
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft})
	if a.report.sortField != "software" {
		t.Fatalf("header click sort = %q", a.report.sortField)
	}
}

func TestReportSummaryFailureKeepsBaseData(t *testing.T) {
	runner := &fakeRunner{outputs: fixtureOutputs(t)}
	runner.outputs["summary"] = Result{
		Stdout: `{"kind":"inventory-summary","schema_version":1,"id":"SUM-aaaaaaaaaaaaaaaa","finding":"software","product":"Partial","version":"1","cves":{"total":0},"unsupported":"unknown","eol_date":"","assessment_status":"missing","verified":true,"targets":[{"asset_id":"A-001","id":"C-001"}],"verification":{"state":"verified"},"provenance":{"components":["C-001"]}}` + "\n" +
			`{"kind":"problem","rule":"assessment","message":"C-002 is verified but its assessment is missing"}` + "\n",
		Stderr: "assetlist: C-002 is verified but its assessment is missing\n",
		Code:   1,
	}
	data, warnings, err := loadWith(runner, context.Background(), SummaryOptions{})
	if err != nil {
		t.Fatalf("a summary refusal stopped the other views: %v", err)
	}
	if len(data.Components) != 4 || len(data.Assets) != 2 {
		t.Errorf("base records were lost: %d components, %d assets", len(data.Components), len(data.Assets))
	}
	if len(data.Summaries) != 1 || data.Summaries[0].ID != "SUM-aaaaaaaaaaaaaaaa" {
		t.Errorf("partial rows were dropped: %#v", data.Summaries)
	}
	if !strings.Contains(data.SummaryErr, "assessment is missing") {
		t.Errorf("summary error = %q", data.SummaryErr)
	}
	if len(warnings) != 0 {
		t.Errorf("a summary problem leaked into the base warnings: %v", warnings)
	}
	if len(data.SummaryWarnings) == 0 || !strings.Contains(strings.Join(data.SummaryWarnings, " "), "assessment is missing") {
		t.Errorf("summary problem record is not a report warning: %v", data.SummaryWarnings)
	}

	a := New(runner, testTheme(t))
	a.SetSize(100, 32)
	a.SetClip(&bytes.Buffer{})
	a.applyLoaded(loadedMsg{data: data, warnings: warnings})
	a.switchView(ViewReport)
	text := screen(a)
	if !strings.Contains(text, "summary:") ||
		!strings.Contains(text, "C-002 is verified") {
		t.Errorf("summary failure is not visible in Report:\n%s", text)
	}
	if !strings.Contains(text, "Partial") {
		t.Errorf("partial report row is not shown:\n%s", text)
	}
	if _, row, ok := a.report.table.Selected(); !ok || row.ID != "SUM-aaaaaaaaaaaaaaaa" {
		t.Errorf("partial report row identity = %q", row.ID)
	}

	bad := &fakeRunner{outputs: fixtureOutputs(t)}
	bad.outputs["summary"] = Result{Stdout: "not a record\n"}
	data, _, err = loadWith(bad, context.Background(), SummaryOptions{})
	if err != nil || len(data.Components) != 4 || !strings.Contains(data.SummaryErr, "not a record") {
		t.Fatalf("malformed summary = err %v, components %d, summary error %q", err, len(data.Components), data.SummaryErr)
	}
}

func TestReportRefreshRunsSummaryAgain(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewReport)
	runner.outputs["summary"] = Result{Stdout: `{"kind":"inventory-summary","schema_version":1,"id":"SUM-bbbbbbbbbbbbbbbb","finding":"software","product":"Refreshed","version":"2","cves":{"total":0},"unsupported":"unknown","eol_date":"","assessment_status":"current","verified":true,"targets":[{"asset_id":"A-001","id":"C-001"}],"verification":{"state":"verified"},"provenance":{"components":["C-001"]}}` + "\n"}
	_, cmd := a.handleAction(ActionRefresh)
	if cmd == nil {
		t.Fatal("ctrl-r returned no load command")
	}
	a.Update(cmd())
	text := screen(a)
	if !strings.Contains(text, "Refreshed") || !strings.Contains(text, "1 row") {
		t.Errorf("refresh did not replace the report rows:\n%s", text)
	}
	if _, row, ok := a.report.table.Selected(); !ok || row.ID != "SUM-bbbbbbbbbbbbbbbb" {
		t.Errorf("refreshed report identity = %q", row.ID)
	}
	found := false
	for _, call := range runner.calls {
		if key(call) == "summary" {
			found = true
		}
	}
	if !found {
		t.Errorf("refresh did not run summary: %v", runner.calls)
	}
}

func TestHelpPaletteAndCopy(t *testing.T) {
	a, _ := newTestApp(t)
	a.handleAction(shared.ActionHelp)
	text := screen(a)
	if !a.help || !strings.Contains(text, "Keys") || !strings.Contains(text, "Verify the selected components") {
		t.Fatalf("help is not visible:\n%s", text)
	}
	if !strings.Contains(text, "assetlist keys") {
		t.Errorf("help does not use assetlist wording:\n%s", text)
	}
	for _, unwanted := range []string{"report-tui", "Runs"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("help still contains %q:\n%s", unwanted, text)
		}
	}
	a.Update(keyMsg(tea.KeyEsc))
	if a.help {
		t.Fatal("esc did not close help")
	}

	a.handleAction(shared.ActionPalette)
	if a.palette == nil || !strings.Contains(screen(a), "Commands") {
		t.Fatal("palette did not open")
	}
	for _, r := range "filter" {
		a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	a.Update(keyMsg(tea.KeyEnter))
	if a.form == nil || a.form.kind != formFilter {
		t.Fatal("running filter from the palette did not open its form")
	}

	a, _ = newTestApp(t)
	var clip bytes.Buffer
	a.SetClip(&clip)
	a.handleAction(shared.ActionCopy)
	if !strings.Contains(clip.String(), "\x1b]52;c;") {
		t.Errorf("copy wrote no OSC 52 sequence: %q", clip.String())
	}
	if !strings.Contains(screen(a), "copied C-002") {
		t.Errorf("copy has no toast:\n%s", screen(a))
	}
}

func TestThemeSeveritiesComeFromTerm(t *testing.T) {
	theme, problems := shared.ThemeByName("terminal", t.TempDir(), shared.ProfileTrue)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	a := New(&fakeRunner{}, theme)
	a.SetSize(100, 32)
	a.applyLoaded(loadedMsg{data: fixtureData(t)})
	a.switchView(ViewComponents)
	text := a.View().Content
	if !strings.Contains(text, "38;5;208") || !strings.Contains(text, "high") {
		t.Errorf("high severity is not drawn in term's orange:\n%q", text)
	}
}

func keyMsg(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: string(code)}
}
