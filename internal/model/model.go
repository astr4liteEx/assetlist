// Package model is the stored model of one project inventory: six record
// kinds, the projection that turns observations into a current component
// identity, and the person's decisions that survive later sightings.
package model

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/astr4liteEx/chainkit/record"
)

// SchemaVersion is the version of every inventory record kind.
const SchemaVersion = 1

// The six stored kinds of one inventory.
const (
	KindAsset       = "inventory-asset"
	KindComponent   = "inventory-component"
	KindService     = "inventory-service"
	KindObservation = "inventory-observation"
	KindAssessment  = "inventory-assessment"
	KindScan        = "inventory-scan"
)

// Kind is one stored kind: its record name, command noun and ID prefix.
type Kind struct {
	Name, Noun, Prefix string
}

// Kinds are the stored kinds in file order.
var Kinds = []Kind{
	{KindAsset, "asset", "A"},
	{KindComponent, "component", "C"},
	{KindService, "service", "SVC"},
	{KindObservation, "observation", "O"},
	{KindAssessment, "assessment", "AS"},
	{KindScan, "scan", "SC"},
}

// KindNamed finds a stored kind by record kind or noun.
func KindNamed(name string) (Kind, bool) {
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.Name == name || k.Noun == name })
	if i < 0 {
		return Kind{}, false
	}
	return Kinds[i], true
}

// The component and asset types.
var (
	ComponentTypes = []string{"os", "hardware", "software"}
	AssetTypes     = []string{"server", "workstation", "network-device", "printer", "mobile", "embedded", "other"}
	Protocols      = []string{"tcp", "udp"}
	Coverages      = []string{"complete", "filtered"}
	ClaimStatuses  = []string{"unsupported", "missing-update", "vulnerable"}
	VerifyStates   = []string{"unverified", "verified", "rejected"}
	Answers        = []string{"yes", "no", "unknown", "unless-extended"}
	Actions        = []string{"replace", "upgrade", "update", "review", "none"}
)

// Record is any inventory record. Each kind uses the members its schema
// lists; members nobody here knows are kept in Extra so a newer tool's
// survive this one.
type Record struct {
	Kind          string `json:"kind"`
	SchemaVersion int    `json:"schema_version,omitzero"`
	ID            string `json:"id,omitzero"`

	// Asset.
	Hostname string       `json:"hostname,omitzero"`
	Aliases  []string     `json:"aliases,omitzero"`
	IPs      []string     `json:"ips,omitzero"`
	MACs     []string     `json:"macs,omitzero"`
	Site     string       `json:"site,omitzero"`
	Scope    []ScopeEntry `json:"scope,omitzero"`

	// Component, service and asset.
	Type      string `json:"type,omitzero"`
	AssetID   string `json:"asset_id,omitzero"`
	ServiceID string `json:"service_id,omitzero"`
	Path      string `json:"path,omitzero"`
	Port      int    `json:"port,omitzero"`
	Protocol  string `json:"protocol,omitzero"`
	Name      string `json:"name,omitzero"`
	Product   string `json:"product,omitzero"`
	Version   string `json:"version,omitzero"`
	Notes     string `json:"notes,omitzero"`

	// A person's decisions on a component.
	Overrides     map[string]any `json:"overrides,omitzero"`
	Verification  *Verification  `json:"verification,omitzero"`
	ApprovedModel string         `json:"approved_model,omitzero"`

	// An observation: where and when it came from, what it is about, and
	// the identity and claim the source reported.
	Source      *Source   `json:"source,omitzero"`
	Seen        string    `json:"seen,omitzero"`
	ComponentID string    `json:"component_id,omitzero"`
	Identity    *Identity `json:"identity,omitzero"`
	Claim       *Claim    `json:"claim,omitzero"`
	// Fingerprint identifies one imported sighting so that importing the
	// same scan again appends nothing twice.
	Fingerprint string `json:"fingerprint,omitzero"`

	// An assessment.
	SubjectID   string              `json:"subject_id,omitzero"`
	Assessed    *Identity           `json:"assessed,omitzero"`
	Asset       *AssetContext       `json:"asset,omitzero"`
	Evidence    *AssessmentEvidence `json:"evidence,omitzero"`
	Outdated    string              `json:"outdated,omitzero"`
	Unsupported string              `json:"unsupported,omitzero"`
	Action      string              `json:"action,omitzero"`
	Reasons     []string            `json:"reasons,omitzero"`
	Latest      string              `json:"latest,omitzero"`
	Support     *Support            `json:"support,omitzero"`
	Claims      []string            `json:"claims,omitzero"`
	Lifecycle   *Lifecycle          `json:"lifecycle,omitzero"`
	Vulnx       *Vulnx              `json:"vulnx,omitzero"`
	AssessedAt  string              `json:"assessed_at,omitzero"`
	ExpiresAt   string              `json:"expires_at,omitzero"`
	Stale       bool                `json:"stale,omitzero"`

	// A scan.
	File     string `json:"file,omitzero"`
	Scanner  string `json:"scanner,omitzero"`
	Started  string `json:"started,omitzero"`
	Ended    string `json:"ended,omitzero"`
	Hosts    int    `json:"hosts,omitzero"`
	Coverage string `json:"coverage,omitzero"`
	Depth    int    `json:"depth,omitzero"`

	// Rev is printed with a record and never stored.
	Rev string `json:"rev,omitzero"`

	Extra map[string]jsontext.Value `json:",embed"`
}

// RecordKind and RecordSchemaVersion make an inventory record usable with
// chainkit's record.Emit, which fills in a missing kind and version.
func (r Record) RecordKind() string       { return r.Kind }
func (r Record) RecordSchemaVersion() int { return SchemaVersion }

// Source says where a sighting came from.
type Source struct {
	Type   string `json:"type"`
	ScanID string `json:"scan_id,omitzero"`
}

// ScopeEntry is one report scope row that names an asset. Ranges have no asset
// to attach to, so they do not become entries.
type ScopeEntry struct {
	Source   string `json:"source"`
	ID       string `json:"id,omitzero"`
	Host     string `json:"host"`
	Port     int    `json:"port,omitzero"`
	Protocol string `json:"protocol,omitzero"`
}

// Identity is one exact component identity. A component's place is its
// asset and service, plus the path or port where it was found. Observations
// carry the claim part; the component carries the place.
type Identity struct {
	AssetID      string `json:"asset_id,omitzero"`
	ServiceID    string `json:"service_id,omitzero"`
	Manufacturer string `json:"manufacturer,omitzero"`
	Model        string `json:"model,omitzero"`
	Product      string `json:"product,omitzero"`
	Version      string `json:"version,omitzero"`
	Edition      string `json:"edition,omitzero"`
	Build        string `json:"build,omitzero"`
	CPE          string `json:"cpe,omitzero"`
	ProductID    string `json:"product_id,omitzero"`
	Release      string `json:"release,omitzero"`
	Backported   *bool  `json:"backported,omitzero"`
	Path         string `json:"path,omitzero"`
	Port         int    `json:"port,omitzero"`
	Protocol     string `json:"protocol,omitzero"`
}

// Verification is a person's decision about one exact identity.
type Verification struct {
	State    string    `json:"state"`
	At       string    `json:"at,omitzero"`
	Note     string    `json:"note,omitzero"`
	Identity *Identity `json:"identity,omitzero"`
}

// Claim is what a source said about the sighting beyond its identity.
type Claim struct {
	Status       string   `json:"status,omitzero"`
	CheckID      string   `json:"check_id,omitzero"`
	Title        string   `json:"title,omitzero"`
	Severity     string   `json:"severity,omitzero"`
	Product      string   `json:"product,omitzero"`
	CPE          string   `json:"cpe,omitzero"`
	Version      string   `json:"version,omitzero"`
	CVE          []string `json:"cve,omitzero"`
	CWE          []string `json:"cwe,omitzero"`
	CVSS         *CVSS    `json:"cvss,omitzero"`
	FixedVersion string   `json:"fixed_version,omitzero"`
	PluginIDs    []int64  `json:"plugin_ids,omitzero"`
	Evidence     string   `json:"evidence,omitzero"`
}

// CVSS is the score a source assigned.
type CVSS struct {
	Score  *float64 `json:"score,omitzero"`
	Vector string   `json:"vector,omitzero"`
}

// Support is a lifecycle phase and its last day.
type Support struct {
	Phase        string `json:"phase,omitzero"`
	Ends         string `json:"ends,omitzero"`
	Extended     string `json:"extended,omitzero"`
	ExtendedEnds string `json:"extended_ends,omitzero"`
}

// Lifecycle is what a knowledge source said, and when.
type Lifecycle struct {
	CheckedAt string                    `json:"checked_at"`
	Answer    map[string]jsontext.Value `json:"answer,omitzero"`
	Error     string                    `json:"error,omitzero"`
}

// Vulnx is what a vulnerability source said, and when.
type Vulnx struct {
	CheckedAt      string   `json:"checked_at"`
	CPE            string   `json:"cpe"`
	Status         string   `json:"status,omitzero"`
	Seen           string   `json:"seen,omitzero"`
	Total          int      `json:"total,omitzero"`
	Undetermined   int      `json:"undetermined,omitzero"`
	WorstSeverity  string   `json:"worst_severity,omitzero"`
	KnownExploited []string `json:"known_exploited,omitzero"`
	FixedVersion   string   `json:"fixed_version,omitzero"`
	Top            []CVE    `json:"top,omitzero"`
	Error          string   `json:"error,omitzero"`
}

// CVE is one vulnerability a source named.
type CVE struct {
	ID             string  `json:"id"`
	Name           string  `json:"name,omitzero"`
	Severity       string  `json:"severity,omitzero"`
	CVSS           float64 `json:"cvss,omitzero"`
	KnownExploited bool    `json:"known_exploited,omitzero"`
	PublicExploit  bool    `json:"public_exploit,omitzero"`
}

// AssetContext is the asset and service an assessment was made against. It
// is evidence, so it is kept even after the asset or service changes.
type AssetContext struct {
	ID        string   `json:"id"`
	ServiceID string   `json:"service_id,omitzero"`
	Hostname  string   `json:"hostname,omitzero"`
	Aliases   []string `json:"aliases,omitzero"`
	IPs       []string `json:"ips,omitzero"`
	MACs      []string `json:"macs,omitzero"`
	Site      string   `json:"site,omitzero"`
	Type      string   `json:"type,omitzero"`
}

// AssessmentEvidence is the scanner evidence an assessment used. The
// observations are shared observation records, kept verbatim so their
// component_id and observation_id extras preserve the inventory relation.
type AssessmentEvidence struct {
	Observations []record.Observation `json:"observations"`
}

var (
	idPattern      = regexp.MustCompile(`^[A-Z]{1,3}-[0-9]{3,}$`)
	scannerPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
)

// Decode reads one stored record and checks its form.
func Decode(raw []byte) (*Record, error) {
	var r Record
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("not a readable record: %w", err)
	}
	if r.SchemaVersion == 0 {
		r.SchemaVersion = SchemaVersion
	}
	return &r, r.Validate()
}

// Encode writes a record as one deterministic JSON line without its newline.
func Encode(r *Record) ([]byte, error) {
	return json.Marshal(r, json.Deterministic(true))
}

// Clone is a copy that shares nothing with the record. A new record may not
// have an ID yet, so the copy checks the form only when the caller validates.
func (r *Record) Clone() *Record {
	b, err := Encode(r)
	if err != nil {
		panic("model: a record does not encode: " + err.Error())
	}
	var c Record
	if err := json.Unmarshal(b, &c); err != nil {
		panic("model: an encoded record does not decode: " + err.Error())
	}
	if c.SchemaVersion == 0 {
		c.SchemaVersion = SchemaVersion
	}
	return &c
}

// Stored is the record without members only printed with it.
func (r *Record) Stored() *Record {
	c := r.Clone()
	c.Rev = ""
	return c
}

// Validate checks the members a kind requires and the values a person can
// set.
func (r *Record) Validate() error {
	kind, ok := KindNamed(r.Kind)
	if !ok || kind.Name != r.Kind {
		return fmt.Errorf("%q is not an inventory record kind", r.Kind)
	}
	if r.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%s schema version %d is not known to this version", r.Kind, r.SchemaVersion)
	}
	if r.Rev != "" {
		return fmt.Errorf("rev is printed, not stored")
	}
	if kind.Name != KindScan && kind.Name != KindAsset && kind.Name != KindComponent &&
		kind.Name != KindService && kind.Name != KindObservation && kind.Name != KindAssessment {
		return fmt.Errorf("%q is not a stored kind", r.Kind)
	}
	if r.ID == "" || !idPattern.MatchString(r.ID) {
		return fmt.Errorf("%q is not an ID", r.ID)
	}
	switch r.Kind {
	case KindAsset:
		if r.Hostname == "" && len(r.IPs) == 0 && len(r.MACs) == 0 {
			return fmt.Errorf("asset: needs a hostname, an IP address or a MAC address")
		}
		if r.Type != "" && !slices.Contains(AssetTypes, r.Type) {
			return fmt.Errorf("type: %q is not an asset type", r.Type)
		}
		for _, e := range r.Scope {
			if e.Source == "" || e.Host == "" {
				return fmt.Errorf("scope: an entry needs its source and host")
			}
			if e.Port != 0 && (e.Port < 1 || e.Port > 65535) {
				return fmt.Errorf("scope: port %d is not a port", e.Port)
			}
			if e.Protocol != "" && !slices.Contains(Protocols, e.Protocol) {
				return fmt.Errorf("scope: protocol %q is not tcp or udp", e.Protocol)
			}
		}
	case KindComponent:
		if !slices.Contains(ComponentTypes, r.Type) {
			return fmt.Errorf("type: %q is not a component type", r.Type)
		}
		if r.AssetID == "" {
			return fmt.Errorf("component: needs an asset_id")
		}
		if r.Verification == nil {
			return fmt.Errorf("component: needs verification")
		}
		if err := r.Verification.Validate(); err != nil {
			return fmt.Errorf("verification: %w", err)
		}
		for name, value := range r.Overrides {
			if !slices.Contains(IdentityMembers, name) {
				return fmt.Errorf("overrides: %q is not an identity member", name)
			}
			if _, err := identityValue(name, value); err != nil {
				return fmt.Errorf("overrides: %w", err)
			}
		}
		if r.Path != "" && r.ServiceID != "" {
			return fmt.Errorf("component: names both a path and a service")
		}
		if r.Port != 0 && (r.Port < 1 || r.Port > 65535) {
			return fmt.Errorf("port: %d is not a port", r.Port)
		}
		if r.Protocol != "" && !slices.Contains(Protocols, r.Protocol) {
			return fmt.Errorf("protocol: %q is not tcp or udp", r.Protocol)
		}
	case KindService:
		if r.AssetID == "" {
			return fmt.Errorf("service: needs an asset_id")
		}
		if r.Port < 1 || r.Port > 65535 {
			return fmt.Errorf("port: %d is not a port", r.Port)
		}
		if !slices.Contains(Protocols, r.Protocol) {
			return fmt.Errorf("protocol: %q is not tcp or udp", r.Protocol)
		}
	case KindObservation:
		if r.Source == nil || r.Source.Type == "" {
			return fmt.Errorf("observation: needs a source type")
		}
		if r.Seen == "" {
			return fmt.Errorf("observation: needs a seen date")
		}
		if r.Identity == nil && r.Claim == nil {
			return fmt.Errorf("observation: needs an identity or a claim")
		}
		if r.Claim != nil {
			if r.Claim.Status != "" && !slices.Contains(ClaimStatuses, r.Claim.Status) {
				return fmt.Errorf("claim: %q is not a status", r.Claim.Status)
			}
			if r.Claim.Severity != "" && !slices.Contains([]string{"critical", "high", "medium", "low", "info"}, r.Claim.Severity) {
				return fmt.Errorf("claim: %q is not a severity", r.Claim.Severity)
			}
		}
		if (r.AssetID == "" && r.ComponentID == "") && (r.ServiceID == "") {
			return fmt.Errorf("observation: needs an asset, component or service")
		}
	case KindAssessment:
		if r.SubjectID == "" || r.Assessed == nil {
			return fmt.Errorf("assessment: needs a subject_id and what was assessed")
		}
		if r.Outdated != "" && !slices.Contains(Answers[:3], r.Outdated) {
			return fmt.Errorf("outdated: %q is not an answer", r.Outdated)
		}
		if r.Unsupported != "" && !slices.Contains(Answers, r.Unsupported) {
			return fmt.Errorf("unsupported: %q is not an answer", r.Unsupported)
		}
		if r.Action != "" && !slices.Contains(Actions, r.Action) {
			return fmt.Errorf("action: %q is not an action", r.Action)
		}
		if r.Asset != nil {
			if r.Asset.ID == "" || !idPattern.MatchString(r.Asset.ID) {
				return fmt.Errorf("assessment asset: %q is not an asset ID", r.Asset.ID)
			}
			if r.Asset.ServiceID != "" && !idPattern.MatchString(r.Asset.ServiceID) {
				return fmt.Errorf("assessment asset: %q is not a service ID", r.Asset.ServiceID)
			}
		}
		if r.Evidence != nil {
			for i, o := range r.Evidence.Observations {
				if o.Kind != record.KindObservation {
					return fmt.Errorf("assessment evidence %d: kind %q is not an observation", i+1, o.Kind)
				}
				if o.Target.Host == "" && o.Target.IP == "" {
					return fmt.Errorf("assessment evidence %d: observation has no target host or IP", i+1)
				}
			}
		}
	case KindScan:
		if r.Seen == "" {
			return fmt.Errorf("scan: needs a seen date")
		}
		if !slices.Contains(Coverages, r.Coverage) {
			return fmt.Errorf("coverage: %q is not complete or filtered", r.Coverage)
		}
		if r.Depth < 0 {
			return fmt.Errorf("depth: cannot be negative")
		}
		if r.Scanner != "" && !scannerPattern.MatchString(r.Scanner) {
			return fmt.Errorf("scanner: %q is not a scanner name", r.Scanner)
		}
	}
	return nil
}

// Validate checks one verification state.
func (v *Verification) Validate() error {
	if !slices.Contains(VerifyStates, v.State) {
		return fmt.Errorf("%q is not unverified, verified or rejected", v.State)
	}
	if v.State == "unverified" {
		if v.Identity != nil || v.At != "" {
			return fmt.Errorf("an unverified component has no decided identity and date")
		}
		return nil
	}
	if v.At == "" {
		return fmt.Errorf("a decided state needs its date")
	}
	if v.Identity == nil {
		return fmt.Errorf("a decided state needs its identity")
	}
	return v.Identity.Validate()
}

// Validate checks that an identity names something.
func (i *Identity) Validate() error {
	if i.Manufacturer == "" && i.Model == "" && i.Product == "" && i.Version == "" &&
		i.Edition == "" && i.Build == "" && i.CPE == "" && i.ProductID == "" &&
		i.Release == "" && i.Backported == nil && i.Path == "" && i.Port == 0 && i.Protocol == "" {
		return fmt.Errorf("is empty")
	}
	if i.Port != 0 && (i.Port < 1 || i.Port > 65535) {
		return fmt.Errorf("port: %d is not a port", i.Port)
	}
	if i.Protocol != "" && !slices.Contains(Protocols, i.Protocol) {
		return fmt.Errorf("protocol: %q is not tcp or udp", i.Protocol)
	}
	return nil
}

// IdentityMembers are the computed members an override may correct. Place
// members are included; the asset relationship itself is not.
var IdentityMembers = []string{
	"manufacturer", "model", "product", "version", "edition", "build", "cpe",
	"product_id", "release", "backported", "path", "port", "protocol",
}

// GetMember returns one identity member, or nil when it is not set.
func (i *Identity) GetMember(name string) any {
	switch name {
	case "manufacturer":
		return stringOrNil(i.Manufacturer)
	case "model":
		return stringOrNil(i.Model)
	case "product":
		return stringOrNil(i.Product)
	case "version":
		return stringOrNil(i.Version)
	case "edition":
		return stringOrNil(i.Edition)
	case "build":
		return stringOrNil(i.Build)
	case "cpe":
		return stringOrNil(i.CPE)
	case "product_id":
		return stringOrNil(i.ProductID)
	case "release":
		return stringOrNil(i.Release)
	case "backported":
		if i.Backported == nil {
			return nil
		}
		return *i.Backported
	case "path":
		return stringOrNil(i.Path)
	case "port":
		if i.Port == 0 {
			return nil
		}
		return i.Port
	case "protocol":
		return stringOrNil(i.Protocol)
	}
	return nil
}

// SetMember gives one identity member a typed value; nil clears it.
func (i *Identity) SetMember(name string, value any) error {
	switch name {
	case "manufacturer":
		i.Manufacturer = textValue(value)
	case "model":
		i.Model = textValue(value)
	case "product":
		i.Product = textValue(value)
	case "version":
		i.Version = textValue(value)
	case "edition":
		i.Edition = textValue(value)
	case "build":
		i.Build = textValue(value)
	case "cpe":
		i.CPE = textValue(value)
	case "product_id":
		i.ProductID = textValue(value)
	case "release":
		i.Release = textValue(value)
	case "backported":
		if value == nil {
			i.Backported = nil
		} else {
			b, ok := value.(bool)
			if !ok {
				return fmt.Errorf("backported takes yes or no")
			}
			i.Backported = &b
		}
	case "path":
		i.Path = textValue(value)
	case "port":
		if value == nil {
			i.Port = 0
			return nil
		}
		n, err := intValue(value)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("port takes a number from 1 to 65535")
		}
		i.Port = n
	case "protocol":
		s := textValue(value)
		if s != "" && !slices.Contains(Protocols, s) {
			return fmt.Errorf("protocol takes tcp or udp")
		}
		i.Protocol = s
	default:
		return fmt.Errorf("%q is not an identity member", name)
	}
	return nil
}

// identityValue checks an override's JSON-decoded value and returns it in
// the type Identity.SetMember expects.
func identityValue(name string, value any) (any, error) {
	switch name {
	case "backported":
		if _, ok := value.(bool); !ok {
			return nil, fmt.Errorf("backported takes yes or no")
		}
	case "port":
		n, err := intValue(value)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("port takes a number from 1 to 65535")
		}
		return n, nil
	case "protocol":
		s, ok := value.(string)
		if !ok || !slices.Contains(Protocols, s) {
			return nil, fmt.Errorf("protocol takes tcp or udp")
		}
	default:
		if _, ok := value.(string); !ok {
			return nil, fmt.Errorf("%s takes text", name)
		}
	}
	return value, nil
}

// Same reports whether two identities are exactly the same.
func (i Identity) Same(j Identity) bool {
	return i.AssetID == j.AssetID && i.ServiceID == j.ServiceID &&
		i.Manufacturer == j.Manufacturer && i.Model == j.Model && i.Product == j.Product &&
		i.Version == j.Version && i.Edition == j.Edition && i.Build == j.Build &&
		i.CPE == j.CPE && i.ProductID == j.ProductID && i.Release == j.Release &&
		sameBool(i.Backported, j.Backported) && i.Path == j.Path && i.Port == j.Port &&
		i.Protocol == j.Protocol
}

func sameBool(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func stringOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func textValue(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func intValue(value any) (int, error) {
	switch n := value.(type) {
	case int:
		return n, nil
	case int64:
		return int(n), nil
	case float64:
		if n != float64(int(n)) {
			return 0, fmt.Errorf("not a whole number")
		}
		return int(n), nil
	case string:
		return strconv.Atoi(n)
	}
	return 0, fmt.Errorf("not a number")
}

// Title is a short name for a record.
func (r *Record) Title() string {
	name := r.Product
	switch r.Kind {
	case KindAsset:
		name = r.Hostname
		if name == "" && len(r.IPs) > 0 {
			name = r.IPs[0]
		}
	case KindService:
		name = fmt.Sprintf("%s/%d", r.Protocol, r.Port)
	case KindComponent:
		if name == "" {
			var manufacturer, model string
			if r.Overrides != nil {
				manufacturer, _ = r.Overrides["manufacturer"].(string)
				model, _ = r.Overrides["model"].(string)
			}
			name = strings.TrimSpace(manufacturer + " " + model)
		}
	}
	return strings.TrimSpace(name + " " + r.Version)
}

// IDs hands out IDs: the kind's letters and the number after the highest in
// use, so a removed ID is not reused while a later one is in use.
type IDs map[string]int

// Use marks an ID as in use.
func (ids IDs) Use(id string) {
	if prefix, number, ok := strings.Cut(id, "-"); ok {
		if n, err := strconv.Atoi(number); err == nil {
			ids[prefix] = max(ids[prefix], n)
		}
	}
}

// Next returns a new ID for a kind.
func (ids IDs) Next(kind string) string {
	k, _ := KindNamed(kind)
	ids[k.Prefix]++
	return fmt.Sprintf("%s-%03d", k.Prefix, ids[k.Prefix])
}
