package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// Space is one of the three work spaces, in the order of the 1-3 keys.
type Space int

const (
	SpaceReview Space = iota
	SpaceInventory
	SpaceReport
)

var spaceNames = [...]string{"Review", "Inventory", "Report"}

// View keeps the two Inventory roots and the 9.2 test helpers that still
// name a space by one of its former views.
type View int

const (
	ViewTodo View = iota
	ViewAssets
	ViewComponents
	ViewReport
)

var viewNames = [...]string{"To do", "Assets", "Components", "Report"}

// Panel names the list a key is scoped to.
const (
	PanelReview     shared.Panel = "review"
	PanelTodo       shared.Panel = "todo"
	PanelInventory  shared.Panel = "assetlist"
	PanelAssets     shared.Panel = "assets"
	PanelComponents shared.Panel = "components"
	PanelReport     shared.Panel = "report"
)

func (v View) panel() shared.Panel {
	switch v {
	case ViewAssets:
		return PanelAssets
	case ViewComponents:
		return PanelComponents
	case ViewReport:
		return PanelReport
	}
	return PanelTodo
}

func (a *App) panel() shared.Panel {
	switch a.space {
	case SpaceReview:
		return PanelReview
	case SpaceInventory:
		return PanelInventory
	default:
		return PanelReport
	}
}

// The inventory's own actions on top of the shared keys.
const (
	ActionViewReview       shared.Action = "view_review"
	ActionViewInventory    shared.Action = "view_inventory"
	ActionViewReport       shared.Action = "view_report"
	ActionInventoryAssets  shared.Action = "inventory_assets"
	ActionInventoryParts   shared.Action = "inventory_components"
	ActionVerify           shared.Action = "verify"
	ActionSetVersion       shared.Action = "set_version"
	ActionReject           shared.Action = "reject"
	ActionAdd              shared.Action = "add"
	ActionMerge            shared.Action = "merge"
	ActionSplit            shared.Action = "split"
	ActionRefresh          shared.Action = "refresh"
	ActionFilter           shared.Action = "filter"
	ActionSearch           shared.Action = "search"
	ActionSearchNext       shared.Action = "search_next"
	ActionSearchPrev       shared.Action = "search_prev"
	ActionClearFilter      shared.Action = "clear_filter"
	ActionToggleSelect     shared.Action = "toggle_select"
	ActionSelectVisible    shared.Action = "select_visible"
	ActionNote             shared.Action = "note"
	ActionSort             shared.Action = "sort"
	ActionTypeFilter       shared.Action = "type_filter"
	ActionCoverage         shared.Action = "coverage"
	ActionMenu             shared.Action = "actions"
	ActionInspect          shared.Action = "inspect"
	ActionFold             shared.Action = "fold"
	ActionUnfold           shared.Action = "unfold"
	ActionNextSection      shared.Action = "next_section"
	ActionPrevSection      shared.Action = "prev_section"
	ActionPageDown         shared.Action = "page_down"
	ActionPageUp           shared.Action = "page_up"
	ActionCopyRow          shared.Action = "copy_row"
	ActionReportUnverified shared.Action = "report_include_unverified"
	ActionReportIncomplete shared.Action = "report_allow_incomplete"
	ActionReportNotSeen    shared.Action = "report_include_not_seen"
)

// Catalog is the shared keys plus inventory's own. The palette moves to
// ctrl-p so slash is the Review queue's quick search, as the redesign asks.
func Catalog() shared.Catalog {
	c := shared.CommonCatalog()
	for i := range c {
		switch c[i].Action {
		case shared.ActionOpen:
			c[i].Summary = "Open the selected row, or expand the asset"
		case shared.ActionBack:
			c[i].Summary = "Close the inspector, or leave the expanded item"
		}
	}
	return append(c,
		shared.Definition{Action: ActionViewReview, Summary: "Show the Review queue", Scope: shared.GlobalScope(), Defaults: []string{"1"}, Works: true},
		shared.Definition{Action: ActionViewInventory, Summary: "Show the Inventory browser", Scope: shared.GlobalScope(), Defaults: []string{"2"}, Works: true},
		shared.Definition{Action: ActionViewReport, Summary: "Show the Report table", Scope: shared.GlobalScope(), Defaults: []string{"3"}, Works: true},
		shared.Definition{Action: ActionInventoryAssets, Summary: "Show assets in the Inventory browser", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{","}, Works: true},
		shared.Definition{Action: ActionInventoryParts, Summary: "Show components in the Inventory browser", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{"."}, Works: true},
		shared.Definition{Action: ActionVerify, Summary: "Verify the selected components", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"v"}, Works: true},
		shared.Definition{Action: ActionSetVersion, Summary: "Correct the version and verify", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"s"}, Works: true},
		shared.Definition{Action: ActionReject, Summary: "Reject the selected components", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"r"}, Works: true},
		shared.Definition{Action: ActionAdd, Summary: "Add an asset or component by hand", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{"n"}, Works: true},
		shared.Definition{Action: ActionMerge, Summary: "Merge the selected asset into another", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{"m"}, Works: true},
		shared.Definition{Action: ActionSplit, Summary: "Split components from the selected asset", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{"S"}, Works: true},
		shared.Definition{Action: ActionRefresh, Summary: "Read the inventory again", Scope: shared.GlobalScope(), Defaults: []string{"ctrl-r"}, Works: true},
		shared.Definition{Action: ActionFilter, Summary: "Filter this view by field", Scope: shared.ListScope(), Defaults: []string{"f"}, Works: true},
		shared.Definition{Action: ActionSearch, Summary: "Quick search this list", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"/"}, Works: true},
		shared.Definition{Action: ActionSearchNext, Summary: "Move to the next search row", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"n"}, Works: true},
		shared.Definition{Action: ActionSearchPrev, Summary: "Move to the previous search row", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"N"}, Works: true},
		shared.Definition{Action: ActionClearFilter, Summary: "Clear this view's filter and search", Scope: shared.GlobalScope(), Defaults: []string{"ctrl-f"}, Works: true},
		shared.Definition{Action: ActionToggleSelect, Summary: "Select or deselect the row", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"space", "x"}, Works: true},
		shared.Definition{Action: ActionSelectVisible, Summary: "Select every visible row", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"V"}, Works: true},
		shared.Definition{Action: ActionNote, Summary: "Add or edit the selected record's note", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"e"}, Works: true},
		shared.Definition{Action: ActionSort, Summary: "Sort this list", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"o"}, Works: true},
		shared.Definition{Action: ActionTypeFilter, Summary: "Cycle the Inventory type filter", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{"t"}, Works: true},
		shared.Definition{Action: ActionCoverage, Summary: "Show the Inventory coverage sheet", Scope: shared.PanelsScope(PanelInventory), Defaults: []string{"c"}, Works: true},
		shared.Definition{Action: ActionMenu, Summary: "Show the applicable actions", Scope: shared.PanelsScope(PanelReview, PanelInventory, PanelReport), Defaults: []string{"a"}, Works: true},
		shared.Definition{Action: ActionInspect, Summary: "Open or close the inspector", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"i"}, Works: true},
		shared.Definition{Action: ActionFold, Summary: "Collapse the asset or fold the row's group", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"left"}, Works: true},
		shared.Definition{Action: ActionUnfold, Summary: "Expand the asset or unfold the row's group", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"right"}, Works: true},
		shared.Definition{Action: ActionPrevSection, Summary: "Previous inspector section", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"["}, Works: true},
		shared.Definition{Action: ActionNextSection, Summary: "Next inspector section", Scope: shared.PanelsScope(PanelReview, PanelInventory), Defaults: []string{"]"}, Works: true},
		shared.Definition{Action: ActionPageDown, Summary: "Move one page down", Scope: shared.ListScope(), Defaults: []string{"pgdn"}, Works: true},
		shared.Definition{Action: ActionPageUp, Summary: "Move one page up", Scope: shared.ListScope(), Defaults: []string{"pgup"}, Works: true},
		shared.Definition{Action: ActionCopyRow, Summary: "Copy the report row's six columns", Scope: shared.PanelsScope(PanelReport), Defaults: []string{"c"}, Works: true},
		shared.Definition{Action: ActionReportUnverified, Summary: "Include unverified rows in the summary preview", Scope: shared.PanelsScope(PanelReport), Works: true},
		shared.Definition{Action: ActionReportIncomplete, Summary: "Allow stale or missing assessments in the summary preview", Scope: shared.PanelsScope(PanelReport), Works: true},
		shared.Definition{Action: ActionReportNotSeen, Summary: "Include components a later complete scan did not see", Scope: shared.PanelsScope(PanelReport), Works: true},
	)
}

type focus int

const (
	focusList focus = iota
	focusDetail
)

// target is one component and the revision the view read before deciding.
type target struct {
	ID  string
	Rev string
}

type formKind int

const (
	formFilter formKind = iota
	formSearch
	formSort
	formVerify
	formSetVersion
	formReject
	formAddChoice
	formAddAsset
	formAddComponent
	formMerge
	formSplit
	formNote
)

// reviewState is the Review queue's own cursor, selection, filter and sort.
// The table holds the cursor and selection; the other fields survive a
// refresh and a switch to another space.
type reviewState struct {
	table     *shared.Table
	filter    string
	search    string
	sortField string
	sortAsc   bool
}

func newReviewState() *reviewState {
	return &reviewState{
		table:     shared.NewTable(reviewColumns),
		sortField: "severity",
		sortAsc:   true,
	}
}

// menuState is the contextual action menu.
type menuState struct {
	title  string
	items  []menuItem
	cursor int
}

type menuItem struct {
	label  string
	action shared.Action
}

func (m *menuState) selected() (menuItem, bool) {
	if m == nil || len(m.items) == 0 {
		return menuItem{}, false
	}
	return m.items[min(max(m.cursor, 0), len(m.items)-1)], true
}

type formState struct {
	kind    formKind
	title   string
	form    *shared.Form
	targets []target
	source  string
}

// confirmState is one explicit yes/no before a destructive or bulk change.
type confirmState struct {
	title string
	text  string
	after func() tea.Cmd
}

type loadedMsg struct {
	data     Data
	warnings []string
	err      error
}

type commandDoneMsg struct {
	label  string
	result Result
}

type batchDoneMsg struct {
	label   string
	total   int
	results []Result
}

// App is the whole inventory TUI: the three spaces, their data, and the
// overlays that run commands. It never opens or writes the inventory itself.
type App struct {
	ctx      context.Context
	client   Runner
	theme    shared.Theme
	bindings *shared.Bindings
	catalog  shared.Catalog
	file     string
	clip     io.Writer

	width, height int
	data          Data
	loading       bool
	loaded        bool
	loadErr       string

	space    Space
	invTab   View
	review   *reviewState
	inv      *inventoryState
	report   *reportState
	focus    focus
	loadedAt time.Time

	// inspectOpen is the current space's on-demand inspector. The table keeps
	// full width while it is closed.
	inspectOpen  bool
	detailScroll int
	inspectSect  int
	inspectAt    []int
	lastClick    time.Time
	lastClickRow int

	notice         string
	noticeErr      bool
	coverage       bool
	coverageScroll int

	form       *formState
	confirm    *confirmState
	palette    *shared.Palette
	menu       *menuState
	help       bool
	helpScroll int
	errText    string
	errScroll  int
}

// New starts the interface on a theme. Set File and Clip from main, or in a
// test before Init.
func New(r Runner, theme shared.Theme) *App {
	catalog := Catalog()
	a := &App{
		ctx:     context.Background(),
		client:  r,
		theme:   theme,
		catalog: catalog,
		// The redesign makes slash quick search, so only ctrl-p opens the
		// command palette.
		bindings: shared.NewBindings(catalog, []shared.Setting{
			{Action: shared.ActionPalette, Keys: []string{"ctrl-p"}},
		}, nil),
		file:         "assetlist.jsonl",
		clip:         os.Stdout,
		width:        80,
		height:       24,
		invTab:       ViewAssets,
		review:       newReviewState(),
		inv:          newInventoryState(),
		report:       newReportState(),
		lastClickRow: -1,
	}
	return a
}

// SetFile names the inventory in the header and in error messages. The
// commands themselves get it through Client.File.
func (a *App) SetFile(path string) { a.file = path }

// SetClip changes where OSC 52 copy sequences are written.
func (a *App) SetClip(w io.Writer) { a.clip = w }

// Note is a start-up message, such as a theme problem.
func (a *App) Note(text string) {
	a.notice, a.noticeErr = term.CleanLine(text), true
}

// SetSize fixes the screen size for a headless test.
func (a *App) SetSize(width, height int) {
	a.width, a.height = max(width, 1), max(height, 1)
}

// Init reads the inventory.
func (a *App) Init() tea.Cmd { return a.refreshCmd() }

// Theme is the resolved look, for main and tests.
func (a *App) Theme() shared.Theme { return a.theme }

// View implements tea.Model.
func (a *App) View() tea.View {
	body := a.body()
	text := a.headerText() + "\n" + body + "\n" + a.footerText()
	v := tea.NewView(text)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.SetSize(msg.Width, msg.Height)
		return a, nil
	case loadedMsg:
		return a, a.applyLoaded(msg)
	case commandDoneMsg:
		return a, a.applyCommand(msg)
	case batchDoneMsg:
		return a, a.applyBatch(msg)
	case tea.KeyPressMsg:
		return a.handleKey(msg)
	case tea.MouseClickMsg:
		return a, a.handleMouseClick(msg)
	case tea.MouseWheelMsg:
		return a, a.handleMouseWheel(msg)
	}
	return a, nil
}

func (a *App) refreshCmd() tea.Cmd {
	a.loading = true
	a.review.table.SetDim(true)
	a.inv.table.SetDim(true)
	a.report.table.SetDim(true)
	client := a.client
	ctx := a.ctx
	options := a.reportOptions()
	return func() tea.Msg {
		data, warnings, err := load(client, ctx, options)
		return loadedMsg{data: data, warnings: warnings, err: err}
	}
}

// load is a package function so a test can call the same path as the Cmd.
func load(client Runner, ctx context.Context, options SummaryOptions) (Data, []string, error) {
	return loadWith(client, ctx, options)
}

// loadWith runs the public read commands through any Runner. The report rows
// come last and their failure is kept apart: a missing or refused summary must
// not stop the other views from loading.
func loadWith(client Runner, ctx context.Context, options SummaryOptions) (Data, []string, error) {
	var data Data
	var warnings []string
	steps := []struct {
		args []string
		into any
	}{
		{[]string{"component", "get"}, &data.Components},
		{[]string{"asset", "get"}, &data.Assets},
		{[]string{"list", "--kind", "inventory-service"}, &data.Services},
		{[]string{"list", "--kind", "inventory-observation"}, &data.Observations},
		{[]string{"list", "--kind", "inventory-scan"}, &data.Scans},
	}
	for _, step := range steps {
		result := client.Run(ctx, step.args)
		if !result.OK() {
			return data, warnings, fmt.Errorf("%s: %s", strings.Join(step.args, " "), result.Message())
		}
		more, err := decodeLines(result.Stdout, step.into)
		warnings = append(warnings, more...)
		if err != nil {
			return data, warnings, fmt.Errorf("%s: %v", strings.Join(step.args, " "), err)
		}
	}
	data.Index()
	loadSummary(client, ctx, &data, options)
	return data, warnings, nil
}

// loadSummary runs the report's own read command. It keeps decoded rows even
// when the command exits 1 after printing a refusal, and records the failure
// and warnings on the data instead of failing the whole load. They are shown
// only in the Report view, so the other views keep their old notices.
func loadSummary(client Runner, ctx context.Context, data *Data, options SummaryOptions) {
	result := client.Run(ctx, options.Args())
	warnings, err := decodeLines(result.Stdout, &data.Summaries)
	data.SummaryWarnings = append(data.SummaryWarnings, warnings...)
	switch {
	case err != nil && result.Message() != "":
		data.SummaryErr = err.Error() + "; " + result.Message()
	case err != nil:
		data.SummaryErr = err.Error()
	case !result.OK():
		data.SummaryErr = result.Message()
	}
}

func (a *App) applyLoaded(msg loadedMsg) tea.Cmd {
	a.loading = false
	a.loaded = true
	if msg.err != nil {
		a.loadErr = msg.err.Error()
		a.setError("reading the inventory", msg.err.Error())
		return nil
	}
	a.loadErr = ""
	a.errText = ""
	a.data = msg.data
	a.rebuild()
	if len(msg.warnings) > 0 {
		a.notice, a.noticeErr = strings.Join(msg.warnings, " · "), true
	}
	return nil
}

func (a *App) applyCommand(msg commandDoneMsg) tea.Cmd {
	a.loading = false
	if !msg.result.OK() {
		detail := msg.result.Message()
		if msg.result.Code == 3 {
			detail = "nothing was written (exit 3); " + detail
		}
		a.setError(msg.label, detail)
		return a.refreshCmd()
	}
	a.errText = ""
	a.notice, a.noticeErr = msg.label+" done", false
	a.clearSelection()
	return a.refreshCmd()
}

func (a *App) applyBatch(msg batchDoneMsg) tea.Cmd {
	a.loading = false
	good := 0
	var failed *Result
	for i := range msg.results {
		if msg.results[i].OK() {
			good++
			continue
		}
		failed = &msg.results[i]
		break
	}
	if failed != nil {
		total := msg.total
		if total == 0 {
			total = len(msg.results)
		}
		text := fmt.Sprintf("%s: %d of %d done; %s", msg.label, good, total, failed.Message())
		a.setError(msg.label, text)
		return a.refreshCmd()
	}
	a.errText = ""
	a.notice = fmt.Sprintf("%s: %d done", msg.label, good)
	a.noticeErr = false
	a.clearSelection()
	return a.refreshCmd()
}

func (a *App) setError(label, text string) {
	a.errText = label + "\n\n" + term.CleanBlock(text)
	a.errScroll = 0
}

func (a *App) setNotice(text string, bad bool) {
	a.notice, a.noticeErr = term.CleanLine(text), bad
}

// handleKey sends keys to an open overlay first, then to the bindings.
func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := shared.KeyFrom(msg)
	if key.Ctrl && key.Code == 'c' {
		return a, tea.Quit
	}
	a.notice = ""
	switch {
	case a.form != nil:
		outcome := a.form.form.Update(msg)
		switch outcome {
		case shared.OutcomeBack:
			a.form = nil
		case shared.OutcomeRun:
			return a, a.submitForm()
		}
		return a, nil
	case a.confirm != nil:
		switch {
		case key.Code == 'y', key.Code == 'Y', key.Code == tea.KeyEnter:
			after := a.confirm.after
			a.confirm = nil
			if after != nil {
				return a, after()
			}
		case key.Code == 'n', key.Code == 'N', key.Code == tea.KeyEsc:
			a.confirm = nil
			a.setNotice("cancelled", false)
		}
		return a, nil
	case a.palette != nil:
		return a.handlePalette(msg)
	case a.menu != nil:
		return a.handleMenu(msg)
	case a.coverage:
		switch key.Code {
		case tea.KeyEsc, tea.KeyEnter, 'c':
			a.coverage = false
		case tea.KeyDown, 'j':
			a.coverageScroll++
		case tea.KeyUp, 'k':
			a.coverageScroll = max(a.coverageScroll-1, 0)
		case 'q':
			return a, tea.Quit
		}
		return a, nil
	case a.help:
		switch key.Code {
		case tea.KeyEsc, '?', 'q':
			a.help = false
		case tea.KeyDown, 'j':
			a.helpScroll++
		case tea.KeyUp, 'k':
			a.helpScroll = max(a.helpScroll-1, 0)
		}
		return a, nil
	case a.errText != "":
		switch {
		case key.Ctrl && key.Code == 'r':
			a.errText = ""
			return a, a.refreshCmd()
		case key.Code == tea.KeyEsc, key.Code == tea.KeyEnter:
			a.errText = ""
		case key.Code == 'q':
			return a, tea.Quit
		}
		return a, nil
	}
	action, ok := a.bindings.Action(key, a.panel())
	if !ok {
		return a, nil
	}
	return a.handleAction(action)
}

func (a *App) handlePalette(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := shared.KeyFrom(msg)
	p := a.palette
	switch {
	case key.Code == tea.KeyEsc:
		a.palette = nil
	case key.Code == tea.KeyEnter:
		entry, ok := p.Selected()
		if !ok {
			return a, nil
		}
		if _, immediate := p.Choose(); immediate {
			a.palette = nil
			return a.handleAction(shared.Action(entry.Name))
		}
	case key.Code == tea.KeyUp:
		p.Move(-1)
	case key.Code == tea.KeyDown:
		p.Move(1)
	case key.Code == tea.KeyBackspace:
		p.Backspace()
	case key.Ctrl && key.Code == 'u':
		p.Query, p.Sel, p.Open = "", 0, nil
	case !key.Ctrl && !key.Alt && key.Text != "":
		p.Type(key.Text)
	}
	return a, nil
}

func (a *App) handleAction(action shared.Action) (tea.Model, tea.Cmd) {
	switch action {
	case shared.ActionPalette:
		a.openPalette()
	case shared.ActionQuit:
		return a, tea.Quit
	case shared.ActionHelp:
		a.help, a.helpScroll = true, 0
	case shared.ActionFocusNext, shared.ActionFocusPrev:
		if a.inspectOpen {
			if a.focus == focusDetail {
				a.focus = focusList
			} else {
				a.focus = focusDetail
			}
		} else {
			a.inspect()
		}
	case shared.ActionDown:
		a.move(1)
	case shared.ActionUp:
		a.move(-1)
	case shared.ActionTop:
		a.jump(false)
	case shared.ActionBottom:
		a.jump(true)
	case shared.ActionOpen:
		a.inspect()
	case shared.ActionBack:
		a.back()
	case shared.ActionCopy:
		a.copySelected(false)
	case shared.ActionCopyRef:
		a.copySelected(true)
	case ActionCopyRow:
		a.copyReportRow()
	case ActionReportUnverified:
		if a.space != SpaceReport {
			a.switchSpace(SpaceReport)
		}
		a.report.includeUnverified = !a.report.includeUnverified
		a.setNotice("summary scope: "+a.reportOptions().Text(), false)
		return a, a.refreshCmd()
	case ActionReportIncomplete:
		if a.space != SpaceReport {
			a.switchSpace(SpaceReport)
		}
		a.report.allowIncomplete = !a.report.allowIncomplete
		a.setNotice("summary scope: "+a.reportOptions().Text(), false)
		return a, a.refreshCmd()
	case ActionReportNotSeen:
		if a.space != SpaceReport {
			a.switchSpace(SpaceReport)
		}
		a.report.includeNotSeen = !a.report.includeNotSeen
		a.setNotice("summary scope: "+a.reportOptions().Text(), false)
		return a, a.refreshCmd()
	case ActionViewReview:
		a.switchSpace(SpaceReview)
	case ActionViewInventory:
		a.switchSpace(SpaceInventory)
	case ActionViewReport:
		a.switchSpace(SpaceReport)
	case ActionInventoryAssets:
		if a.space != SpaceInventory {
			a.switchSpace(SpaceInventory)
		}
		a.setInventoryRoot(ViewAssets)
		a.setNotice("Inventory root: assets", false)
	case ActionInventoryParts:
		if a.space != SpaceInventory {
			a.switchSpace(SpaceInventory)
		}
		a.setInventoryRoot(ViewComponents)
		a.setNotice("Inventory root: components", false)
	case ActionVerify:
		a.verifyForm(false)
	case ActionSetVersion:
		a.verifyForm(true)
	case ActionReject:
		a.rejectForm()
	case ActionAdd:
		a.openAddChoice()
	case ActionMerge:
		a.mergeForm()
	case ActionSplit:
		a.splitForm()
	case ActionRefresh:
		a.notice = "refreshing…"
		return a, a.refreshCmd()
	case ActionFilter:
		a.openFilter()
	case ActionSearch:
		a.openSearch()
	case ActionSearchNext, ActionSearchPrev:
		a.searchMove(action == ActionSearchNext)
	case ActionClearFilter:
		a.clearFilters()
	case ActionToggleSelect:
		a.toggleSelect()
	case ActionSelectVisible:
		a.selectVisible()
	case ActionNote:
		a.noteForm()
	case ActionSort:
		a.openSort()
	case ActionTypeFilter:
		a.cycleTypeFilter()
	case ActionCoverage:
		if a.space == SpaceInventory {
			a.coverage, a.coverageScroll = true, 0
		}
	case ActionMenu:
		a.openMenu()
	case ActionInspect:
		a.inspect()
	case ActionFold:
		switch a.space {
		case SpaceReview:
			if a.review.table.ToggleFold() {
				a.buildReview()
			}
		case SpaceInventory:
			if a.focus == focusList {
				a.collapseInventory()
			}
		case SpaceReport:
			if a.report.table.ToggleFold() {
				a.buildReport()
			}
		}
	case ActionUnfold:
		switch a.space {
		case SpaceReview:
			if _, row, ok := a.review.table.Selected(); ok {
				if a.review.table.Unfold(row.Group) {
					a.buildReview()
				}
			}
		case SpaceInventory:
			if a.focus == focusList {
				a.expandInventory()
			}
		case SpaceReport:
			if _, row, ok := a.report.table.Selected(); ok {
				if a.report.table.Unfold(row.Group) {
					a.buildReport()
				}
			}
		}
	case ActionPrevSection:
		if a.inspectOpen {
			a.jumpInspectorSection(-1)
		}
	case ActionNextSection:
		if a.inspectOpen {
			a.jumpInspectorSection(1)
		}
	case ActionPageDown:
		switch a.space {
		case SpaceReview:
			a.review.table.Page(1, a.reviewTableHeight())
		case SpaceInventory:
			a.inv.table.Page(1, a.inventoryTableHeight())
		case SpaceReport:
			a.report.table.Page(1, a.reportTableHeight())
		}
	case ActionPageUp:
		switch a.space {
		case SpaceReview:
			a.review.table.Page(-1, a.reviewTableHeight())
		case SpaceInventory:
			a.inv.table.Page(-1, a.inventoryTableHeight())
		case SpaceReport:
			a.report.table.Page(-1, a.reportTableHeight())
		}
	}
	return a, nil
}

func (a *App) switchSpace(space Space) {
	a.space = space
	a.focus = focusList
	a.coverage = false
	a.inspectOpen = false
	a.detailScroll = 0
	a.inspectSect = 0
	a.form = nil
	a.confirm = nil
	a.palette = nil
	a.menu = nil
	a.help = false
}

// switchView keeps the 9.2 test helper working for the spaces.
func (a *App) switchView(v View) {
	switch v {
	case ViewAssets, ViewComponents:
		a.switchSpace(SpaceInventory)
		a.setInventoryRoot(v)
	case ViewReport:
		a.switchSpace(SpaceReport)
	default:
		a.switchSpace(SpaceReview)
	}
}

func (a *App) move(delta int) {
	if a.focus == focusDetail {
		a.scrollInspector(delta)
		return
	}
	switch a.space {
	case SpaceReview:
		a.review.table.Move(delta)
	case SpaceInventory:
		a.inv.table.Move(delta)
	case SpaceReport:
		a.report.table.Move(delta)
	}
}

func (a *App) scrollInspector(delta int) {
	lines := len(a.detailLines())
	_, view := a.detailSize()
	maxScroll := max(lines-view, 0)
	a.detailScroll = min(max(a.detailScroll+delta, 0), maxScroll)
}

func (a *App) jump(bottom bool) {
	if a.focus == focusDetail {
		lines := len(a.detailLines())
		_, view := a.detailSize()
		if bottom {
			a.detailScroll = max(lines-view, 0)
		} else {
			a.detailScroll = 0
		}
		return
	}
	table := a.review.table
	switch a.space {
	case SpaceInventory:
		table = a.inv.table
	case SpaceReport:
		table = a.report.table
	}
	if bottom {
		table.Bottom()
	} else {
		table.Top()
	}
}

func (a *App) inspect() {
	if a.inspectOpen {
		a.inspectOpen = false
		a.focus = focusList
		a.detailScroll = 0
		return
	}
	table := a.review.table
	switch a.space {
	case SpaceInventory:
		table = a.inv.table
	case SpaceReport:
		table = a.report.table
	}
	if _, _, ok := table.Selected(); ok {
		a.inspectOpen = true
		a.focus = focusDetail
		a.detailScroll = 0
		a.inspectSect = 0
		return
	}
	a.setNotice("nothing is selected", true)
}

func (a *App) back() {
	if a.inspectOpen {
		a.inspectOpen = false
		a.focus = focusList
		a.detailScroll = 0
		return
	}
	if a.focus == focusDetail {
		a.focus = focusList
		return
	}
	switch a.space {
	case SpaceReview:
		switch {
		case a.review.filter != "" || a.review.search != "":
			a.clearFilters()
		case a.review.table.SelectionCount() > 0:
			a.review.table.ClearSelection()
			a.setNotice("selection cleared", false)
		}
	case SpaceInventory:
		switch {
		case a.inv.filter != "" || a.inv.search != "" || a.inv.typeFilter != "":
			a.clearFilters()
		case a.inv.table.SelectionCount() > 0:
			a.inv.table.ClearSelection()
			a.setNotice("selection cleared", false)
		default:
			if row, ok := a.inventoryCursor(); ok && row.asset != nil && a.inv.expanded[row.asset.ID] {
				a.inv.expanded[row.asset.ID] = false
				a.buildInventory()
			}
		}
	case SpaceReport:
		if a.report.filter != "" || a.report.search != "" {
			a.clearFilters()
		}
	}
}

func (a *App) toggleSelect() {
	switch a.space {
	case SpaceReview:
		a.review.table.ToggleSelect()
		a.setNotice(fmt.Sprintf("%d selected", a.review.table.SelectionCount()), false)
	case SpaceInventory:
		a.inv.table.ToggleSelect()
		a.setNotice(fmt.Sprintf("%d selected", a.inv.table.SelectionCount()), false)
	case SpaceReport:
		a.setNotice("report rows are read-only; select components in Review", true)
	}
}

func (a *App) selectVisible() {
	switch a.space {
	case SpaceReview:
		a.setNotice(fmt.Sprintf("%d selected", a.review.table.SelectVisible()), false)
	case SpaceInventory:
		a.setNotice(fmt.Sprintf("%d selected", a.inv.table.SelectVisible()), false)
	case SpaceReport:
		a.setNotice("report rows are read-only; select components in Review", true)
	}
}

func (a *App) clearFilters() {
	switch a.space {
	case SpaceReview:
		a.review.filter, a.review.search = "", ""
		a.buildReview()
		a.setNotice("filter and search cleared", false)
	case SpaceInventory:
		a.inv.filter, a.inv.search, a.inv.typeFilter = "", "", ""
		a.buildInventory()
		a.setNotice("filter, type and search cleared", false)
	case SpaceReport:
		a.report.filter, a.report.search = "", ""
		a.buildReport()
		a.setNotice("filter and search cleared", false)
	}
}

func (a *App) clearSelection() {
	switch a.space {
	case SpaceReview:
		a.review.table.ClearSelection()
	case SpaceInventory:
		a.inv.table.ClearSelection()
	}
}

func (a *App) componentTargets() []target {
	if a.space == SpaceReview {
		return a.reviewTargets()
	}
	if a.space != SpaceInventory {
		return nil
	}
	ids := a.inv.table.SelectedIDs()
	if len(ids) == 0 {
		if row, ok := a.inventoryCursor(); ok && row.component != nil {
			ids = []string{row.component.ID}
		}
	}
	var out []target
	for _, id := range ids {
		if c := a.data.Component(id); c != nil {
			out = append(out, target{ID: c.ID, Rev: c.Rev})
		}
	}
	return out
}

func (a *App) assetAtCursor() *Asset {
	if a.space != SpaceInventory {
		return nil
	}
	if row, ok := a.inventoryCursor(); ok {
		if row.asset != nil {
			return row.asset
		}
		if row.component != nil {
			return a.data.Asset(row.component.AssetID)
		}
		if row.service != nil {
			return a.data.Asset(row.service.AssetID)
		}
	}
	return nil
}

func (a *App) componentAtCursor() *Component {
	if a.space == SpaceReview {
		return a.reviewAtCursor()
	}
	if a.space == SpaceInventory {
		if row, ok := a.inventoryCursor(); ok {
			return row.component
		}
	}
	return nil
}

func (a *App) openFilter() {
	switch a.space {
	case SpaceReview:
		f := shared.NewForm([]shared.Field{{Name: "FILTER", Label: "Field filter", Kind: shared.FieldText}})
		f.SetValue(0, a.review.filter)
		a.form = &formState{kind: formFilter, title: "Filter Review", form: f}
	case SpaceInventory:
		f := shared.NewForm([]shared.Field{{Name: "FILTER", Label: "Field filter", Kind: shared.FieldText}})
		f.SetValue(0, a.inv.filter)
		a.form = &formState{kind: formFilter, title: "Filter " + a.inventoryRootName(), form: f}
	case SpaceReport:
		f := shared.NewForm([]shared.Field{{Name: "FILTER", Label: "Field filter", Kind: shared.FieldText}})
		f.SetValue(0, a.report.filter)
		a.form = &formState{kind: formFilter, title: "Filter Report", form: f}
	}
}

func (a *App) openSearch() {
	title := "Search Review"
	value := a.review.search
	switch a.space {
	case SpaceInventory:
		title = "Search " + a.inventoryRootName()
		value = a.inv.search
	case SpaceReport:
		title = "Search Report"
		value = a.report.search
	}
	f := shared.NewForm([]shared.Field{{Name: "SEARCH", Label: "Quick search", Kind: shared.FieldText}})
	f.SetValue(0, value)
	a.form = &formState{kind: formSearch, title: title, form: f}
}

func (a *App) openSort() {
	switch a.space {
	case SpaceInventory:
		dir := "ascending"
		if !a.inv.sortAsc {
			dir = "descending"
		}
		f := shared.NewForm([]shared.Field{
			{Name: "FIELD", Label: "Sort by", Kind: shared.FieldChoice, Options: a.inventorySortFields(), Default: a.inv.sortField, Required: true},
			{Name: "DIRECTION", Label: "Direction", Kind: shared.FieldChoice, Options: []string{"ascending", "descending"}, Default: dir, Required: true},
			{Name: "GROUP", Label: "Group by", Kind: shared.FieldChoice, Options: a.inventoryGroupFields(), Default: groupOrNone(a.inv.groupField), Required: true},
		})
		a.form = &formState{kind: formSort, title: "Sort " + a.inventoryRootName(), form: f}
	case SpaceReport:
		dir := "ascending"
		if !a.report.sortAsc {
			dir = "descending"
		}
		f := shared.NewForm([]shared.Field{
			{Name: "FIELD", Label: "Sort by", Kind: shared.FieldChoice, Options: reportSortFields, Default: a.report.sortField, Required: true},
			{Name: "DIRECTION", Label: "Direction", Kind: shared.FieldChoice, Options: []string{"ascending", "descending"}, Default: dir, Required: true},
			{Name: "GROUP", Label: "Group by", Kind: shared.FieldChoice, Options: a.reportGroupFields(), Default: groupOrNone(a.report.groupField), Required: true},
		})
		a.form = &formState{kind: formSort, title: "Sort Report", form: f}
	default:
		dir := "ascending"
		if !a.review.sortAsc {
			dir = "descending"
		}
		f := shared.NewForm([]shared.Field{
			{Name: "FIELD", Label: "Sort by", Kind: shared.FieldChoice, Options: reviewSortFields, Default: a.review.sortField, Required: true},
			{Name: "DIRECTION", Label: "Direction", Kind: shared.FieldChoice, Options: []string{"ascending", "descending"}, Default: dir, Required: true},
		})
		a.form = &formState{kind: formSort, title: "Sort Review", form: f}
	}
}

func groupOrNone(value string) string {
	if value == "" {
		return "none"
	}
	return value
}

func (a *App) searchMove(next bool) {
	table := a.review.table
	query := a.review.search
	switch a.space {
	case SpaceInventory:
		table = a.inv.table
		query = a.inv.search
	case SpaceReport:
		table = a.report.table
		query = a.report.search
	}
	if query == "" {
		a.setNotice("press / to search first", true)
		return
	}
	delta := 1
	if !next {
		delta = -1
	}
	if table.Move(delta) {
		return
	}
	a.setNotice("no more matching rows", false)
}

func (a *App) openPalette() {
	var entries []shared.Entry
	for _, d := range a.catalog {
		if d.Action == shared.ActionPalette {
			continue
		}
		entries = append(entries, shared.Entry{
			Kind: shared.TUIActionKind, Name: string(d.Action), Summary: d.Summary,
		})
	}
	a.palette = &shared.Palette{
		Entries: entries,
		Kinds:   []shared.Kind{shared.TUIActionKind},
		Prefix:  "assetlist",
	}
}

func (a *App) noteForm() {
	id, item, ok := a.currentItem()
	if !ok {
		a.setNotice("select a record first", true)
		return
	}
	value := ""
	var rev string
	switch record := item.Data.(type) {
	case *Component:
		value, rev = record.Notes, record.Rev
	case *Asset:
		value, rev = record.Notes, record.Rev
	default:
		a.setNotice("this row cannot take a note", true)
		return
	}
	f := shared.NewForm([]shared.Field{{Name: "NOTES", Label: "Note", Kind: shared.FieldText, Default: value}})
	a.form = &formState{kind: formNote, title: "Note for " + id, form: f, targets: []target{{ID: id, Rev: rev}}}
}

func (a *App) openAddChoice() {
	if a.space == SpaceReport {
		a.setNotice("report rows are read-only; switch to Review or Inventory to add by hand", true)
		return
	}
	kind := "asset"
	if a.space == SpaceInventory && a.invTab == ViewComponents {
		kind = "component"
	}
	f := shared.NewForm([]shared.Field{{
		Name: "KIND", Label: "Add", Kind: shared.FieldChoice,
		Options: []string{"asset", "component"}, Default: kind, Required: true,
	}})
	a.form = &formState{kind: formAddChoice, title: "Add by hand", form: f}
}

func (a *App) openAddAsset() {
	f := shared.NewForm([]shared.Field{
		{Name: "HOSTNAME", Label: "Hostname", Kind: shared.FieldText},
		{Name: "IP", Label: "IP addresses (comma-separated)", Kind: shared.FieldText},
		{Name: "MAC", Label: "MAC addresses (comma-separated)", Kind: shared.FieldText},
		{Name: "SITE", Label: "Site", Kind: shared.FieldText},
		{Name: "TYPE", Label: "Type", Kind: shared.FieldChoice, Options: []string{"server", "workstation", "network-device", "printer", "mobile", "embedded", "other"}, Default: "server"},
		{Name: "NOTES", Label: "Notes", Kind: shared.FieldText},
	})
	a.form = &formState{kind: formAddAsset, title: "Add an asset", form: f}
}

func (a *App) openAddComponent() {
	f := shared.NewForm([]shared.Field{
		{Name: "TYPE", Label: "Type", Kind: shared.FieldChoice, Options: []string{"software", "os", "hardware"}, Default: "software", Required: true},
		{Name: "ASSET", Label: "Asset ID", Kind: shared.FieldText, Required: true},
		{Name: "PRODUCT", Label: "Product", Kind: shared.FieldText},
		{Name: "VERSION", Label: "Version", Kind: shared.FieldText},
		{Name: "MANUFACTURER", Label: "Manufacturer", Kind: shared.FieldText},
		{Name: "MODEL", Label: "Model", Kind: shared.FieldText},
		{Name: "CPE", Label: "CPE", Kind: shared.FieldText},
		{Name: "PATH", Label: "Path", Kind: shared.FieldText},
		{Name: "NOTES", Label: "Notes", Kind: shared.FieldText},
		{Name: "UNVERIFIED", Label: "Leave unverified", Kind: shared.FieldFlag},
	})
	if asset := a.assetAtCursor(); asset != nil {
		f.SetValue(1, asset.ID)
	}
	a.form = &formState{kind: formAddComponent, title: "Add a component", form: f}
}

func (a *App) verifyForm(version bool) {
	targets := a.componentTargets()
	if len(targets) == 0 {
		a.setNotice("select a component first", true)
		return
	}
	if version && len(targets) > 1 {
		a.setNotice("correct the version one component at a time", true)
		return
	}
	opens := func() tea.Cmd {
		var fields []shared.Field
		if version {
			fields = append(fields, shared.Field{Name: "VERSION", Label: "Corrected version", Kind: shared.FieldText, Required: true})
		}
		fields = append(fields, shared.Field{Name: "NOTE", Label: "Note: how it was checked", Kind: shared.FieldText, Required: true})
		f := shared.NewForm(fields)
		title := "Verify"
		if version {
			title = "Correct version and verify"
		}
		if len(targets) > 1 {
			title += fmt.Sprintf(" %d components", len(targets))
		}
		a.form = &formState{kind: formVerify, title: title, form: f, targets: targets}
		a.form.kind = formVerify
		if version {
			a.form.kind = formSetVersion
		}
		return nil
	}
	if len(targets) > 1 {
		a.confirm = &confirmState{
			title: "Verify several components?",
			text:  a.reviewConfirmation("Verify", targets),
			after: opens,
		}
		return
	}
	opens()
}

func (a *App) rejectForm() {
	targets := a.componentTargets()
	if len(targets) == 0 {
		a.setNotice("select a component first", true)
		return
	}
	opens := func() tea.Cmd {
		f := shared.NewForm([]shared.Field{{Name: "NOTE", Label: "Note: why it is not wanted", Kind: shared.FieldText, Required: true}})
		a.form = &formState{kind: formReject, title: "Reject", form: f, targets: targets}
		return nil
	}
	if len(targets) > 1 {
		a.confirm = &confirmState{
			title: "Reject several components?",
			text:  a.reviewConfirmation("Reject", targets),
			after: opens,
		}
		return
	}
	opens()
}

func (a *App) mergeForm() {
	asset := a.assetAtCursor()
	if asset == nil {
		a.setNotice("select an asset, or a component or service on one, to merge", true)
		return
	}
	if len(a.data.Assets) < 2 {
		a.setNotice("merge needs two assets", true)
		return
	}
	var options []string
	for _, other := range a.data.Assets {
		if other.ID == asset.ID {
			continue
		}
		options = append(options, fmt.Sprintf("%s  %s  (%d components, %d services)",
			other.ID, other.Title(), len(a.data.ComponentsOn(other.ID)), len(a.data.ServicesOn(other.ID))))
	}
	sort.Strings(options)
	f := shared.NewForm([]shared.Field{{
		Name: "TARGET", Label: "Asset to keep", Kind: shared.FieldChoice,
		Options: options, Default: options[0], Required: true,
	}})
	a.form = &formState{kind: formMerge, title: "Merge " + asset.ID + " " + asset.Title(), form: f, source: asset.ID}
}

func (a *App) splitForm() {
	asset := a.assetAtCursor()
	if asset == nil {
		a.setNotice("select an asset, or a component or service on one, to split", true)
		return
	}
	components := a.data.ComponentsOn(asset.ID)
	if len(components) == 0 {
		a.setNotice(asset.ID+" has no components to split", true)
		return
	}
	ids := []string{}
	for _, c := range components {
		if a.inv.table.IsSelected(c.ID) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		for _, c := range components {
			ids = append(ids, c.ID)
		}
	}
	f := shared.NewForm([]shared.Field{
		{Name: "HOSTNAME", Label: "New hostname", Kind: shared.FieldText, Required: true},
		{Name: "IP", Label: "New IP address", Kind: shared.FieldText},
		{Name: "TYPE", Label: "Type", Kind: shared.FieldChoice, Options: []string{"server", "workstation", "network-device", "printer", "mobile", "embedded", "other"}, Default: "server"},
		{Name: "COMPONENTS", Label: "Components (comma-separated)", Kind: shared.FieldText, Default: strings.Join(ids, ","), Required: true},
	})
	a.form = &formState{kind: formSplit, title: "Split " + asset.ID + " " + asset.Title(), form: f, source: asset.ID}
}

// submitForm validates locally, then either runs a command or asks for
// confirmation. Every path that changes data starts from an explicit form
// submission.
func (a *App) submitForm() tea.Cmd {
	f := a.form
	if f == nil {
		return nil
	}
	values := f.values()
	switch f.kind {
	case formFilter:
		a.form = nil
		switch a.space {
		case SpaceReview:
			a.review.filter = values["FILTER"]
			a.buildReview()
			a.notice = "filter: " + a.review.filter
		case SpaceInventory:
			a.inv.filter = values["FILTER"]
			a.buildInventory()
			a.notice = "filter: " + a.inv.filter
		case SpaceReport:
			a.report.filter = values["FILTER"]
			a.buildReport()
			a.notice = "filter: " + a.report.filter
		}
		if values["FILTER"] == "" {
			a.notice = "filter cleared"
		}
		return nil
	case formSearch:
		a.form = nil
		switch a.space {
		case SpaceInventory:
			a.inv.search = values["SEARCH"]
			a.buildInventory()
			a.notice = "search: " + a.inv.search
		case SpaceReport:
			a.report.search = values["SEARCH"]
			a.buildReport()
			a.notice = "search: " + a.report.search
		default:
			a.review.search = values["SEARCH"]
			a.buildReview()
			a.notice = "search: " + a.review.search
		}
		if values["SEARCH"] == "" {
			a.notice = "search cleared"
		}
		return nil
	case formSort:
		a.form = nil
		switch a.space {
		case SpaceInventory:
			a.inv.sortField = values["FIELD"]
			a.inv.sortAsc = values["DIRECTION"] != "descending"
			a.inv.groupField = values["GROUP"]
			if a.inv.groupField == "none" {
				a.inv.groupField = ""
			}
			a.buildInventory()
			a.notice = "sorted by " + a.inv.sortField + " " + sortArrow(a.inv.sortAsc)
			if a.inv.groupField != "" {
				a.notice += " · grouped by " + a.inv.groupField
			}
		case SpaceReport:
			a.report.sortField = values["FIELD"]
			a.report.sortAsc = values["DIRECTION"] != "descending"
			a.report.groupField = values["GROUP"]
			if a.report.groupField == "none" {
				a.report.groupField = ""
			}
			a.buildReport()
			a.notice = "sorted by " + a.report.sortField + " " + sortArrow(a.report.sortAsc)
			if a.report.groupField != "" {
				a.notice += " · grouped by " + a.report.groupField
			}
		default:
			a.review.sortField = values["FIELD"]
			a.review.sortAsc = values["DIRECTION"] != "descending"
			a.buildReview()
			a.notice = "sorted by " + a.review.sortField + " " + sortArrow(a.review.sortAsc)
		}
		return nil
	case formNote:
		t := f.targets[0]
		note := values["NOTES"]
		args := []string{"component", "set", t.ID, "notes", note}
		if a.data.Component(t.ID) == nil {
			args = []string{"asset", "set", t.ID, "notes", note}
		}
		if t.Rev != "" {
			args = append(args, "--if-rev", t.Rev)
		}
		a.form = nil
		return a.run("saved the note for "+t.ID, args)
	case formAddChoice:
		a.form = nil
		if values["KIND"] == "component" {
			a.openAddComponent()
		} else {
			a.openAddAsset()
		}
		return nil
	case formVerify, formReject, formSetVersion:
		note := strings.TrimSpace(values["NOTE"])
		if note == "" {
			a.formErr("NOTE", "a note saying how it was checked is required")
			return nil
		}
		var cmds [][]string
		label := "verified"
		for _, t := range f.targets {
			args := []string{"component", "verify", t.ID}
			if f.kind == formReject {
				args = []string{"component", "reject", t.ID}
				label = "rejected"
			}
			if t.Rev != "" {
				args = append(args, "--if-rev", t.Rev)
			}
			if f.kind == formSetVersion && values["VERSION"] != "" {
				args = append(args, "--version", values["VERSION"])
			}
			args = append(args, "--note", note)
			cmds = append(cmds, args)
		}
		a.form = nil
		if len(cmds) == 1 {
			return a.run(label+" "+f.targets[0].ID, cmds[0])
		}
		return a.runBatch(label+" "+fmt.Sprint(len(cmds))+" components", cmds)
	case formAddAsset:
		args := []string{"asset", "add"}
		if values["HOSTNAME"] == "" && values["IP"] == "" && values["MAC"] == "" {
			a.formErr("HOSTNAME", "an asset needs a hostname, an IP address or a MAC address")
			return nil
		}
		for _, name := range []string{"hostname", "site", "type", "notes"} {
			v := values[strings.ToUpper(name)]
			if v != "" {
				args = append(args, "--"+name, v)
			}
		}
		for _, name := range []string{"ip", "mac"} {
			for _, v := range splitList(values[strings.ToUpper(name)]) {
				args = append(args, "--"+name, v)
			}
		}
		a.form = nil
		return a.run("added asset", args)
	case formAddComponent:
		args := []string{"component", "add", "--type", values["TYPE"], "--asset", values["ASSET"]}
		for _, name := range []string{"product", "version", "manufacturer", "model", "cpe", "path", "notes"} {
			v := values[strings.ToUpper(name)]
			if v != "" {
				args = append(args, "--"+name, v)
			}
		}
		if values["UNVERIFIED"] == "yes" {
			args = append(args, "--unverified")
		}
		a.form = nil
		return a.run("added component", args)
	case formMerge:
		target := firstField(values["TARGET"])
		if target == "" || target == f.source {
			a.formErr("TARGET", "merge needs another asset")
			return nil
		}
		source := f.source
		a.form = nil
		args := []string{"asset", "merge", source, "--into", target}
		guarded := []string{source, target}
		for _, c := range a.data.ComponentsOn(source) {
			guarded = append(guarded, c.ID)
		}
		args = append(args, a.revisionArgs(guarded...)...)
		a.confirm = &confirmState{
			title: "Merge " + source + " into " + target + "?",
			text:  a.mergeConfirmation(source, target),
			after: func() tea.Cmd {
				return a.run("merged "+source+" into "+target, args)
			},
		}
		return nil
	case formSplit:
		components := splitList(values["COMPONENTS"])
		if len(components) == 0 {
			a.formErr("COMPONENTS", "name at least one component to move")
			return nil
		}
		source := f.source
		args := append([]string{"asset", "split", source}, components...)
		for _, name := range []string{"hostname", "ip", "type"} {
			v := values[strings.ToUpper(name)]
			if v != "" {
				args = append(args, "--"+name, v)
			}
		}
		asset := values["HOSTNAME"]
		args = append(args, a.revisionArgs(append([]string{source}, components...)...)...)
		a.form = nil
		a.confirm = &confirmState{
			title: "Split from " + source + "?",
			text:  a.splitConfirmation(source, asset, components),
			after: func() tea.Cmd {
				return a.run("split from "+source, args)
			},
		}
		return nil
	}
	return nil
}

func (a *App) formErr(_ string, message string) {
	a.form.form.Err = message
	a.setNotice(message, true)
}

func (f *formState) values() map[string]string {
	out := map[string]string{}
	for i, field := range f.form.Fields {
		out[field.Name] = f.form.Value(i)
	}
	return out
}

func (a *App) run(label string, args []string) tea.Cmd {
	a.loading = true
	a.notice = label + "…"
	client := a.client
	ctx := a.ctx
	return func() tea.Msg {
		return commandDoneMsg{label: label, result: client.Run(ctx, args)}
	}
}

func (a *App) runBatch(label string, commands [][]string) tea.Cmd {
	a.loading = true
	a.notice = label + "…"
	client := a.client
	ctx := a.ctx
	return func() tea.Msg {
		results := make([]Result, 0, len(commands))
		for _, args := range commands {
			result := client.Run(ctx, args)
			results = append(results, result)
			if !result.OK() {
				break
			}
		}
		return batchDoneMsg{label: label, total: len(commands), results: results}
	}
}

// rebuild rebuilds every space's rows from the data.
func (a *App) rebuild() {
	a.buildReview()
	a.buildInventory()
	a.buildReport()
}

// recordRev is the revision the loaded view carries for an ID.
func (a *App) recordRev(id string) string {
	if asset := a.data.Asset(id); asset != nil {
		return asset.Rev
	}
	if component := a.data.Component(id); component != nil {
		return component.Rev
	}
	return ""
}

// revisionArgs names the records whose preview was confirmed. The command
// refuses with exit 3 if any of them changed after the TUI read it.
func (a *App) revisionArgs(ids ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if rev := a.recordRev(id); rev != "" {
			out = append(out, "--if-rev", id+"="+rev)
		}
	}
	return out
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
