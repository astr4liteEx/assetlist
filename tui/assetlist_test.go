package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	shared "github.com/astr4liteEx/chainkit/tui"
)

// selectInventory puts the browser cursor on one ID.
func (a *App) selectInventory(id string) {
	for i, row := range a.inv.table.Rows() {
		if row.ID == id {
			a.inv.table.Select(i)
			return
		}
	}
}

func TestInventoryBrowserMergesAssetsAndComponents(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	if got := a.inv.table.Len(); got != 2 {
		t.Fatalf("asset roots = %d", got)
	}
	if row, ok := a.inventoryCursor(); !ok || row.id != "A-002" {
		t.Fatalf("first asset = %#v", row)
	}
	a.selectInventory("A-001")
	a.handleAction(ActionUnfold)
	if got := a.inv.table.Len(); got != 6 {
		t.Fatalf("expanded assets+children = %d", got)
	}
	text := screen(a)
	for _, want := range []string{"▾ A-001", "C-001", "C-002", "C-003", "SVC-001",
		"Apache Tomcat 8.5.62", "tcp/443 Apache Tomcat", "3 · 1v 1u 1r"} {
		if !strings.Contains(text, want) {
			t.Errorf("asset tree lacks %q:\n%s", want, text)
		}
	}
	a.handleAction(ActionFold)
	if got := a.inv.table.Len(); got != 2 {
		t.Fatalf("collapsed asset rows = %d", got)
	}
}

func TestInventoryTypeFiltersSearchAndCoverage(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	a.handleAction(ActionTypeFilter) // os
	if got := a.inv.table.Len(); got != 1 || a.inv.table.Rows()[0].ID != "A-002" {
		t.Fatalf("os type filter = %d rows", got)
	}
	a.handleAction(ActionUnfold) // A-002 is the only root; expand it
	if got := a.inv.table.Len(); got != 2 {
		t.Fatalf("os children = %d", got)
	}
	a.handleAction(ActionTypeFilter) // hardware
	if got := a.inv.table.Len(); got != 0 {
		t.Fatalf("hardware type filter = %d rows", got)
	}
	a.handleAction(ActionTypeFilter) // software
	if got := a.inv.table.Len(); got != 1 || a.inv.table.Rows()[0].ID != "A-001" {
		t.Fatalf("software type filter = %d rows", got)
	}
	a.handleAction(ActionTypeFilter) // service
	if got := a.inv.table.Len(); got != 1 || a.inv.table.Rows()[0].ID != "A-001" {
		t.Fatalf("service type filter = %d rows", got)
	}
	a.handleAction(ActionTypeFilter) // all

	a.switchView(ViewComponents)
	a.inv.filter = "state:unverified"
	a.buildInventory()
	if got := a.inv.table.Len(); got != 1 || a.inv.table.Rows()[0].ID != "C-002" {
		t.Fatalf("state filter = %d rows", got)
	}
	a.inv.filter = "has:conflict"
	a.buildInventory()
	if got := a.inv.table.Len(); got != 1 {
		t.Fatalf("conflict filter = %d rows", got)
	}
	a.inv.filter = ""
	a.inv.search = "OpenSSH"
	a.buildInventory()
	if got := a.inv.table.Len(); got != 1 || a.inv.table.Rows()[0].ID != "C-003" {
		t.Fatalf("search = %d rows", got)
	}
	a.inv.search = ""
	a.inv.typeFilter = "service"
	a.buildInventory()
	if got := a.inv.table.Len(); got != 1 || a.inv.table.Rows()[0].ID != "SVC-001" {
		t.Fatalf("service root = %d rows", got)
	}
}

func TestInventorySortGroupAndCounts(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewComponents)
	a.inv.sortField = "state"
	a.inv.sortAsc = true
	a.buildInventory()
	if got := a.inv.table.Rows()[0].ID; got != "C-003" {
		t.Errorf("first by state = %s, want rejected C-003", got)
	}
	a.handleAction(ActionSort)
	if a.form == nil || a.form.kind != formSort {
		t.Fatal("sort opened no form")
	}
	a.form.form.SetValue(0, "product")
	a.form.form.SetValue(1, "descending")
	a.form.form.SetValue(2, "state")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("sort ran a command")
	}
	if !strings.Contains(screen(a), "group state") || !strings.Contains(screen(a), "▾ state · rejected") {
		t.Errorf("group headings are missing:\n%s", screen(a))
	}
	if got := a.inv.table.Rows()[0].ID; got != "C-002" {
		t.Errorf("group did not outrank product sort: %s", got)
	}
	a.inv.groupField = ""
	a.buildInventory()
	counts := a.inventoryCounts()
	if counts.assets != 2 || counts.components != 4 || counts.services != 1 || counts.sightings != 5 || counts.withoutSightings != 0 {
		t.Errorf("counts = %+v", counts)
	}
	text := screen(a)
	for _, want := range []string{"2 assets", "4 components", "1 service", "0 uncovered"} {
		if !strings.Contains(text, want) {
			t.Errorf("header lacks %q:\n%s", want, text)
		}
	}
}

func TestInventoryInspectorShowsComponentAndAssetEvidence(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewComponents)
	a.inv.table.Select(0)
	a.inspect()
	if !a.inspectOpen {
		t.Fatal("component inspector did not open")
	}
	text := screen(a)
	if !strings.Contains(text, "╭─ C-001") {
		t.Errorf("component inspector title is missing:\n%s", text)
	}
	all := strings.Join(a.detailLines(), "\n")
	for _, want := range []string{"Decision", "Evidence (1)", "Provenance", "Related records", "Identity · current values"} {
		if !strings.Contains(all, want) {
			t.Errorf("component inspector lacks %q", want)
		}
	}
	a.handleAction(ActionNextSection)
	if a.detailScroll == 0 {
		t.Error("] did not walk inspector sections")
	}
	a.handleAction(shared.ActionBack)

	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.inspect()
	if text := screen(a); !strings.Contains(text, "╭─ A-001") {
		t.Errorf("asset inspector title is missing:\n%s", text)
	}
	all = strings.Join(a.detailLines(), "\n")
	for _, want := range []string{"Coverage", "Components (3)", "Services (1)", "C-001"} {
		if !strings.Contains(all, want) {
			t.Errorf("asset inspector lacks %q", want)
		}
	}
}

func TestInventoryServiceInspector(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	a.inv.expanded["A-001"] = true
	a.buildInventory()
	for i, row := range a.inv.table.Rows() {
		if row.ID == "SVC-001" {
			a.inv.table.Select(i)
			break
		}
	}
	a.inspect()
	text := screen(a)
	for _, want := range []string{"╭─ SVC-001", "Components", "Sightings", "O-001"} {
		if !strings.Contains(text, want) {
			t.Errorf("service inspector lacks %q:\n%s", want, text)
		}
	}
}

func TestInventoryCoverageSheet(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	a.handleAction(ActionCoverage)
	text := screen(a)
	for _, want := range []string{"╭─ Coverage", "Assets: 2", "Components: 4", "Without sightings:", "SC-002", "2026-12-04", "depth"} {
		if !strings.Contains(text, want) {
			t.Errorf("coverage sheet lacks %q:\n%s", want, text)
		}
	}
	a.Update(keyMsg(tea.KeyEsc))
	if a.coverage {
		t.Fatal("esc did not close the coverage sheet")
	}
}

func TestInventoryActionsUseCommandsAndShowIdentities(t *testing.T) {
	a, runner := newTestApp(t)
	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.handleAction(ActionAdd)
	a.form.form.SetValue(0, "component")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("add choice ran a command")
	}
	if a.form.form.Value(1) != "A-001" {
		t.Errorf("add component did not start on the cursor asset: %q", a.form.form.Value(1))
	}
	a.form = nil

	a.selectInventory("A-001")
	a.handleAction(ActionMerge)
	if a.form == nil {
		t.Fatal("merge opened no picker")
	}
	if len(a.form.form.Fields[0].Options) != 1 || !strings.Contains(a.form.form.Fields[0].Options[0], "A-002") {
		t.Fatalf("merge targets = %v", a.form.form.Fields[0].Options)
	}
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("merge ran before confirmation")
	}
	if text := screen(a); !strings.Contains(text, "Merge A-001 into A-002") ||
		!strings.Contains(text, "Moves: 3 components") || !strings.Contains(text, "C-001") {
		t.Fatalf("merge confirmation lacks identities:\n%s", text)
	}
	_, cmd := a.Update(keyMsg('y'))
	if cmd == nil {
		t.Fatal("yes did not return the merge command")
	}
	a.Update(cmd())
	if key(runner.calls[0]) != "asset merge A-001 --into A-002 --if-rev A-001=aaaa000000000001 --if-rev A-002=aaaa000000000002 --if-rev C-001=1111111111111111 --if-rev C-002=2222222222222222 --if-rev C-003=3333333333333333" {
		t.Errorf("merge command = %s", key(runner.calls[0]))
	}

	a, runner = newTestApp(t)
	a.switchView(ViewAssets)
	a.selectInventory("A-001")
	a.handleAction(ActionSplit)
	if a.form == nil {
		t.Fatal("split opened no form")
	}
	a.form.form.SetValue(0, "web02.example.test")
	a.form.form.SetValue(3, "C-002,C-003")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("split ran before confirmation")
	}
	if text := screen(a); !strings.Contains(text, "Split from A-001") ||
		!strings.Contains(text, "C-002") || !strings.Contains(text, "remain on A-001") {
		t.Fatalf("split confirmation lacks moved or remaining identities:\n%s", text)
	}
	_, cmd = a.Update(keyMsg('y'))
	if cmd == nil {
		t.Fatal("yes did not return the split command")
	}
	a.Update(cmd())
	want := "asset split A-001 C-002 C-003 --hostname web02.example.test --type server --if-rev A-001=aaaa000000000001 --if-rev C-002=2222222222222222 --if-rev C-003=3333333333333333"
	if key(runner.calls[0]) != want {
		t.Errorf("split command = %s, want %s", key(runner.calls[0]), want)
	}

	a, runner = newTestApp(t)
	a.switchView(ViewComponents)
	a.inv.table.Select(1)
	a.handleAction(ActionReject)
	a.form.form.SetValue(0, "not wanted")
	cmd = a.submitForm()
	a.Update(cmd())
	if got := key(runner.calls[0]); got != "component reject C-002 --if-rev 2222222222222222 --note not wanted" {
		t.Errorf("reject command = %s", got)
	}
}

func TestInventoryStatesAndNarrowLayout(t *testing.T) {
	a, _ := newTestApp(t)
	a.loading = true
	a.buildInventory()
	if !strings.Contains(screen(a), "reading the inventory…") {
		t.Error("loading state is missing")
	}
	a.applyLoaded(loadedMsg{data: Data{}})
	a.switchView(ViewAssets)
	if !strings.Contains(screen(a), "No assets yet") {
		t.Errorf("empty assets message is missing:\n%s", screen(a))
	}
	a.switchView(ViewComponents)
	if !strings.Contains(screen(a), "No components yet") {
		t.Errorf("empty components message is missing:\n%s", screen(a))
	}

	a, _ = newTestApp(t)
	a.applyLoaded(loadedMsg{err: fmt.Errorf("component get: no inventory here")})
	a.switchView(ViewAssets)
	text := screen(a)
	if !strings.Contains(text, "The command did not finish") || !strings.Contains(text, "╭─ Assets") {
		t.Errorf("the inline error did not keep the browser:\n%s", text)
	}

	data := fixtureData(t)
	data.Components = append(data.Components, &Component{
		ID: "C-900", Type: "software", AssetID: "A-001",
		Identity: Identity{Product: "NoCoverage", Version: "1"},
		Review:   Review{Todo: true, Unverified: true, Reasons: []string{"unverified"}},
	})
	data.Components[1].Review.Conflicts = []Conflict{{Member: "version"}}
	data.Components[2].Review.Stale = true
	data.Index()
	a, _ = newTestApp(t)
	a.applyLoaded(loadedMsg{data: data})
	a.switchView(ViewComponents)
	text = screen(a)
	for _, want := range []string{"unverified ∅", "unverified !", "rejected ~"} {
		if !strings.Contains(text, want) {
			t.Errorf("state marker %q is missing:\n%s", want, text)
		}
	}
	for i, row := range a.inv.table.Rows() {
		if row.ID == "C-900" {
			a.inv.table.Select(i)
			break
		}
	}
	a.inspect()
	if all := strings.Join(a.detailLines(), "\n"); !strings.Contains(all, "No sighting proves this record") || !strings.Contains(all, "nothing is claimed about absence") {
		t.Errorf("no-coverage evidence is missing:\n%s", all)
	}
	a.inspect()

	for _, size := range []struct{ w, h int }{{110, 34}, {90, 20}, {50, 16}} {
		a.SetSize(size.w, size.h)
		a.inspect()
		g := a.inspectGeom(size.w, a.geometry().bodyH)
		text := screen(a)
		switch {
		case size.w >= 100 && (g.place != shared.InspectorSide || !strings.Contains(text, "╭─ Components")):
			t.Errorf("%dx%d did not dock the inspector right:\n%s", size.w, size.h, text)
		case size.w >= 60 && size.w < 100 && (g.place != shared.InspectorBottom || !strings.Contains(text, "╭─ Components")):
			t.Errorf("%dx%d did not dock the inspector below:\n%s", size.w, size.h, text)
		case size.w < 60 && (g.place != shared.InspectorFull || strings.Contains(text, "╭─ Components")):
			t.Errorf("%dx%d did not show a full-screen inspector:\n%s", size.w, size.h, text)
		}
		a.inspect()
	}
}

func TestInventoryMouseSortExpandAndInspect(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	_ = screen(a)
	// Header row is y=3, first data row y=5, second y=6.
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 2, Y: 6, Button: tea.MouseLeft})
	if row, ok := a.inventoryCursor(); !ok || row.id != "A-001" {
		t.Fatalf("click selected %#v", row)
	}
	if !a.inv.expanded["A-001"] {
		t.Fatal("clicking the marker did not expand the asset")
	}
	_ = screen(a)
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 2, Y: 8, Button: tea.MouseLeft, Mod: tea.ModShift})
	if a.inv.table.SelectionCount() == 0 {
		t.Fatal("shift-click selected no rows")
	}
	_ = screen(a)
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 2, Y: 3, Button: tea.MouseLeft})
	if a.inv.sortField != "id" {
		t.Fatalf("header click sort = %q", a.inv.sortField)
	}
}

func TestInventoryHelpNamesBrowserKeys(t *testing.T) {
	a, _ := newTestApp(t)
	a.switchView(ViewAssets)
	a.handleAction(shared.ActionHelp)
	if !strings.Contains(screen(a), "Mouse:") {
		t.Error("help lacks the mouse line")
	}
	text := strings.Join(a.helpLines(), "\n")
	for _, want := range []string{"Show assets in the Inventory browser", "Cycle the Inventory type filter", "Show the Inventory coverage sheet"} {
		if !strings.Contains(text, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}
