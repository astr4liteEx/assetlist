package tui

import (
	"fmt"
	"sort"
	"strings"

	shared "github.com/astr4liteEx/chainkit/tui"

	"github.com/astr4liteEx/chainkit/term"
)

// inventoryTypeFilters is the cycle the t key walks. It filters the browser
// without changing a record or running a command.
var inventoryTypeFilters = []string{"", "os", "hardware", "software", "service"}

// Asset root columns: identity first, then the coverage groups that drop on a
// narrow terminal.
var assetColumns = []shared.Column{
	{Title: "ID", Width: 14, Min: 12, Priority: 0},
	{Title: "HOST / CHILD", Width: 28, Min: 12, Priority: 0},
	{Title: "TYPE", Width: 9, Min: 4, Priority: 3, DropBelow: 106},
	{Title: "SITE", Width: 12, Min: 5, Priority: 2, DropBelow: 100},
	{Title: "IPS", Width: 16, Min: 6, Priority: 2, DropBelow: 100},
	{Title: "COMPONENTS", Width: 16, Min: 8, Priority: 1},
	{Title: "SERVICES", Width: 10, Min: 9, Priority: 3, DropBelow: 100},
	{Title: "COVERAGE", Width: 14, Min: 7, Priority: 1},
}

// Component root columns. The browser is flat here; services appear when the
// service type filter is on.
var componentColumns = []shared.Column{
	{Title: "ID", Width: 11, Min: 10, Priority: 0},
	{Title: "STATE", Width: 18, Min: 15, Priority: 0},
	{Title: "SEVERITY", Width: 8, Min: 5, Priority: 1},
	{Title: "PRODUCT", Width: 18, Min: 8, Priority: 1},
	{Title: "VERSION", Width: 9, Min: 5, Priority: 2},
	{Title: "TYPE", Width: 6, Min: 4, Priority: 3, DropBelow: 106},
	{Title: "ASSET", Width: 15, Min: 8, Priority: 2},
	{Title: "PLACE", Width: 20, Min: 8, Priority: 2},
	{Title: "SEEN", Width: 10, Min: 10, Priority: 2, DropBelow: 100},
	{Title: "SOURCES", Width: 16, Min: 7, Priority: 3, DropBelow: 120},
}

// inventoryState is the browser's own cursor, filter, expansion and group
// state. The table holds the cursor and the selection; the other fields
// survive a refresh and a switch to another space.
type inventoryState struct {
	table      *shared.Table
	filter     string
	search     string
	sortField  string
	sortAsc    bool
	groupField string
	typeFilter string
	expanded   map[string]bool
}

func newInventoryState() *inventoryState {
	return &inventoryState{
		table:     shared.NewTable(assetColumns),
		sortField: "host",
		sortAsc:   true,
		expanded:  map[string]bool{},
	}
}

// inventoryCounts is the coverage the header and coverage sheet carry.
type inventoryCounts struct {
	assets           int
	components       int
	services         int
	sightings        int
	withoutSightings int
	conflicts        int
	stale            int
	notSeen          int
}

func (a *App) inventoryCounts() inventoryCounts {
	var counts inventoryCounts
	counts.assets = len(a.data.Assets)
	counts.components = len(a.data.Components)
	counts.services = len(a.data.Services)
	counts.sightings = len(a.data.Observations)
	for _, c := range a.data.Components {
		if len(a.data.ObservationsFor(c.ID)) == 0 {
			counts.withoutSightings++
		}
		if len(c.Review.Conflicts) > 0 {
			counts.conflicts++
		}
		if c.Review.Stale {
			counts.stale++
		}
		if c.Review.NotSeen {
			counts.notSeen++
		}
	}
	return counts
}

// inventoryRow is one asset, component or service row before it is flattened
// into the shared table. The root decides which cell set is drawn.
type inventoryRow struct {
	kind      string // asset, component, service
	id        string
	title     string
	asset     *Asset
	component *Component
	service   *Service
	depth     int

	host      string
	typ       string
	site      string
	ips       string
	compounds string
	services  string
	coverage  string

	state    string
	severity string
	rank     int
	product  string
	version  string
	place    string
	seen     string
	sources  string

	conflict bool
	stale    bool
	notSeen  bool
	hasCVE   bool
	expanded bool
	search   string
	group    string
}

// buildInventory rebuilds the browser's rows from the current data, filter,
// type filter, group and expansion state.
func (a *App) buildInventory() {
	if a.inv == nil {
		return
	}
	valid := map[string]bool{}
	for _, x := range a.data.Assets {
		valid[x.ID] = true
	}
	for _, x := range a.data.Components {
		valid[x.ID] = true
	}
	for _, x := range a.data.Services {
		valid[x.ID] = true
	}
	a.inv.table.PruneSelection(valid)

	rows := a.inventoryRows()
	items := make([]shared.TableRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, a.inventoryTableRow(row))
	}
	a.inv.table.SetColumns(a.inventoryColumns())
	a.inv.table.SetRows(items)
	a.inv.table.SetSort(a.inventorySortColumn(a.inv.sortField), a.inv.sortAsc)
	a.inv.table.SetDim(a.loading)
}

func (a *App) inventoryColumns() []shared.Column {
	if a.invTab == ViewComponents {
		return componentColumns
	}
	return assetColumns
}

func (a *App) inventoryTableRow(row inventoryRow) shared.TableRow {
	var cells []string
	if a.invTab == ViewComponents {
		cells = []string{
			treeCell(row, ""),
			row.state, row.severity, row.product, row.version, row.typ,
			row.host, row.place, row.seen, row.sources,
		}
	} else {
		child := row.kind != "asset"
		second := row.host
		typeCell, siteCell, ipCell := row.typ, row.site, row.ips
		components, services, coverage := row.compounds, row.services, row.coverage
		if child {
			second = row.title
			typeCell, siteCell, ipCell = "", "", ""
			components, services, coverage = "", "", ""
		}
		cells = []string{
			treeCell(row, ""), second, typeCell, siteCell, ipCell,
			components, services, coverage,
		}
	}
	return shared.TableRow{
		ID: row.id, Cells: cells, Group: row.group, Depth: row.depth,
		Severity: row.severity, SeverityRank: row.rank, State: row.state, Data: rowRecord(row),
	}
}

// treeCell marks an expandable asset with a triangle. Child rows are indented
// by the table's Depth field.
func treeCell(row inventoryRow, prefix string) string {
	if row.kind != "asset" {
		return prefix + row.id
	}
	marker := "▸ "
	if row.expanded {
		marker = "▾ "
	}
	return marker + row.id
}

// rowRecord is the identity the cursor needs after the row is copied.
func rowRecord(row inventoryRow) any {
	switch {
	case row.component != nil:
		return row.component
	case row.service != nil:
		return row.service
	default:
		return row.asset
	}
}

func (a *App) inventoryRows() []inventoryRow {
	if a.invTab == ViewComponents {
		return a.componentRows()
	}
	return a.assetRows()
}

// assetRows builds asset roots and, for expanded assets, their component and
// service children. Filtering a child does not hide a matching root.
func (a *App) assetRows() []inventoryRow {
	type assetGroup struct {
		root     inventoryRow
		children []inventoryRow
	}
	var groups []assetGroup
	queryActive := a.inv.filter != "" || a.inv.search != "" || a.inv.typeFilter != ""
	for _, asset := range a.data.Assets {
		root := a.assetRow(asset)
		var children []inventoryRow
		for _, c := range a.data.ComponentsOn(asset.ID) {
			if !a.componentTypeVisible(c.Type) {
				continue
			}
			row := a.componentRow(c)
			if matchInventoryRow(row, a.inv.filter, a.inv.search) {
				children = append(children, row)
			}
		}
		if a.inv.typeFilter == "" || a.inv.typeFilter == "service" {
			for _, s := range a.data.ServicesOn(asset.ID) {
				row := a.serviceRow(s)
				if matchInventoryRow(row, a.inv.filter, a.inv.search) {
					children = append(children, row)
				}
			}
		}
		selfMatch := matchInventoryRow(root, a.inv.filter, a.inv.search)
		show := !queryActive || selfMatch || len(children) > 0
		if a.inv.typeFilter != "" && len(children) == 0 {
			show = false
		}
		if !show {
			continue
		}
		if selfMatch && queryActive {
			// The root itself matched; show every child of the right type.
			children = nil
			for _, c := range a.data.ComponentsOn(asset.ID) {
				if a.componentTypeVisible(c.Type) {
					children = append(children, a.componentRow(c))
				}
			}
			if a.inv.typeFilter == "" || a.inv.typeFilter == "service" {
				for _, s := range a.data.ServicesOn(asset.ID) {
					children = append(children, a.serviceRow(s))
				}
			}
		}
		if !a.inv.expanded[asset.ID] {
			children = nil
		}
		if a.inv.expanded[asset.ID] && a.inv.typeFilter == "service" {
			// service filter shows the asset's service children only.
			children = nil
			for _, s := range a.data.ServicesOn(asset.ID) {
				children = append(children, a.serviceRow(s))
			}
		}
		groups = append(groups, assetGroup{root: root, children: children})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return a.lessInventoryRow(groups[i].root, groups[j].root)
	})
	var out []inventoryRow
	for _, group := range groups {
		group.root.group = a.inventoryGroup(group.root)
		group.root.expanded = a.inv.expanded[group.root.id]
		out = append(out, group.root)
		sort.SliceStable(group.children, func(i, j int) bool {
			if group.children[i].kind != group.children[j].kind {
				return group.children[i].kind < group.children[j].kind
			}
			return group.children[i].id < group.children[j].id
		})
		for _, child := range group.children {
			child.depth = 1
			child.group = group.root.group
			out = append(out, child)
		}
	}
	return out
}

// componentRows builds the flat component root, or the flat service list when
// the service type filter is on.
func (a *App) componentRows() []inventoryRow {
	var out []inventoryRow
	if a.inv.typeFilter == "service" {
		for _, s := range a.data.Services {
			row := a.serviceRow(s)
			if matchInventoryRow(row, a.inv.filter, a.inv.search) {
				out = append(out, row)
			}
		}
	} else {
		for _, c := range a.data.Components {
			if !a.componentTypeVisible(c.Type) {
				continue
			}
			row := a.componentRow(c)
			if matchInventoryRow(row, a.inv.filter, a.inv.search) {
				out = append(out, row)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return a.lessInventoryRow(out[i], out[j]) })
	for i := range out {
		out[i].group = a.inventoryGroup(out[i])
	}
	return out
}

func (a *App) componentTypeVisible(componentType string) bool {
	// The service filter hides components; every other empty or named filter
	// keeps the components of that type.
	if a.inv.typeFilter == "" {
		return true
	}
	return a.inv.typeFilter != "service" && a.inv.typeFilter == componentType
}

func (a *App) assetRow(asset *Asset) inventoryRow {
	components := a.data.ComponentsOn(asset.ID)
	services := a.data.ServicesOn(asset.ID)
	verified, unverified, rejected := 0, 0, 0
	var sightings int
	var lastSeen string
	notSeen := 0
	for _, c := range components {
		switch c.State() {
		case "verified":
			verified++
		case "rejected":
			rejected++
		default:
			unverified++
		}
		observations := a.data.ObservationsFor(c.ID)
		sightings += len(observations)
		if len(observations) > 0 && observations[0].Seen > lastSeen {
			lastSeen = observations[0].Seen
		}
		if c.Review.NotSeen {
			notSeen++
		}
	}
	compound := "0"
	if len(components) > 0 {
		compound = fmt.Sprintf("%d · %dv %du %dr", len(components), verified, unverified, rejected)
	}
	coverage := "no sightings"
	if sightings == 1 {
		coverage = "1 sighting"
	} else if sightings > 1 {
		coverage = fmt.Sprintf("%d sightings", sightings)
	}
	if notSeen > 0 {
		coverage += fmt.Sprintf(" · %d not seen", notSeen)
	}
	var search []string
	search = append(search, asset.ID, asset.Title(), asset.Hostname, asset.Type, asset.Site,
		strings.Join(asset.IPs, " "), strings.Join(asset.MACs, " "))
	for _, c := range components {
		search = append(search, c.ID, c.Title(), c.Type)
	}
	for _, s := range services {
		search = append(search, s.ID, s.Title())
	}
	return inventoryRow{
		kind: "asset", id: asset.ID, title: asset.Title(), asset: asset,
		host: asset.Title(), typ: asset.Type, site: asset.Site,
		ips: strings.Join(asset.IPs, ", "), compounds: compound,
		services: fmt.Sprint(len(services)), coverage: coverage,
		seen: shortDate(lastSeen), search: strings.Join(search, " "),
	}
}

func (a *App) componentRow(c *Component) inventoryRow {
	severity, rank := a.data.WorstSeverity(c.ID)
	observations := a.data.ObservationsFor(c.ID)
	lastSeen := ""
	if len(observations) > 0 {
		lastSeen = observations[0].Seen
	}
	asset := a.data.Asset(c.AssetID)
	host := c.AssetID
	if asset != nil {
		host = asset.Title()
	}
	product := c.Identity.Product
	if product == "" {
		product = strings.TrimSpace(c.Identity.Manufacturer + " " + c.Identity.Model)
	}
	if product == "" {
		product = c.ID
	}
	state := c.State()
	if len(c.Review.Conflicts) > 0 {
		state += " !"
	}
	if len(observations) == 0 {
		state += " ∅"
	}
	if c.Review.Stale {
		state += " ~"
	}
	row := inventoryRow{
		kind: "component", id: c.ID, title: c.Title(), component: c,
		typ: c.Type, state: state, severity: severity, rank: rank,
		product: product, version: c.Identity.Version,
		host: host, place: a.data.ComponentPlace(c),
		seen: shortDate(lastSeen), sources: observationSources(observations),
		conflict: len(c.Review.Conflicts) > 0,
		stale:    c.Review.Stale,
		notSeen:  c.Review.NotSeen,
		hasCVE:   observationsHaveCVE(observations),
		coverage: coverageWord(len(observations)),
	}
	row.search = strings.Join([]string{
		c.ID, c.Title(), c.Type, state, severity, product, c.Identity.Version,
		host, row.place, row.seen, row.sources,
		observationSources(observations),
	}, " ")
	return row
}

func (a *App) serviceRow(s *Service) inventoryRow {
	asset := a.data.Asset(s.AssetID)
	host := s.AssetID
	if asset != nil {
		host = asset.Title()
	}
	var observed []*Observation
	for _, o := range a.data.Observations {
		if o.ServiceID == s.ID {
			observed = append(observed, o)
		}
	}
	product := strings.TrimSpace(s.Product)
	if product == "" {
		product = s.Name
	}
	if product == "" {
		product = s.ID
	}
	state := "—"
	if len(observed) == 0 {
		state += " ∅"
	}
	row := inventoryRow{
		kind: "service", id: s.ID, title: s.Title(), service: s,
		typ: "service", state: state, product: product, version: s.Version,
		host: host, place: fmt.Sprintf("%s/%d", s.Protocol, s.Port),
		seen: shortDate(latestSeen(observed)), sources: observationSources(observed),
		coverage: coverageWord(len(observed)),
	}
	row.search = strings.Join([]string{
		s.ID, s.Title(), s.Name, s.Product, s.Version, host, s.Protocol,
		fmt.Sprint(s.Port), row.seen, row.sources,
	}, " ")
	return row
}

func latestSeen(observations []*Observation) string {
	best := ""
	for _, o := range observations {
		if o.Seen > best {
			best = o.Seen
		}
	}
	return best
}

func coverageWord(n int) string {
	switch n {
	case 0:
		return "no sightings"
	case 1:
		return "1 sighting"
	default:
		return fmt.Sprintf("%d sightings", n)
	}
}

// matchInventoryRow applies the field filter and quick search. Tokens are
// case-insensitive and joined with AND; a bare word matches any column.
func matchInventoryRow(row inventoryRow, filter, search string) bool {
	if search != "" && !containsFold(row.search, search) {
		return false
	}
	for _, token := range strings.Fields(filter) {
		if !matchInventoryToken(row, token) {
			return false
		}
	}
	return true
}

func matchInventoryToken(row inventoryRow, token string) bool {
	key, value, hasValue := strings.Cut(token, ":")
	key = strings.ToLower(key)
	value = strings.ToLower(strings.TrimSpace(value))
	if !hasValue {
		return containsFold(row.search, token)
	}
	field := func(text string) bool { return containsFold(text, value) }
	switch key {
	case "type", "kind":
		switch value {
		case "asset", "assets":
			return row.kind == "asset"
		case "component", "components":
			return row.kind == "component"
		case "service", "services":
			return row.kind == "service" || (row.kind == "asset" && row.services != "0")
		}
		return field(row.typ)
	case "state":
		return field(row.state)
	case "site":
		return field(row.site)
	case "severity":
		return field(row.severity)
	case "source", "sources":
		return field(row.sources)
	case "asset", "host":
		return field(row.host)
	case "component", "id":
		return field(row.id)
	case "product", "software":
		return field(row.product)
	case "coverage":
		return field(row.coverage)
	case "seen":
		return compareDate(row.seen, value)
	case "has":
		switch value {
		case "conflict", "conflicts":
			return row.conflict
		case "cve":
			return row.hasCVE
		case "sighting", "sightings":
			return !strings.HasPrefix(row.coverage, "no ") && !strings.HasPrefix(row.coverage, "not ")
		}
	case "is":
		switch value {
		case "stale":
			return row.stale
		case "not-seen", "notseen":
			return row.notSeen
		case "unverified", "verified", "rejected":
			return row.state == value
		case "conflict":
			return row.conflict
		case "no-coverage", "without-sightings":
			return strings.HasPrefix(row.coverage, "no ")
		}
	}
	return containsFold(row.search, token)
}

func (a *App) lessInventoryRow(x, y inventoryRow) bool {
	gx, gy := a.inventoryGroupKey(x), a.inventoryGroupKey(y)
	if gx != gy {
		return gx < gy
	}
	cmp := func(aValue, bValue string) int {
		return strings.Compare(strings.ToLower(aValue), strings.ToLower(bValue))
	}
	var result int
	switch a.inv.sortField {
	case "id", "component":
		result = cmp(x.id, y.id)
	case "host":
		result = cmp(x.host, y.host)
	case "type":
		result = cmp(x.typ, y.typ)
	case "site":
		result = cmp(x.site, y.site)
	case "components":
		result = cmp(x.compounds, y.compounds)
	case "services":
		result = cmp(x.services, y.services)
	case "coverage":
		result = cmp(x.coverage, y.coverage)
	case "ips":
		result = cmp(x.ips, y.ips)
	case "state":
		result = cmp(x.state, y.state)
	case "severity":
		result = compareRank(x.rank, y.rank)
		if result == 0 {
			result = cmp(x.id, y.id)
		}
	case "product":
		result = cmp(x.product, y.product)
	case "version":
		result = cmp(x.version, y.version)
	case "asset":
		result = cmp(x.host, y.host)
	case "place":
		result = cmp(x.place, y.place)
	case "seen":
		result = strings.Compare(x.seen, y.seen)
	case "sources":
		result = cmp(x.sources, y.sources)
	default:
		result = cmp(x.id, y.id)
	}
	if result == 0 {
		return x.id < y.id
	}
	if a.inv.sortAsc {
		return result < 0
	}
	return result > 0
}

// inventoryGroup names the row's group for the current group field.
func (a *App) inventoryGroup(row inventoryRow) string {
	if a.inv.groupField == "" {
		return ""
	}
	value := ""
	label := a.inv.groupField
	switch a.inv.groupField {
	case "site":
		value = row.site
	case "type":
		value = row.typ
	case "state":
		switch row.kind {
		case "component":
			value = row.state
		case "service":
			value = "service"
		default:
			value = "asset"
		}
	case "severity":
		value = row.severity
	case "asset":
		value = row.host
	case "coverage":
		value = row.coverage
	}
	value = strings.TrimSpace(value)
	if value == "" {
		value = "unknown"
	}
	return label + " · " + value
}

// inventoryGroupKey orders groups before the row's sort key. Severity and
// state use their documented order instead of the alphabet.
func (a *App) inventoryGroupKey(row inventoryRow) string {
	if a.inv.groupField == "" {
		return ""
	}
	group := a.inventoryGroup(row)
	switch a.inv.groupField {
	case "severity":
		return fmt.Sprintf("0%02d %s", max(row.rank, 99), group)
	case "state":
		order := map[string]int{"unverified": 0, "verified": 1, "rejected": 2, "—": 3}
		value := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(row.state, " !"), " ∅"), " ~")
		return fmt.Sprintf("0%02d %s", order[value], group)
	}
	return group
}

func (a *App) inventorySortColumn(field string) int {
	if a.invTab == ViewComponents {
		fields := []string{"id", "state", "severity", "product", "version", "type", "asset", "place", "seen", "sources"}
		for i, name := range fields {
			if name == field {
				return i
			}
		}
		return 0
	}
	fields := []string{"id", "host", "type", "site", "ips", "components", "services", "coverage"}
	for i, name := range fields {
		if name == field {
			return i
		}
	}
	return 1
}

func (a *App) inventorySortFields() []string {
	if a.invTab == ViewComponents {
		return []string{"id", "state", "severity", "product", "version", "type", "asset", "place", "seen", "sources"}
	}
	return []string{"id", "host", "type", "site", "ips", "components", "services", "coverage"}
}

func (a *App) inventoryGroupFields() []string {
	if a.invTab == ViewComponents {
		return []string{"none", "state", "severity", "type", "site", "asset", "coverage"}
	}
	return []string{"none", "site", "type", "coverage", "asset"}
}

func (a *App) inventorySortFieldForColumn(column int) string {
	if a.invTab == ViewComponents {
		columns := []string{"id", "state", "severity", "product", "version", "type", "asset", "place", "seen", "sources"}
		if column >= 0 && column < len(columns) {
			return columns[column]
		}
	}
	columns := []string{"id", "host", "type", "site", "ips", "components", "services", "coverage"}
	if column >= 0 && column < len(columns) {
		return columns[column]
	}
	return "id"
}

// inventoryCursor is the selected row in the browser, if any.
func (a *App) inventoryCursor() (inventoryRow, bool) {
	if a.inv == nil {
		return inventoryRow{}, false
	}
	_, row, ok := a.inv.table.Selected()
	if !ok {
		return inventoryRow{}, false
	}
	switch value := row.Data.(type) {
	case *Asset:
		return a.assetRow(value), true
	case *Component:
		return a.componentRow(value), true
	case *Service:
		return a.serviceRow(value), true
	}
	return inventoryRow{}, false
}

// inventoryItem converts a row for the detail panel and notes.
func inventoryItemOf(row inventoryRow) shared.Item {
	return shared.Item{ID: row.id, Title: row.title, Data: rowRecord(row)}
}

// inventoryInspectorLines builds the on-demand inspector for an Inventory row.
func (a *App) inventoryInspectorLines(row inventoryRow) []string {
	switch {
	case row.component != nil:
		return a.reviewInspectorLines(row.component)
	case row.service != nil:
		return a.serviceInspectorLines(row.service)
	case row.asset != nil:
		return a.assetInspectorLines(row.asset)
	}
	return []string{a.theme.Faint("Select a row to inspect it.")}
}

// inspectorSectioner records section offsets for [ and ].
type inspectorSectioner struct {
	app  *App
	out  []string
	line int
}

func (a *App) newInspectorSectioner() *inspectorSectioner {
	a.inspectAt = nil
	return &inspectorSectioner{app: a}
}

func (s *inspectorSectioner) add(lines ...string) {
	for _, line := range lines {
		s.out = append(s.out, strings.Split(line, "\n")...)
	}
	s.line = len(s.out)
}

func (s *inspectorSectioner) section(name string) {
	s.app.inspectAt = append(s.app.inspectAt, len(s.out))
	s.add("", s.app.theme.Bold(name), s.app.theme.Faint(strings.Repeat("─", min(s.app.detailWidth(), term.CellWidth(name)+12))))
}

func (a *App) assetInspectorLines(asset *Asset) []string {
	b := a.newInspectorSectioner()
	b.add(a.heading(asset.Title()))
	b.add(a.field("ID", asset.ID), a.field("Type", asset.Type), a.field("Site", asset.Site))
	b.add(a.field("Hostname", asset.Hostname), a.field("Aliases", strings.Join(asset.Aliases, ", ")),
		a.field("IPs", strings.Join(asset.IPs, ", ")), a.field("MACs", strings.Join(asset.MACs, ", ")))
	if asset.Notes != "" {
		b.add(a.field("Notes", asset.Notes))
	}

	components := a.data.ComponentsOn(asset.ID)
	services := a.data.ServicesOn(asset.ID)
	verified, unverified, rejected, conflicts, stale, notSeen, sightings := 0, 0, 0, 0, 0, 0, 0
	lastSeen := ""
	for _, c := range components {
		switch c.State() {
		case "verified":
			verified++
		case "rejected":
			rejected++
		default:
			unverified++
		}
		if len(c.Review.Conflicts) > 0 {
			conflicts++
		}
		if c.Review.Stale {
			stale++
		}
		if c.Review.NotSeen {
			notSeen++
		}
		observations := a.data.ObservationsFor(c.ID)
		sightings += len(observations)
		if len(observations) > 0 && observations[0].Seen > lastSeen {
			lastSeen = observations[0].Seen
		}
	}
	b.section("Coverage")
	b.add(a.field("Components", fmt.Sprintf("%d · %d verified · %d unverified · %d rejected",
		len(components), verified, unverified, rejected)))
	b.add(a.field("Services", fmt.Sprint(len(services))))
	b.add(a.field("Sightings", coverageWord(sightings)), a.field("Last seen", shortDate(lastSeen)))
	if conflicts > 0 {
		b.add(a.field("Conflicts", fmt.Sprintf("%d %s have disagreeing sources", conflicts, plural(conflicts, "component"))))
	}
	if stale > 0 {
		b.add(a.field("Stale", fmt.Sprintf("%d assessments are stale", stale)))
	}
	if notSeen > 0 {
		b.add(a.field("Not seen", fmt.Sprintf("%d components were missed by a later complete scan", notSeen)))
	}
	if len(asset.Scope) > 0 {
		b.section(fmt.Sprintf("Scope (%d)", len(asset.Scope)))
		for _, entry := range asset.Scope {
			line := entry.Source
			if entry.ID != "" {
				line += " " + entry.ID
			}
			line += "  " + entry.Host
			if entry.Port != 0 {
				line += fmt.Sprintf("  %s/%d", entry.Protocol, entry.Port)
			}
			b.add(line)
		}
	}

	b.section(fmt.Sprintf("Components (%d)", len(components)))
	if len(components) == 0 {
		b.add(a.theme.Faint("No components are attached to this asset."))
	}
	for _, c := range components {
		line := fmt.Sprintf("%s  %s  %s", c.ID, c.Title(), a.theme.StateWord(c.State()))
		if severity, _ := a.data.WorstSeverity(c.ID); severity != "" {
			line += "  " + a.theme.SeverityWord(severity, SeverityRank(severity))
		}
		b.add(line)
	}

	b.section(fmt.Sprintf("Services (%d)", len(services)))
	if len(services) == 0 {
		b.add(a.theme.Faint("No services are attached to this asset."))
	}
	for _, s := range services {
		b.add(s.ID + "  " + s.Title())
	}
	return b.out
}

func (a *App) serviceInspectorLines(service *Service) []string {
	b := a.newInspectorSectioner()
	b.add(a.heading(service.Title()))
	b.add(a.field("ID", service.ID), a.field("Place", service.Title()))
	if asset := a.data.Asset(service.AssetID); asset != nil {
		b.add(a.field("Host", asset.ID+"  "+asset.Title()))
	}
	b.add(a.field("Product", service.Product), a.field("Version", service.Version), a.field("Notes", service.Notes))

	b.section("Components")
	found := 0
	for _, c := range a.data.Components {
		if c.ServiceID != service.ID {
			continue
		}
		found++
		b.add(fmt.Sprintf("%s  %s  %s", c.ID, c.Title(), a.theme.StateWord(c.State())))
	}
	if found == 0 {
		b.add(a.theme.Faint("No components are attached to this service."))
	}

	b.section("Sightings")
	found = 0
	for _, o := range a.data.Observations {
		if o.ServiceID != service.ID {
			continue
		}
		found++
		b.add(a.observationLines(o)...)
		b.add("")
	}
	if found == 0 {
		b.add(a.theme.Faint("No sightings are stored for this service."))
	}
	return b.out
}

// coverageLines is the c sheet: denominators and the last read.
func (a *App) coverageLines() []string {
	counts := a.inventoryCounts()
	out := []string{a.heading(term.CleanLine(a.file))}
	out = append(out, a.field("Read", "this session; ctrl-r reads the inventory again"))
	if a.loadErr != "" {
		out = append(out, a.theme.Error("The last read failed; counts are from the last good read."))
	}
	out = append(out,
		a.field("Assets", fmt.Sprint(counts.assets)),
		a.field("Components", fmt.Sprint(counts.components)),
		a.field("Services", fmt.Sprint(counts.services)),
		a.field("Sightings", fmt.Sprint(counts.sightings)),
		a.field("Without sightings", fmt.Sprint(counts.withoutSightings)),
		a.field("Conflicts", fmt.Sprint(counts.conflicts)),
		a.field("Stale assessments", fmt.Sprint(counts.stale)),
		a.field("Not seen", fmt.Sprint(counts.notSeen)),
	)
	if len(a.data.Scans) == 0 {
		out = append(out, a.theme.Faint("No scans are stored, so no absence is claimed."))
	} else {
		out = append(out, "", a.theme.Bold("Scans"))
		scans := append([]*Scan(nil), a.data.Scans...)
		sort.SliceStable(scans, func(i, j int) bool {
			if scans[i].Seen != scans[j].Seen {
				return scans[i].Seen > scans[j].Seen
			}
			return scans[i].ID > scans[j].ID
		})
		for _, scan := range scans {
			line := fmt.Sprintf("%s  %s  %s  depth %d", scan.ID, shortDate(scan.Seen), scan.Coverage, scan.Depth)
			if scan.Scanner != "" {
				line += "  " + scan.Scanner
			}
			out = append(out, "  "+line)
		}
	}
	out = append(out, "", a.theme.Faint("Filtering, sorting and count reading run no command."))
	return out
}

// inventoryFilterHelp is the field list in the filter form.
func inventoryFilterHelp() string {
	return "Fields: type: (os hardware software service asset component) state: site: severity: source: asset: product: coverage: seen:<date has:conflict has:cve is:stale is:not-seen is:no-coverage, plus bare words."
}

// cycleTypeFilter walks the type filter and rebuilds the rows.
func (a *App) cycleTypeFilter() {
	at := 0
	for i, name := range inventoryTypeFilters {
		if name == a.inv.typeFilter {
			at = i
			break
		}
	}
	a.inv.typeFilter = inventoryTypeFilters[(at+1)%len(inventoryTypeFilters)]
	a.buildInventory()
	if a.inv.typeFilter == "" {
		a.setNotice("type filter cleared", false)
	} else {
		a.setNotice("type: "+a.inv.typeFilter, false)
	}
}

// expandInventory expands an asset row, or otherwise unfolds the group.
func (a *App) expandInventory() {
	if row, ok := a.inventoryCursor(); ok && row.asset != nil {
		a.inv.expanded[row.asset.ID] = true
		a.buildInventory()
		return
	}
	if _, row, ok := a.inv.table.Selected(); ok {
		if a.inv.table.Unfold(row.Group) {
			a.buildInventory()
		}
	}
}

// collapseInventory collapses an asset row, or otherwise folds the group.
func (a *App) collapseInventory() {
	if row, ok := a.inventoryCursor(); ok && row.asset != nil {
		if a.inv.expanded[row.asset.ID] {
			a.inv.expanded[row.asset.ID] = false
			a.buildInventory()
			return
		}
	}
	if a.inv.table.ToggleFold() {
		a.buildInventory()
	}
}

// inventoryTableHeight is the data area used by page movement.
func (a *App) inventoryTableHeight() int {
	return max(a.inspectGeom(a.width, a.geometry().bodyH).tableH, 3)
}

// inventoryRootName is the browser's current root.
func (a *App) inventoryRootName() string {
	if a.invTab == ViewComponents {
		return "Components"
	}
	return "Assets"
}

// firstField is the ID at the start of a picker label such as
// "A-002  db01.example.test  (2 components, 1 service)".
func firstField(label string) string {
	fields := strings.Fields(label)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// mergeConfirmation names what moves and what stays before asset merge. The
// revisions are the same values passed as --if-rev, so the preview and the
// guard name one snapshot.
func (a *App) mergeConfirmation(source, target string) string {
	src, dst := a.data.Asset(source), a.data.Asset(target)
	lines := []string{"The target is kept; the source disappears."}
	if src != nil && dst != nil {
		lines = append(lines, "Source: "+src.ID+"  "+src.Title()+"  rev "+src.Rev)
		lines = append(lines, "Target: "+dst.ID+"  "+dst.Title()+"  rev "+dst.Rev)
		srcComponents := a.data.ComponentsOn(source)
		dstServices := len(a.data.ServicesOn(target))
		lines = append(lines, fmt.Sprintf("Moves: %d components, %d services, %d sightings; %d services already on the target merge by port.",
			len(srcComponents), len(a.data.ServicesOn(source)), a.assetSightings(source), dstServices))
		lines = append(lines, "The source hostname becomes an alias of the target.")
		if len(srcComponents) > 0 {
			lines = append(lines, "Components that move:")
			for i, c := range srcComponents {
				if i == 6 {
					lines = append(lines, fmt.Sprintf("  … and %d more", len(srcComponents)-6))
					break
				}
				lines = append(lines, "  "+c.ID+"  "+c.Title()+"  rev "+c.Rev)
			}
		}
	}
	lines = append(lines, "The whole change is one asset merge command. A changed source, target or component refuses the merge with exit 3 and writes nothing.")
	return strings.Join(lines, "\n")
}

// splitConfirmation names the components that move and those that stay. The
// new asset has no revision yet; the source and moved components are guarded.
func (a *App) splitConfirmation(source, hostname string, ids []string) string {
	moved := map[string]bool{}
	for _, id := range ids {
		moved[id] = true
	}
	lines := []string{fmt.Sprintf("Create %s and move these components from %s (rev %s):", hostname, source, a.recordRev(source))}
	for i, id := range ids {
		if i == 6 {
			lines = append(lines, fmt.Sprintf("  … and %d more", len(ids)-6))
			break
		}
		if c := a.data.Component(id); c != nil {
			lines = append(lines, "  "+c.ID+"  "+c.Title()+"  rev "+c.Rev)
		} else {
			lines = append(lines, "  "+id)
		}
	}
	var remain []string
	for _, c := range a.data.ComponentsOn(source) {
		if !moved[c.ID] {
			remain = append(remain, c.ID+"  "+c.Title())
		}
	}
	if len(remain) == 0 {
		lines = append(lines, "No components remain on "+source+".")
	} else {
		lines = append(lines, fmt.Sprintf("%d components remain on %s:", len(remain), source))
		for i, line := range remain {
			if i == 4 {
				lines = append(lines, fmt.Sprintf("  … and %d more", len(remain)-4))
				break
			}
			lines = append(lines, "  "+line)
		}
	}
	lines = append(lines, "Services that only serve the moved components follow them; shared services are copied.")
	lines = append(lines, "The new asset has no revision yet; the source and moved components are guarded. A changed one refuses the split with exit 3 and writes nothing.")
	return strings.Join(lines, "\n")
}

func (a *App) assetSightings(assetID string) int {
	n := 0
	for _, c := range a.data.ComponentsOn(assetID) {
		n += len(a.data.ObservationsFor(c.ID))
	}
	return n
}

// setInventoryRoot switches the browser root and drops sort or group fields
// that do not apply to it.
func (a *App) setInventoryRoot(v View) {
	a.invTab = v
	fields := a.inventorySortFields()
	found := false
	for _, field := range fields {
		if field == a.inv.sortField {
			found = true
			break
		}
	}
	if !found {
		if v == ViewComponents {
			a.inv.sortField = "id"
		} else {
			a.inv.sortField = "host"
		}
	}
	if a.inv.groupField != "" {
		found = false
		for _, field := range a.inventoryGroupFields() {
			if field == a.inv.groupField {
				found = true
				break
			}
		}
		if !found {
			a.inv.groupField = ""
		}
	}
	a.buildInventory()
}
