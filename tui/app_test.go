package tui

import (
	"bytes"
	"context"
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
	a.SetFile("inventory.jsonl")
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
	data, warnings, err := loadWith(runner, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"component get",
		"asset get",
		"list --kind inventory-service",
		"list --kind inventory-observation",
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
		t.Errorf("warnings = %v", warnings)
	}
	if len(data.Components) != 4 || len(data.Assets) != 2 || len(data.Services) != 1 || len(data.Observations) != 5 {
		t.Fatalf("loaded %d components, %d assets, %d services, %d observations",
			len(data.Components), len(data.Assets), len(data.Services), len(data.Observations))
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
	data, warnings, err := loadWith(runner, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Components) != 4 || len(warnings) != 1 || !strings.Contains(warnings[0], "one bad line") {
		t.Fatalf("components = %d, warnings = %v", len(data.Components), warnings)
	}

	bad := &fakeRunner{outputs: map[string]Result{"component get": {Stdout: "not a record\n"}}}
	if _, _, err := loadWith(bad, context.Background()); err == nil || !strings.Contains(err.Error(), "component get") {
		t.Fatalf("bad line error = %v", err)
	}
}

func TestViewsGolden(t *testing.T) {
	cases := []struct {
		view View
		file string
	}{
		{ViewTodo, "todo.golden"},
		{ViewAssets, "assets.golden"},
		{ViewComponents, "components.golden"},
		{ViewReport, "report.golden"},
	}
	for _, c := range cases {
		t.Run(viewNames[c.view], func(t *testing.T) {
			a, _ := newTestApp(t)
			a.switchView(c.view)
			checkGolden(t, c.file, screen(a))
		})
	}
}

func TestInspectGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewComponents)
	a.state().list.Select(1)
	a.inspect()
	if !a.expanded {
		t.Fatal("inspect did not expand the detail")
	}
	checkGolden(t, "inspect.golden", screen(a))
}

func TestFormGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewTodo)
	a.handleAction(ActionVerify)
	if a.form == nil {
		t.Fatal("verify opened no form")
	}
	checkGolden(t, "form.golden", screen(a))
}

func TestErrorGolden(t *testing.T) {
	a, _ := newTestApp(t)
	a.applyLoaded(loadedMsg{err: fmt.Errorf("component get: inventory: there is no inventory here: make one with inventory init")})
	checkGolden(t, "error.golden", screen(a))
}

func TestNavigationAndFocus(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewComponents)
	if a.view != ViewComponents || a.focus != focusList {
		t.Fatal("view switch did not start in the list")
	}
	a.handleAction(shared.ActionDown)
	if _, item, _ := a.state().list.Selected(); item.ID != "C-002" {
		t.Fatalf("down selected %s", item.ID)
	}
	a.handleAction(ActionViewReport)
	if a.view != ViewReport {
		t.Fatal("4 did not switch to Report")
	}
	if !strings.Contains(screen(a), "not-yet-available") {
		t.Error("report row has no not-available state")
	}
	a.handleAction(ActionViewTodo)
	a.handleAction(shared.ActionFocusNext)
	if a.focus != focusDetail {
		t.Fatal("tab did not focus the detail")
	}
	a.handleAction(shared.ActionBack)
	if a.focus != focusList {
		t.Fatal("esc did not return to the list")
	}
}

func TestFilterAndSelection(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewComponents)
	a.handleAction(ActionFilter)
	if a.form == nil {
		t.Fatal("filter opened no form")
	}
	a.form.form.SetValue(0, "nginx")
	cmd := a.submitForm()
	if cmd != nil {
		t.Fatal("filter ran a command")
	}
	items := a.state().list.Items()
	if len(items) != 1 || items[0].ID != "C-002" {
		t.Fatalf("filtered items = %#v", items)
	}
	if !strings.Contains(screen(a), "filter: nginx") {
		t.Error("filter is not visible in the header")
	}
	a.handleAction(ActionClearFilter)
	if a.state().filter != "" || len(a.state().list.Items()) != 4 {
		t.Fatalf("clear filter = %q, %d items", a.state().filter, len(a.state().list.Items()))
	}

	a.handleAction(ActionToggleSelect)
	if !a.state().selected["C-002"] {
		t.Fatal("space did not select C-002")
	}
	if !strings.Contains(screen(a), "1 selected") || !strings.Contains(screen(a), "[x]") {
		t.Errorf("the selection is not visible:\n%s", screen(a))
	}
	a.handleAction(ActionToggleSelect)
	if !a.state().selected["C-003"] || !a.state().selected["C-002"] {
		t.Fatal("second space did not select the next row")
	}
	a.handleAction(shared.ActionBack)
	if len(a.state().selected) != 0 {
		t.Fatal("esc did not clear the selection")
	}
}

func TestBulkVerifyAsksFirstAndNamesEachRevision(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewTodo)
	a.handleAction(ActionToggleSelect)
	a.handleAction(ActionToggleSelect)
	a.handleAction(ActionVerify)
	if a.confirm == nil {
		t.Fatal("bulk verify did not ask first")
	}
	if !strings.Contains(screen(a), "Verify 2 components") {
		t.Fatalf("confirmation does not name the count:\n%s", screen(a))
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
	a.state().list.Select(1)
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
	a.state().list.Select(2)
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
	a.state().list.Select(1)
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
	a.handleAction(ActionMerge)
	if a.form == nil {
		t.Fatal("merge opened no form")
	}
	a.form.form.SetValue(0, "A-002")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("merge ran before confirmation")
	}
	if a.confirm == nil || !strings.Contains(screen(a), "Merge A-001 into A-002") {
		t.Fatal("merge did not ask for confirmation")
	}
	_, cmd := a.Update(keyMsg('y'))
	if cmd == nil {
		t.Fatal("yes did not return the merge command")
	}
	a.Update(cmd())
	want := "asset merge A-001 --into A-002"
	if key(runner.calls[0]) != want {
		t.Errorf("merge = %q, want %q", key(runner.calls[0]), want)
	}

	a, runner = newTestApp(t)
	a.switchView(ViewAssets)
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
	if a.confirm == nil || !strings.Contains(screen(a), "Split from A-001") {
		t.Fatal("split did not ask for confirmation")
	}
	_, cmd = a.Update(keyMsg('y'))
	if cmd == nil {
		t.Fatal("yes did not return the split command")
	}
	a.Update(cmd())
	want = "asset split A-001 C-002 C-003 --hostname web02.example.test --ip 192.0.2.12 --type server"
	if key(runner.calls[0]) != want {
		t.Errorf("split = %q, want %q", key(runner.calls[0]), want)
	}
}

func TestCommandFailureIsVisible(t *testing.T) {
	runner := &fakeRunner{outputs: fixtureOutputs(t)}
	runner.fail = func(args []string) (Result, bool) {
		if key(args) == "component verify C-002 --if-rev 2222222222222222 --note checked" {
			return Result{Stderr: "inventory: C-002 changed since it was read; refreshed, try again", Code: 1, Err: fmt.Errorf("exit 1")}, true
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

func TestEmptyAndLargeLists(t *testing.T) {
	a, _ := newTestApp(t)
	a.applyLoaded(loadedMsg{data: Data{}})
	for _, view := range []View{ViewTodo, ViewAssets, ViewComponents} {
		a.switchView(view)
		text := screen(a)
		if !strings.Contains(text, "No ") && !strings.Contains(text, "Nothing needs") {
			t.Errorf("%s has no empty message:\n%s", viewNames[view], text)
		}
	}

	var data Data
	for i := 0; i < 3000; i++ {
		id := fmt.Sprintf("C-%04d", i+1)
		data.Components = append(data.Components, &Component{
			ID: id, Type: "software",
			Identity: Identity{Product: "Product", Version: fmt.Sprint(i + 1)},
			Review:   Review{Todo: true, Reasons: []string{"unverified"}},
		})
	}
	data.Index()
	a.applyLoaded(loadedMsg{data: data})
	a.switchView(ViewTodo)
	text := screen(a)
	if !strings.Contains(text, "3000 components") {
		t.Errorf("large list count is not visible")
	}
	if got := len(lines(text)); got != 32 {
		t.Errorf("view has %d lines, want the screen height 32", got)
	}
	a.jump(true)
	if _, item, ok := a.state().list.Selected(); !ok || item.ID != "C-3000" {
		t.Errorf("bottom selected %v", item.ID)
	}
}

func TestHelpPaletteAndCopy(t *testing.T) {
	a, _ := newTestApp(t)
	a.handleAction(shared.ActionHelp)
	if !a.help || !strings.Contains(screen(a), "Keys") || !strings.Contains(screen(a), "Verify the selected components") {
		t.Fatalf("help is not visible:\n%s", screen(a))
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
