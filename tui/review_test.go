package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	shared "github.com/astr4liteEx/chainkit/tui"
)

func TestReviewQueueGroupsColumnsAndCounts(t *testing.T) {
	a, _ := newTestApp(t)
	text := screen(a)
	for _, want := range []string{
		"COMPONENT", "PRODUCT", "TARGET / HOST", "STATUS / REASON", "COVERAGE", "UPDATED",
		"▾ unverified (1)", "▾ rejected/other (1)",
		"2 to decide", "1 conflict", "1 seen again",
		"nginx 1.24.0", "rejected; seen again",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Review queue lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Evidence (") || strings.Contains(text, "╭─ C-002") {
		t.Errorf("Review drew a permanent preview:\n%s", text)
	}
	if len(lines(text)) != 32 {
		t.Errorf("Review has %d lines, want 32", len(lines(text)))
	}
}

func TestReviewFilterSearchAndSort(t *testing.T) {
	a, _ := newTestApp(t)
	a.review.filter = "state:unverified"
	a.buildReview()
	if a.review.table.Len() != 1 || a.review.table.Rows()[0].ID != "C-002" {
		t.Fatalf("state filter = %d rows", a.review.table.Len())
	}
	a.review.filter = "has:conflict"
	a.buildReview()
	if a.review.table.Len() != 1 {
		t.Fatalf("conflict filter = %d rows", a.review.table.Len())
	}
	a.review.filter = "seen:<2026-12-03"
	a.buildReview()
	if a.review.table.Len() != 1 || a.review.table.Rows()[0].ID != "C-002" {
		t.Fatalf("date filter = %d rows", a.review.table.Len())
	}
	a.review.filter = ""
	a.review.search = "OpenSSH"
	a.buildReview()
	if a.review.table.Len() != 1 || a.review.table.Rows()[0].ID != "C-003" {
		t.Fatalf("quick search = %d rows", a.review.table.Len())
	}
	a.review.search = ""
	a.buildReview()

	data := fixtureData(t)
	data.Components = append(data.Components, &Component{
		ID: "C-910", Type: "software", Identity: Identity{Product: "Older"},
		Verification: &Verification{State: "unverified", At: "2026-12-04T09:00:00Z"},
		Review:       Review{Todo: true, Reasons: []string{"unverified"}},
	})
	data.Index()
	a.applyLoaded(loadedMsg{data: data})
	a.handleAction(ActionSort)
	if a.form == nil || a.form.kind != formSort {
		t.Fatal("sort opened no form")
	}
	a.form.form.SetValue(0, "updated")
	a.form.form.SetValue(1, "descending")
	if cmd := a.submitForm(); cmd != nil {
		t.Fatal("sort ran a command")
	}
	if a.review.sortField != "updated" || a.review.sortAsc {
		t.Fatalf("sort = %q asc=%v", a.review.sortField, a.review.sortAsc)
	}
	if got := a.review.table.Rows()[0].ID; got != "C-910" {
		t.Errorf("newest row = %s, want C-910", got)
	}
	if !strings.Contains(screen(a), "sort updated ↓") {
		t.Error("the sort indicator is not visible")
	}
	if a.review.table.SortColumn() != 6 {
		t.Errorf("sort marker column = %d", a.review.table.SortColumn())
	}
}

func TestReviewSelectionVisibleRangeAndNone(t *testing.T) {
	a, _ := newTestApp(t)
	a.handleAction(ActionSelectVisible)
	if got := a.review.table.SelectionCount(); got != 2 {
		t.Fatalf("select visible = %d", got)
	}
	if !strings.Contains(screen(a), "2 selected") {
		t.Error("the selection count is not in the header")
	}
	a.handleAction(shared.ActionBack)
	if a.review.table.SelectionCount() != 0 {
		t.Fatal("esc did not clear the selection")
	}
	a.review.table.Select(0)
	a.review.table.SetAnchor(0)
	if n := a.review.table.SelectRange(1); n != 2 {
		t.Fatalf("range = %d", n)
	}
	if got := a.review.table.SelectionCount(); got != 2 {
		t.Fatalf("range selection = %d", got)
	}
}

func TestReviewInspectorPlacementAndSections(t *testing.T) {
	a, _ := newTestApp(t)
	a.SetSize(110, 34)
	a.review.table.Select(0)
	a.inspect()
	if !a.inspectOpen {
		t.Fatal("inspector did not open")
	}
	g := a.reviewGeom(110, a.geometry().bodyH)
	if g.place != shared.InspectorSide || g.inspectW < 38 {
		t.Fatalf("wide geometry = %+v", g)
	}
	text := screen(a)
	for _, want := range []string{"╭─ Review", "Decision", "Evidence (2)"} {
		if !strings.Contains(text, want) {
			t.Errorf("inspector lacks %q:\n%s", want, text)
		}
	}
	all := strings.Join(a.detailLines(), "\n")
	for _, want := range []string{"Conflicts", "Related records", "Identity"} {
		if !strings.Contains(all, want) {
			t.Errorf("inspector content lacks %q", want)
		}
	}
	a.handleAction(ActionNextSection)
	if a.detailScroll == 0 {
		t.Error("] did not jump to the next section")
	}

	a, _ = newTestApp(t)
	a.SetSize(90, 34)
	a.review.table.Select(0)
	a.inspect()
	if g := a.reviewGeom(90, a.geometry().bodyH); g.place != shared.InspectorBottom || g.inspectH == 0 {
		t.Fatalf("medium geometry = %+v", g)
	}

	a, _ = newTestApp(t)
	a.SetSize(50, 34)
	a.review.table.Select(0)
	a.inspect()
	if g := a.reviewGeom(50, a.geometry().bodyH); g.place != shared.InspectorFull {
		t.Fatalf("narrow geometry = %+v", g)
	}
	if text := screen(a); strings.Contains(text, "╭─ Review") || !strings.Contains(text, "Decision") {
		t.Errorf("narrow inspector is not full screen:\n%s", text)
	}
}

func TestContextMenuAndBulkReject(t *testing.T) {
	a, runner := newTestApp(t)
	a.handleAction(ActionToggleSelect)
	a.handleAction(ActionToggleSelect)
	a.handleAction(ActionMenu)
	if a.menu == nil || !strings.Contains(screen(a), "Actions · Review") {
		t.Fatal("the action menu did not open")
	}
	for a.menu.cursor < 3 {
		a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	_, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.confirm == nil {
		t.Fatal("reject from the menu did not ask first")
	}
	if text := screen(a); !strings.Contains(text, "Reject 2 components?") ||
		!strings.Contains(text, "C-002  nginx 1.24.0") || !strings.Contains(text, "C-003  OpenSSH 9.3") {
		t.Fatalf("confirmation lacks identities:\n%s", text)
	}
	a.Update(keyMsg('y'))
	if a.form == nil {
		t.Fatal("yes did not open the note form")
	}
	a.form.form.SetValue(0, "not wanted")
	cmd := a.submitForm()
	if cmd == nil {
		t.Fatal("reject submitted no command")
	}
	a.Update(cmd())
	if len(runner.calls) != 2 {
		t.Fatalf("calls = %v", runner.calls)
	}
	for i, id := range []string{"C-002", "C-003"} {
		want := "component reject " + id + " --if-rev "
		if !strings.HasPrefix(key(runner.calls[i]), want) || !strings.Contains(key(runner.calls[i]), "--note not wanted") {
			t.Errorf("call %d = %s", i, key(runner.calls[i]))
		}
	}
}

func TestReviewMouseClickSortAndRange(t *testing.T) {
	a, _ := newTestApp(t)
	_ = screen(a)
	// Header line 3 (y=3); the first row is y=6 and the second group's row is y=8.
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 5, Y: 6, Button: tea.MouseLeft})
	if _, row, _ := a.review.table.Selected(); row.ID != "C-002" {
		t.Fatalf("click selected %s", row.ID)
	}
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 5, Y: 8, Button: tea.MouseLeft, Mod: tea.ModShift})
	if got := a.review.table.SelectionCount(); got != 2 {
		t.Fatalf("shift-click selected %d rows", got)
	}
	_ = a.handleMouseClick(tea.MouseClickMsg{X: 2, Y: 3, Button: tea.MouseLeft})
	if a.review.sortField != "component" || !a.review.sortAsc {
		t.Fatalf("header click sort = %q asc=%v", a.review.sortField, a.review.sortAsc)
	}
}

func TestReviewStatesAndGroups(t *testing.T) {
	a, _ := newTestApp(t)
	a.loading = true
	a.buildReview()
	if !strings.Contains(screen(a), "reading the inventory…") {
		t.Error("the loading state is not visible")
	}

	a, _ = newTestApp(t)
	a.applyLoaded(loadedMsg{data: Data{}})
	if !strings.Contains(screen(a), "Nothing needs a person") {
		t.Error("the empty Review state is missing")
	}

	a, _ = newTestApp(t)
	a.applyLoaded(loadedMsg{err: fmt.Errorf("component get: inventory: there is no inventory here")})
	if text := screen(a); !strings.Contains(text, "The command did not finish") ||
		!strings.Contains(text, "there is no inventory here") || !strings.Contains(text, "╭─ Review") {
		t.Errorf("the inline error did not keep the table:\n%s", text)
	}

	data := fixtureData(t)
	data.Components = append(data.Components,
		&Component{ID: "C-900", Type: "software", Identity: Identity{Product: "Stale"},
			Verification: &Verification{State: "verified", At: "2026-12-01T09:00:00Z"},
			Review: Review{
				Todo: true, Reasons: []string{"stale assessment"},
				Assessment: &Assessment{Stale: true},
			}},
		&Component{ID: "C-901", Type: "software", Identity: Identity{Product: "Gone"},
			Verification: &Verification{State: "verified", At: "2026-12-01T09:00:00Z"},
			Review: Review{
				Todo: true, Reasons: []string{"not seen by a later complete scan"}, NotSeen: true,
			}},
	)
	data.Index()
	a, _ = newTestApp(t)
	a.applyLoaded(loadedMsg{data: data})
	text := screen(a)
	for _, want := range []string{"▾ stale (1)", "▾ not seen (1)"} {
		if !strings.Contains(text, want) {
			t.Errorf("Review states lack %q:\n%s", want, text)
		}
	}
	var statuses []string
	for _, row := range a.reviewRows() {
		statuses = append(statuses, row.status)
	}
	joined := strings.Join(statuses, "\n")
	for _, want := range []string{"stale assessment", "not seen"} {
		if !strings.Contains(joined, want) {
			t.Errorf("Review row status lacks %q:\n%s", want, joined)
		}
	}
}

func TestHelpNamesTheMouse(t *testing.T) {
	a, _ := newTestApp(t)
	a.handleAction(shared.ActionHelp)
	text := screen(a)
	for _, want := range []string{"Mouse:", "double-click", "shift-click", "wheel"} {
		if !strings.Contains(text, want) {
			t.Errorf("help lacks %q:\n%s", want, text)
		}
	}
}

func TestSelectionHiddenByFilterIsMarkedAndNotActedOn(t *testing.T) {
	a, _ := newTestApp(t)
	a.handleAction(ActionSelectVisible)
	a.review.filter = "state:unverified"
	a.buildReview()
	if got := a.review.table.SelectionCount(); got != 2 {
		t.Fatalf("total selection = %d", got)
	}
	if got := a.review.table.HiddenSelectionCount(); got != 1 {
		t.Fatalf("hidden selection = %d", got)
	}
	if text := screen(a); !strings.Contains(text, "2 selected · 1 hidden by filter") {
		t.Fatalf("hidden selection is not marked:\n%s", text)
	}
	targets := a.reviewTargets()
	if len(targets) != 1 || targets[0].ID != "C-002" {
		t.Fatalf("a hidden row would be acted on: %#v", targets)
	}
}
