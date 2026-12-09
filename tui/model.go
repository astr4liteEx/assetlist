// Package tui is the inventory's terminal interface. It reads records through
// the inventory command and changes the file only by running that command.
package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// SchemaVersion is the inventory record schema these views understand.
const SchemaVersion = 1

// Identity is the computed identity of a component, as `component get` prints
// it. The place members are part of it.
type Identity struct {
	AssetID      string `json:"asset_id,omitempty"`
	ServiceID    string `json:"service_id,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Product      string `json:"product,omitempty"`
	Version      string `json:"version,omitempty"`
	Edition      string `json:"edition,omitempty"`
	Build        string `json:"build,omitempty"`
	CPE          string `json:"cpe,omitempty"`
	ProductID    string `json:"product_id,omitempty"`
	Release      string `json:"release,omitempty"`
	Backported   *bool  `json:"backported,omitempty"`
	Path         string `json:"path,omitempty"`
	Port         int    `json:"port,omitempty"`
	Protocol     string `json:"protocol,omitempty"`
}

// Verification is the person's decision about one exact identity.
type Verification struct {
	State    string    `json:"state"`
	At       string    `json:"at,omitempty"`
	Note     string    `json:"note,omitempty"`
	Identity *Identity `json:"identity,omitempty"`
}

// Conflict is one identity member two sources disagreed about.
type Conflict struct {
	Member    string     `json:"member"`
	Sightings []Sighting `json:"sightings"`
}

// Sighting is one observation's vote for an identity member.
type Sighting struct {
	ObservationID string `json:"observation_id"`
	Seen          string `json:"seen"`
	Source        string `json:"source"`
	Value         any    `json:"value"`
}

// Assessment is what a checker last said about the component, when it still
// applies.
type Assessment struct {
	ID          string   `json:"id"`
	Outdated    string   `json:"outdated,omitempty"`
	Unsupported string   `json:"unsupported,omitempty"`
	Action      string   `json:"action,omitempty"`
	Reasons     []string `json:"reasons,omitempty"`
	Latest      string   `json:"latest,omitempty"`
	Claims      []string `json:"claims,omitempty"`
	AssessedAt  string   `json:"assessed_at,omitempty"`
	ExpiresAt   string   `json:"expires_at,omitempty"`
	Stale       bool     `json:"stale,omitempty"`
}

// Review is the derived to-do state the command printed.
type Review struct {
	Todo       bool        `json:"todo"`
	Reasons    []string    `json:"reasons,omitempty"`
	Conflicts  []Conflict  `json:"conflicts,omitempty"`
	NotSeen    bool        `json:"not_seen,omitempty"`
	Assessment *Assessment `json:"assessment,omitempty"`
}

// Component is one `component get` record, including what the command derived
// about it. Rev is the exact record revision the command read.
type Component struct {
	Kind          string         `json:"kind"`
	SchemaVersion int            `json:"schema_version,omitempty"`
	ID            string         `json:"id"`
	Type          string         `json:"type"`
	AssetID       string         `json:"asset_id,omitempty"`
	ServiceID     string         `json:"service_id,omitempty"`
	Path          string         `json:"path,omitempty"`
	Port          int            `json:"port,omitempty"`
	Protocol      string         `json:"protocol,omitempty"`
	Notes         string         `json:"notes,omitempty"`
	Overrides     map[string]any `json:"overrides,omitempty"`
	Verification  *Verification  `json:"verification,omitempty"`
	ApprovedModel string         `json:"approved_model,omitempty"`
	Rev           string         `json:"rev,omitempty"`
	Identity      Identity       `json:"identity"`
	Review        Review         `json:"review"`
}

// State is the component's recorded decision, or unverified before the first.
func (c *Component) State() string {
	if c.Verification == nil || c.Verification.State == "" {
		return "unverified"
	}
	return c.Verification.State
}

// Title names a component in a list.
func (c *Component) Title() string {
	name := strings.TrimSpace(c.Identity.Product)
	if name == "" {
		name = strings.TrimSpace(c.Identity.Manufacturer + " " + c.Identity.Model)
	}
	if name == "" && c.Identity.CPE != "" {
		name = c.Identity.CPE
	}
	if name == "" {
		name = c.ID
	}
	if c.Identity.Version != "" {
		name += " " + c.Identity.Version
	}
	return name
}

// Asset is one `asset get` record.
type Asset struct {
	Kind          string   `json:"kind"`
	SchemaVersion int      `json:"schema_version,omitempty"`
	ID            string   `json:"id"`
	Hostname      string   `json:"hostname,omitempty"`
	Aliases       []string `json:"aliases,omitempty"`
	IPs           []string `json:"ips,omitempty"`
	MACs          []string `json:"macs,omitempty"`
	Site          string   `json:"site,omitempty"`
	Type          string   `json:"type,omitempty"`
	Notes         string   `json:"notes,omitempty"`
	Rev           string   `json:"rev,omitempty"`
}

// Title names an asset in a list.
func (a *Asset) Title() string {
	if a.Hostname != "" {
		return a.Hostname
	}
	if len(a.IPs) > 0 {
		return a.IPs[0]
	}
	if len(a.MACs) > 0 {
		return a.MACs[0]
	}
	return a.ID
}

// Service is one `list --kind inventory-service` record.
type Service struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	AssetID  string `json:"asset_id,omitempty"`
	Port     int    `json:"port,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Name     string `json:"name,omitempty"`
	Product  string `json:"product,omitempty"`
	Version  string `json:"version,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

// Title names a service in a list.
func (s *Service) Title() string {
	name := strings.TrimSpace(s.Product)
	if name == "" {
		name = s.Name
	}
	if name == "" {
		return fmt.Sprintf("%s/%d", s.Protocol, s.Port)
	}
	return fmt.Sprintf("%s/%d %s", s.Protocol, s.Port, name)
}

// Source says where a sighting came from.
type Source struct {
	Type   string `json:"type"`
	ScanID string `json:"scan_id,omitempty"`
}

// Claim is what a source said about a sighting beyond its identity.
type Claim struct {
	Status       string   `json:"status,omitempty"`
	CheckID      string   `json:"check_id,omitempty"`
	Title        string   `json:"title,omitempty"`
	Severity     string   `json:"severity,omitempty"`
	CVE          []string `json:"cve,omitempty"`
	FixedVersion string   `json:"fixed_version,omitempty"`
	Evidence     string   `json:"evidence,omitempty"`
}

// Observation is one `list --kind inventory-observation` record.
type Observation struct {
	Kind        string    `json:"kind"`
	ID          string    `json:"id"`
	Source      *Source   `json:"source,omitempty"`
	Seen        string    `json:"seen,omitempty"`
	AssetID     string    `json:"asset_id,omitempty"`
	ServiceID   string    `json:"service_id,omitempty"`
	ComponentID string    `json:"component_id,omitempty"`
	Identity    *Identity `json:"identity,omitempty"`
	Claim       *Claim    `json:"claim,omitempty"`
}

// Severity rank, in the terminal's documented order.
var severities = []string{"critical", "high", "medium", "low", "info"}

// SeverityRank returns a severity's position, or -1 when it is not one.
func SeverityRank(level string) int {
	for i, s := range severities {
		if strings.EqualFold(level, s) {
			return i
		}
	}
	return -1
}

// Data is what the views show. It is rebuilt from the command's output on
// every refresh, never edited in place.
type Data struct {
	Components   []*Component
	Assets       []*Asset
	Services     []*Service
	Observations []*Observation

	assetByID       map[string]*Asset
	serviceByID     map[string]*Service
	observationsFor map[string][]*Observation
	componentsOn    map[string][]*Component
}

// Index rebuilds the lookup maps after a load.
func (d *Data) Index() {
	d.assetByID = map[string]*Asset{}
	d.serviceByID = map[string]*Service{}
	d.observationsFor = map[string][]*Observation{}
	d.componentsOn = map[string][]*Component{}
	for _, a := range d.Assets {
		d.assetByID[a.ID] = a
	}
	for _, s := range d.Services {
		d.serviceByID[s.ID] = s
	}
	for _, o := range d.Observations {
		d.observationsFor[o.ComponentID] = append(d.observationsFor[o.ComponentID], o)
	}
	for _, c := range d.Components {
		d.componentsOn[c.AssetID] = append(d.componentsOn[c.AssetID], c)
	}
	for id := range d.observationsFor {
		sort.SliceStable(d.observationsFor[id], func(i, j int) bool {
			a, b := d.observationsFor[id][i], d.observationsFor[id][j]
			if a.Seen != b.Seen {
				return a.Seen > b.Seen
			}
			return a.ID > b.ID
		})
	}
	for id := range d.componentsOn {
		sort.SliceStable(d.componentsOn[id], func(i, j int) bool {
			return d.componentsOn[id][i].ID < d.componentsOn[id][j].ID
		})
	}
}

// Asset finds an asset by ID.
func (d *Data) Asset(id string) *Asset { return d.assetByID[id] }

// Service finds a service by ID.
func (d *Data) Service(id string) *Service { return d.serviceByID[id] }

// Component finds a component by ID.
func (d *Data) Component(id string) *Component {
	for _, c := range d.Components {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// ObservationsFor returns a component's sightings, newest first.
func (d *Data) ObservationsFor(id string) []*Observation {
	return d.observationsFor[id]
}

// ComponentsOn returns an asset's components by ID.
func (d *Data) ComponentsOn(id string) []*Component {
	return d.componentsOn[id]
}

// WorstSeverity is the most serious claim any sighting of a component made.
func (d *Data) WorstSeverity(id string) (string, int) {
	best, rank := "", -1
	for _, o := range d.observationsFor[id] {
		if o.Claim == nil || o.Claim.Severity == "" {
			continue
		}
		r := SeverityRank(o.Claim.Severity)
		if r < 0 {
			continue
		}
		if rank < 0 || r < rank {
			best, rank = strings.ToLower(o.Claim.Severity), r
		}
	}
	return best, rank
}

// ComponentPlace describes where a component was found.
func (d *Data) ComponentPlace(c *Component) string {
	var parts []string
	if a := d.Asset(c.AssetID); a != nil {
		parts = append(parts, a.Title())
	}
	if s := d.Service(c.ServiceID); s != nil {
		parts = append(parts, s.Title())
	}
	if c.Path != "" {
		parts = append(parts, c.Path)
	}
	if c.Place() != "" {
		parts = append(parts, c.Place())
	}
	return strings.Join(parts, " · ")
}

// Place is the component record's own port and protocol place, if any.
func (c *Component) Place() string {
	switch {
	case c.Port != 0 && c.Protocol != "":
		return fmt.Sprintf("%s/%d", c.Protocol, c.Port)
	case c.Port != 0:
		return fmt.Sprintf("port %d", c.Port)
	case c.Protocol != "":
		return c.Protocol
	}
	return ""
}

// IdentityField is one identity member in documentation order, for a detail.
type IdentityField struct {
	Name  string
	Value string
}

// Fields returns the non-empty identity members.
func (i Identity) Fields() []IdentityField {
	text := func(name, value string) IdentityField { return IdentityField{name, value} }
	var out []IdentityField
	for _, f := range []IdentityField{
		text("manufacturer", i.Manufacturer),
		text("model", i.Model),
		text("product", i.Product),
		text("version", i.Version),
		text("edition", i.Edition),
		text("build", i.Build),
		text("cpe", i.CPE),
		text("product_id", i.ProductID),
		text("release", i.Release),
	} {
		if f.Value != "" {
			out = append(out, f)
		}
	}
	if i.Backported != nil {
		v := "no"
		if *i.Backported {
			v = "yes"
		}
		out = append(out, text("backported", v))
	}
	if i.Path != "" {
		out = append(out, text("path", i.Path))
	}
	if i.Port != 0 {
		out = append(out, text("port", fmt.Sprint(i.Port)))
	}
	if i.Protocol != "" {
		out = append(out, text("protocol", i.Protocol))
	}
	return out
}

// Filter matches a row's searchable text, case-insensitively. An empty filter
// matches everything.
func Filter(query string, parts ...string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, part := range parts {
		if strings.Contains(strings.ToLower(part), q) {
			return true
		}
	}
	return false
}

// SortedIDs returns the selected IDs in list order, dropping ones no longer
// present.
func SortedIDs(selected map[string]bool, order []string) []string {
	var out []string
	for _, id := range order {
		if selected[id] && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
