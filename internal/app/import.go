// import.go is `assetlist import`: it turns chainkit's shared host, component,
// service and observation records, report's scope rows, and assetcheck's
// assessments and resolutions into one project inventory. It reads all of its
// input before writing, appends sightings and never changes a person's
// decision except an explicit resolution answer.
package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	ckrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/assetlist/internal/model"
	"github.com/astr4liteEx/assetlist/internal/store"
)

// importOptions are the flags that describe the one scan this invocation
// imports. A scope-only import has no scan and needs none of the date flags.
type importOptions struct {
	files    []string
	scan     string
	scanner  string
	seen     string
	coverage string
	depth    int
	site     string
}

// importRecord is one parsed input line. Exactly one of the pointers is set.
type importRecord struct {
	path       string
	line       int
	host       *ckrecord.Host
	part       *ckrecord.Component
	service    *ckrecord.Service
	obs        *ckrecord.Observation
	scope      *scopeRow
	assessment *assessmentRow
	resolution *resolutionRow
}

// assessmentRow is one assetcheck assessment. The verifier maps it onto the
// inventory's own assessment kind; only the members the mapping needs are
// typed, so a newer checker's extra members are ignored.
type assessmentRow struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version"`
	SubjectID     string                    `json:"subject_id"`
	Subject       *ckrecord.Component       `json:"subject"`
	Asset         *model.AssetContext       `json:"asset,omitzero"`
	Evidence      *model.AssessmentEvidence `json:"evidence,omitzero"`
	Support       *model.Support            `json:"support,omitzero"`
	Vulnx         *model.Vulnx              `json:"vulnx,omitzero"`
	Outdated      string                    `json:"outdated"`
	Unsupported   string                    `json:"unsupported"`
	Action        string                    `json:"action"`
	Latest        string                    `json:"latest,omitzero"`
	Reasons       []string                  `json:"reasons"`
	AssessedAt    string                    `json:"assessed_at"`
}

// resolutionRow is one assetcheck resolve decision. The subject_id names the
// inventory component; the decisions are applied to that component without
// inventing a scan, host or sighting. A subject component is accepted when a
// producer includes it, but the ID is the relation.
type resolutionRow struct {
	Kind          string              `json:"kind"`
	SchemaVersion int                 `json:"schema_version"`
	SubjectID     string              `json:"subject_id"`
	Subject       *ckrecord.Component `json:"subject,omitzero"`
	ProductID     string              `json:"product_id,omitzero"`
	Release       string              `json:"release,omitzero"`
	ApprovedModel string              `json:"approved_model,omitzero"`
}

// scopeRow is report's scope record. Only the members import needs are typed;
// scope.csv's other columns and unknown members are ignored.
type scopeRow struct {
	Kind          string                    `json:"kind"`
	SchemaVersion int                       `json:"schema_version,omitzero"`
	ID            string                    `json:"id"`
	Host          string                    `json:"host"`
	Port          int                       `json:"port,omitzero"`
	Protocol      string                    `json:"protocol,omitzero"`
	Rev           string                    `json:"rev,omitzero"`
	Extra         map[string]jsontext.Value `json:",embed"`
}

// readImport is everything the input said. Problems already reached the
// output as they were found; errors stop the import before anything is saved.
type readImport struct {
	records []importRecord
	errors  int
}

func (r *readImport) problem(cmd *cobra.Command, path string, line int, rule, format string, a ...any) {
	r.errors++
	_ = emitProblem(cmd, path, line, rule, format, a...)
}

// importCommand merges shared scanner records and report scope rows into the
// inventory. A scan import creates one scan; the flags describe it.
func importCommand() *cobra.Command {
	cmd := command("import [<file>...]", "Import shared scanner records and report scope rows",
		"scanparse assets scan.nessus | assetlist import --scan scan.nessus", ckrecord.RoleSink)
	cmd.Flags().String("scan", "", "The scan's file or name; defaults to the input file")
	cmd.Flags().String("scanner", "", "The scanner's name when the records leave it out")
	cmd.Flags().String("seen", "", "The date the scan saw things (YYYY-MM-DD); overrides the records' observed_at")
	cmd.Flags().String("coverage", "complete", "What the scan covered: complete or filtered")
	cmd.Flags().Int("depth", 1, "The scan's depth; a later scan must be at least this deep to prove absence")
	cmd.Flags().String("site", "", "The site new assets are at, and the only site they may match")
	cmd.Annotations[cli.InputAnnotation] = "records"
	cmd.RunE = runImport
	return cmd
}

func runImport(cmd *cobra.Command, args []string) error {
	opts := importOptions{
		files: args, scan: flag(cmd, "scan"), scanner: flag(cmd, "scanner"),
		seen: flag(cmd, "seen"), coverage: flag(cmd, "coverage"),
		depth: intFlag(cmd, "depth"), site: flag(cmd, "site"),
	}
	if err := checkImportOptions(cmd, opts); err != nil {
		return err
	}
	s, err := open(cmd)
	if err != nil {
		return err
	}
	read, err := readImportInputs(cmd, opts.files)
	if err != nil {
		return err
	}
	if read.errors > 0 {
		fmt.Fprintln(cmd.ErrOrStderr(), "assetlist: nothing was imported")
		return cli.Exit(cli.ExitProblems, nil)
	}
	if len(read.records) == 0 {
		return report(cmd, s.Path, 0, "input", "there are no host, component, service, observation, scope, assessment or resolution records to import")
	}
	plan, err := newImportPlan(cmd, s, opts, read.records)
	if err != nil {
		return err
	}
	if plan.errors > 0 {
		fmt.Fprintln(cmd.ErrOrStderr(), "assetlist: nothing was imported")
		return cli.Exit(cli.ExitProblems, nil)
	}
	if err := s.Save(); err != nil {
		rule := "write"
		if errors.Is(err, store.ErrChanged) {
			rule = "rev"
		}
		return reportUnavailable(cmd, s.Path, 0, rule, "%v", err)
	}
	return plan.print(cmd)
}

func checkImportOptions(cmd *cobra.Command, opts importOptions) error {
	if !slices.Contains(model.Coverages, opts.coverage) {
		return cli.Usagef("--coverage is complete or filtered, not %q", opts.coverage)
	}
	if opts.depth < 0 {
		return cli.Usagef("--depth cannot be negative")
	}
	if opts.seen != "" {
		if _, ok := parseDate(opts.seen); !ok {
			return cli.Usagef("--seen is a date, YYYY-MM-DD, not %q", opts.seen)
		}
	}
	if opts.scanner != "" && !scannerName(opts.scanner) {
		return cli.Usagef("--scanner is lower-case letters, digits, dots, dashes or underscores, not %q", opts.scanner)
	}
	return nil
}

func scannerName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'
		if !ok || i == 0 && (r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// readImportInputs reads every file before anything is planned. The stdin is
// read when no file is named, or when one is "-".
func readImportInputs(cmd *cobra.Command, files []string) (*readImport, error) {
	out := &readImport{}
	if len(files) == 0 {
		if cli.IsTerminal(cmd.InOrStdin()) {
			return nil, cli.Usagef("no input: name files of records, or pipe them in")
		}
		files = []string{"-"}
	}
	stdinUsed := false
	for _, path := range files {
		var r io.Reader
		if path == "-" {
			if stdinUsed {
				return nil, cli.Usagef("stdin is read once")
			}
			stdinUsed = true
			r = cmd.InOrStdin()
			path = "-"
		} else {
			f, err := os.Open(path)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					out.problem(cmd, path, 0, "readable", "there is no such file")
				} else {
					out.problem(cmd, path, 0, "readable", "%v", err)
				}
				continue
			}
			defer f.Close()
			r = f
		}
		if err := readImportStream(cmd, path, r, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readImportStream(cmd *cobra.Command, path string, r io.Reader, out *readImport) error {
	for rec, err := range ckrecord.Records(r) {
		if err != nil {
			var lineErr *ckrecord.LineError
			if errors.As(err, &lineErr) {
				out.problem(cmd, path, lineErr.Line, "input", "%v", lineErr.Err)
				continue
			}
			return cli.Exit(cli.ExitProblems, fmt.Errorf("read %s: %w", path, err))
		}
		line := rec.Line
		switch rec.Kind {
		case ckrecord.KindProblem:
			// An upstream problem is passed on byte for byte. Its level
			// decides whether this import may write.
			var p ckrecord.Problem
			if err := json.Unmarshal(rec.Raw, &p); err != nil {
				out.problem(cmd, path, line, "input", "problem record is not readable: %v", err)
				continue
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n", rec.Raw); err != nil {
				return cli.Exit(cli.ExitProblems, err)
			}
			if p.Level != ckrecord.Warning {
				out.errors++
			}
		case ckrecord.KindHost:
			var v ckrecord.Host
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "host is not readable: %v", err)
				continue
			}
			if msg := checkHost(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, host: &v})
		case ckrecord.KindService:
			var v ckrecord.Service
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "service is not readable: %v", err)
				continue
			}
			if msg := checkService(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, service: &v})
		case ckrecord.KindComponent:
			var v ckrecord.Component
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "component is not readable: %v", err)
				continue
			}
			if msg := checkComponent(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, part: &v})
		case ckrecord.KindObservation:
			var v ckrecord.Observation
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "observation is not readable: %v", err)
				continue
			}
			if msg := checkObservation(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, obs: &v})
		case "scope":
			var v scopeRow
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "scope row is not readable: %v", err)
				continue
			}
			if msg := checkScope(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, scope: &v})
		case "assetcycle-assessment":
			var v assessmentRow
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "assessment is not readable: %v", err)
				continue
			}
			if msg := checkAssessment(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, assessment: &v})
		case "assetcheck-resolution":
			var v resolutionRow
			if err := json.Unmarshal(rec.Raw, &v); err != nil {
				out.problem(cmd, path, line, "input", "resolution is not readable: %v", err)
				continue
			}
			if msg := checkResolution(&v); msg != "" {
				out.problem(cmd, path, line, "records", "%s", msg)
				continue
			}
			out.records = append(out.records, importRecord{path: path, line: line, resolution: &v})
		default:
			out.problem(cmd, path, line, "records", "%q is not a record this command imports; it reads host, component, service, observation, scope, assetcycle-assessment and assetcheck-resolution", rec.Kind)
		}
	}
	return nil
}

// checkVersion enforces the shared rule: an absent schema_version is 1, and a
// version this importer does not know is refused rather than decoded as the
// old shape with its new members silently dropped.
func checkVersion(kind string, version, known int) string {
	if version == 0 {
		version = 1
	}
	if version != known {
		return fmt.Sprintf("%s schema version %d is not known to this version", kind, version)
	}
	return ""
}

func checkSharedVersion(kind string, version int) string {
	return checkVersion(kind, version, 1)
}

func checkHost(h *ckrecord.Host) string {
	if msg := checkSharedVersion(ckrecord.KindHost, h.SchemaVersion); msg != "" {
		return msg
	}
	if h.Hostname == "" && len(h.IPs) == 0 && len(h.MACs) == 0 {
		return "host has no hostname, IP address or MAC address"
	}
	if h.Hostname != "" && len(h.Hostname) > 253 {
		return "hostname is longer than 253 characters"
	}
	for _, values := range [][]string{h.Aliases, h.IPs, h.MACs} {
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return "host has an empty alias, IP address or MAC address"
			}
		}
	}
	if h.Type != "" && !slices.Contains(model.AssetTypes, string(h.Type)) {
		return fmt.Sprintf("host type %q is not an asset type", h.Type)
	}
	if h.Scanner != "" && !scannerName(h.Scanner) {
		return fmt.Sprintf("scanner %q is not a scanner name", h.Scanner)
	}
	return ""
}

func checkComponent(c *ckrecord.Component) string {
	if msg := checkSharedVersion(ckrecord.KindComponent, c.SchemaVersion); msg != "" {
		return msg
	}
	if !slices.Contains([]string{"os", "hardware", "software"}, string(c.Type)) {
		return fmt.Sprintf("component type %q is not os, hardware or software", c.Type)
	}
	if c.Hostname == "" && c.IP == "" {
		return "component has no hostname or IP address"
	}
	if c.Hostname == "" && strings.TrimSpace(c.IP) == "" {
		return "component has an empty IP address"
	}
	if c.Product == "" && c.Manufacturer == "" && c.Model == "" && c.CPE == "" && c.ProductID == "" {
		return "component has no product, manufacturer, model, CPE or product ID"
	}
	if c.Port != 0 && (c.Port < 1 || c.Port > 65535) {
		return fmt.Sprintf("port %d is not a port", c.Port)
	}
	if c.Protocol != "" && c.Protocol != ckrecord.ProtocolTCP && c.Protocol != ckrecord.ProtocolUDP {
		return fmt.Sprintf("protocol %q is not tcp or udp", c.Protocol)
	}
	if c.Scanner != "" && !scannerName(c.Scanner) {
		return fmt.Sprintf("scanner %q is not a scanner name", c.Scanner)
	}
	return ""
}

func checkService(s *ckrecord.Service) string {
	if msg := checkSharedVersion(ckrecord.KindService, s.SchemaVersion); msg != "" {
		return msg
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Sprintf("port %d is not a port", s.Port)
	}
	if s.Protocol != ckrecord.ProtocolTCP && s.Protocol != ckrecord.ProtocolUDP {
		return fmt.Sprintf("protocol %q is not tcp or udp", s.Protocol)
	}
	if s.Hostname == "" && s.IP == "" {
		return "service has no hostname or IP address"
	}
	if s.Hostname == "" && strings.TrimSpace(s.IP) == "" {
		return "service has an empty IP address"
	}
	if s.Scanner != "" && !scannerName(s.Scanner) {
		return fmt.Sprintf("scanner %q is not a scanner name", s.Scanner)
	}
	return ""
}

func checkObservation(o *ckrecord.Observation) string {
	if msg := checkSharedVersion(ckrecord.KindObservation, o.SchemaVersion); msg != "" {
		return msg
	}
	if o.Scanner != "" && !scannerName(o.Scanner) {
		return fmt.Sprintf("scanner %q is not a scanner name", o.Scanner)
	}
	if o.CheckID == "" {
		return "observation has no check_id"
	}
	if o.Title == "" {
		return "observation has no title"
	}
	if o.Target.Host == "" {
		return "observation target has no host"
	}
	if o.Target.Port != 0 && (o.Target.Port < 1 || o.Target.Port > 65535) {
		return fmt.Sprintf("target port %d is not a port", o.Target.Port)
	}
	if o.Target.Protocol != "" && o.Target.Protocol != ckrecord.ProtocolTCP && o.Target.Protocol != ckrecord.ProtocolUDP {
		return fmt.Sprintf("target protocol %q is not tcp or udp", o.Target.Protocol)
	}
	if o.Severity != "" && !slices.Contains([]ckrecord.Severity{
		ckrecord.SeverityCritical, ckrecord.SeverityHigh, ckrecord.SeverityMedium,
		ckrecord.SeverityLow, ckrecord.SeverityInfo,
	}, o.Severity) {
		return fmt.Sprintf("severity %q is not critical, high, medium, low or info", o.Severity)
	}
	return ""
}

func checkScope(s *scopeRow) string {
	if msg := checkVersion("scope", s.SchemaVersion, 3); msg != "" {
		return msg
	}
	if s.Host == "" {
		return "scope row has no host"
	}
	if s.Port != 0 && (s.Port < 1 || s.Port > 65535) {
		return fmt.Sprintf("scope port %d is not a port", s.Port)
	}
	if s.Protocol != "" && s.Protocol != "tcp" && s.Protocol != "udp" {
		return fmt.Sprintf("scope protocol %q is not tcp or udp", s.Protocol)
	}
	return ""
}

// checkAssessment checks the assetcheck kind before its identity is mapped
// onto the inventory's assessment kind. An assessment must name the
// assetlist component it judged; a shared component without that ID cannot
// be attached.
func checkAssessment(a *assessmentRow) string {
	if a.Kind != "assetcycle-assessment" {
		return fmt.Sprintf("kind %q is not assetcycle-assessment", a.Kind)
	}
	switch a.SchemaVersion {
	case 1:
		// Version 1 is the verdict-only legacy contract. It has no
		// inventory context, observations or source evidence to map.
	case 2:
		if a.Asset == nil {
			return "assessment schema version 2 has no asset context"
		}
		if a.Evidence == nil || a.Evidence.Observations == nil {
			return "assessment schema version 2 has no evidence observations array"
		}
	default:
		return fmt.Sprintf("schema version %d is not known to this version", a.SchemaVersion)
	}
	if a.SubjectID == "" {
		return "assessment has no subject_id naming the assetlist component it judged"
	}
	if a.Subject == nil {
		return "assessment has no subject component"
	}
	if a.Outdated == "" || a.Unsupported == "" || a.Action == "" || len(a.Reasons) == 0 || a.AssessedAt == "" {
		return "assessment needs outdated, unsupported, action, at least one reason and assessed_at"
	}
	if _, ok := parseWhen(a.AssessedAt); !ok {
		return fmt.Sprintf("%q is not a date or RFC 3339 time", a.AssessedAt)
	}
	if a.Support != nil {
		if a.Support.Phase == "" && a.Support.Ends == "" &&
			a.Support.Extended == "" && a.Support.ExtendedEnds == "" {
			return "assessment support has no evidence"
		}
		for _, date := range []string{a.Support.Ends, a.Support.ExtendedEnds} {
			if date == "" {
				continue
			}
			if _, ok := parseWhen(date); !ok {
				return fmt.Sprintf("assessment support date %q is not a date", date)
			}
		}
	}
	if a.Vulnx != nil {
		if a.Vulnx.CPE == "" {
			return "assessment vulnx summary has no cpe"
		}
		if a.Vulnx.CheckedAt == "" {
			return "assessment vulnx summary has no checked_at"
		}
		if _, ok := parseWhen(a.Vulnx.CheckedAt); !ok {
			return fmt.Sprintf("assessment vulnx checked_at %q is not a date or RFC 3339 time", a.Vulnx.CheckedAt)
		}
		if a.Vulnx.Total < 0 || a.Vulnx.Undetermined < 0 {
			return "assessment vulnx summary has a negative count"
		}
	}
	return ""
}

// checkResolution checks one resolve decision before it is applied. The
// subject_id is the link to an existing component; a resolution never
// creates an asset or a scan.
func checkResolution(r *resolutionRow) string {
	if r.Kind != "assetcheck-resolution" {
		return fmt.Sprintf("kind %q is not assetcheck-resolution", r.Kind)
	}
	if r.SchemaVersion != 1 {
		return fmt.Sprintf("schema version %d is not known to this version", r.SchemaVersion)
	}
	if r.SubjectID == "" {
		return "resolution has no subject_id naming the assetlist component it resolved"
	}
	if r.ProductID == "" && r.Release == "" && r.ApprovedModel == "" {
		return "resolution has no product_id, release or approved_model to save"
	}
	return ""
}

// plan is one import after all input was read: the scan it belongs to, the
// assets and parts it creates or fills, and the sightings it appends.
type plan struct {
	cmd     *cobra.Command
	s       *store.Store
	opts    importOptions
	scan    *model.Record
	started string
	ended   string
	scanner string
	keys    map[string]*model.Record
	changed map[string]bool
	fingers map[string]bool
	hosted  map[string]bool
	errors  int
}

func newImportPlan(cmd *cobra.Command, s *store.Store, opts importOptions, records []importRecord) (*plan, error) {
	p := &plan{
		cmd: cmd, s: s, opts: opts, scanner: opts.scanner,
		keys:    map[string]*model.Record{},
		changed: map[string]bool{}, fingers: map[string]bool{}, hosted: map[string]bool{},
	}
	// One invocation is one scan: a stream that names two scanners is two
	// scans, and merging them would hide which source said what.
	names := map[string]bool{}
	for _, r := range records {
		for _, name := range recordScanners(r) {
			names[name] = true
		}
	}
	if len(names) > 1 {
		p.fail(records[0].path, records[0].line, "records", "input names scanners %s; import one scanner at a time", strings.Join(sortedKeys(names), ", "))
		return p, nil
	}
	if p.scanner != "" {
		for name := range names {
			if name != p.scanner {
				p.fail(records[0].path, records[0].line, "records", "input names scanner %q but --scanner says %q", name, p.scanner)
				return p, nil
			}
		}
	}
	if p.scanner == "" {
		for name := range names {
			p.scanner = name
		}
	}
	hasScanRecords := slices.ContainsFunc(records, func(r importRecord) bool { return r.host != nil || r.part != nil || r.service != nil || r.obs != nil })
	if hasScanRecords && p.scanner == "" {
		p.fail(records[0].path, records[0].line, "records", "the records name no scanner; name it with --scanner")
		return p, nil
	}
	// A scan's date orders its sightings; the import date is never used.
	if hasScanRecords {
		when, started, ended, msg, at := scanTimes(records, opts.seen)
		if msg != "" {
			p.fail(at.path, at.line, "records", "%s", msg)
			return p, nil
		}
		p.opts.seen = when
		scanFile := opts.scan
		if scanFile == "" {
			if len(opts.files) > 0 {
				scanFile = opts.files[0]
			} else {
				scanFile = "-"
			}
		}
		p.started, p.ended = started, ended
		p.scan = p.scanRecord(scanFile, started, ended)
		if p.scan == nil {
			return p, nil
		}
	}
	// Hosts seed names first; scope rows then fill in agreed coverage; parts
	// and claims can link to either.
	for _, r := range records {
		if r.host == nil {
			continue
		}
		asset := p.assetFor(hostFields{
			hostname: r.host.Hostname, aliases: r.host.Aliases, ips: r.host.IPs,
			macs: r.host.MACs, typ: string(r.host.Type),
		}, r.path, r.line)
		if asset == nil {
			return p, nil
		}
		p.remember(asset)
		p.hosted[asset.ID] = true
	}
	for _, r := range records {
		if r.scope != nil {
			p.importScope(r)
			if p.errors > 0 {
				return p, nil
			}
		}
	}
	for _, r := range records {
		if r.service != nil {
			asset := p.assetFor(hostFields{hostname: r.service.Hostname, ips: addrList(r.service.IP)}, r.path, r.line)
			if asset == nil {
				return p, nil
			}
			service := p.ensureService(asset.ID, int(r.service.Port), string(r.service.Protocol),
				r.service.Name, r.service.Product, r.service.Version)
			if service == nil {
				return p, nil
			}
		}
	}
	for _, r := range records {
		if r.part == nil {
			continue
		}
		// The sighting identity does not depend on the component it is
		// attached to, so a repeat import does not create an orphan part
		// when its old one has moved.
		if p.seen(p.fingerprint("component", r.part)) {
			continue
		}
		asset := p.assetFor(hostFields{hostname: r.part.Hostname, ips: addrList(r.part.IP)}, r.path, r.line)
		if asset == nil {
			return p, nil
		}
		part, ok := p.componentFor(asset, r.part, r.path, r.line)
		if !ok {
			return p, nil
		}
		if _, ok := p.componentObservation(part, r.part); !ok {
			return p, nil
		}
	}
	for _, r := range records {
		if r.obs != nil {
			p.importObservation(r.obs, r.path, r.line)
			if p.errors > 0 {
				return p, nil
			}
		}
	}
	for _, r := range records {
		if r.assessment != nil {
			p.importAssessment(r.assessment, r.path, r.line)
			if p.errors > 0 {
				return p, nil
			}
		}
	}
	for _, r := range records {
		if r.resolution != nil {
			p.importResolution(r.resolution, r.path, r.line)
			if p.errors > 0 {
				return p, nil
			}
		}
	}
	if p.scan != nil {
		next := p.scan.Clone()
		changed := false
		// A scan first imported from results carries only its date. A later
		// assets import for the same scan may fill in the host counts and the
		// start and end times it knows; a complete value is never replaced.
		if len(next.Started) <= len("2006-01-02") && len(p.started) > len("2006-01-02") {
			next.Started, changed = p.started, true
		}
		if len(next.Ended) <= len("2006-01-02") && len(p.ended) > len("2006-01-02") {
			next.Ended, changed = p.ended, true
		}
		if next.Hosts == 0 && len(p.hosted) > 0 {
			next.Hosts, changed = len(p.hosted), true
		}
		if changed {
			if err := p.s.Put(next); err != nil {
				p.fail(p.scan.File, 0, "write", "%v", err)
				return p, nil
			}
			p.scan = next
		}
	}
	return p, nil
}

func (p *plan) fail(path string, line int, rule, format string, a ...any) {
	p.errors++
	_ = emitProblem(p.cmd, path, line, rule, format, a...)
}

func (p *plan) warn(path string, line int, rule, format string, a ...any) {
	_ = emitProblemAt(p.cmd, path, line, rule, ckrecord.Warning, format, a...)
}

func recordScanners(r importRecord) []string {
	var out []string
	for _, s := range []string{
		scannerOfHost(r.host), scannerOfPart(r.part), scannerOfService(r.service), scannerOfObs(r.obs),
	} {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func scannerOfHost(h *ckrecord.Host) string {
	if h == nil {
		return ""
	}
	return h.Scanner
}
func scannerOfPart(c *ckrecord.Component) string {
	if c == nil {
		return ""
	}
	return c.Scanner
}
func scannerOfService(s *ckrecord.Service) string {
	if s == nil {
		return ""
	}
	return s.Scanner
}
func scannerOfObs(o *ckrecord.Observation) string {
	if o == nil {
		return ""
	}
	return o.Scanner
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// scanTimes derives the scan's date, start and end from the records, or from
// --seen when they carry no observed_at.
func scanTimes(records []importRecord, forced string) (seen, started, ended, msg string, at importRecord) {
	var times []time.Time
	at = records[0]
	for _, r := range records {
		value, path, line := observedAt(r)
		if value == "" {
			continue
		}
		t, ok := parseWhen(value)
		if !ok {
			return "", "", "", fmt.Sprintf("%q is not a date or RFC 3339 time", value), importRecord{path: path, line: line}
		}
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	if forced != "" {
		seen = forced
	} else if len(times) > 0 {
		seen = times[0].UTC().Format("2006-01-02")
	} else {
		return "", "", "", "the records have no observed_at; give the scan's date with --seen", at
	}
	if len(times) > 0 {
		started = times[0].UTC().Format(time.RFC3339)
		ended = times[len(times)-1].UTC().Format(time.RFC3339)
	} else {
		started, ended = seen, seen
	}
	return seen, started, ended, "", at
}

func observedAt(r importRecord) (value, path string, line int) {
	switch {
	case r.host != nil:
		return r.host.ObservedAt, r.path, r.line
	case r.part != nil:
		return r.part.ObservedAt, r.path, r.line
	case r.service != nil:
		return r.service.ObservedAt, r.path, r.line
	case r.obs != nil:
		return r.obs.ObservedAt, r.path, r.line
	}
	return "", r.path, r.line
}

// parseWhen reads an RFC 3339 time or a bare date, in UTC.
func parseWhen(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), true
	}
	return parseDate(s)
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// scanRecord finds the scan this input belongs to, or adds a new one. The
// identity is the scanner, file, date, coverage and depth. The start and end
// times are evidence, not identity: `scanparse assets` and `scanparse results` for
// one scan arrive in separate invocations and must join the same scan record.
// Re-importing the same scan appends nothing. A second scan of the same file
// on the same day is named differently with --scan.
func (p *plan) scanRecord(file, started, ended string) *model.Record {
	for _, r := range p.s.Records() {
		if r.Kind == model.KindScan && r.Scanner == p.scanner && r.File == file &&
			r.Seen == p.opts.seen && r.Coverage == p.opts.coverage && r.Depth == p.opts.depth {
			return r
		}
	}
	r := &model.Record{
		Kind: model.KindScan, SchemaVersion: model.SchemaVersion,
		File: file, Scanner: p.scanner, Started: started, Ended: ended,
		Seen: p.opts.seen, Coverage: p.opts.coverage, Depth: p.opts.depth,
	}
	if err := p.s.Add(r); err != nil {
		p.fail(file, 0, "write", "%v", err)
		return nil
	}
	p.changed[r.ID] = true
	return r
}

// hostFields is what a host record or a scope row says about an asset.
type hostFields struct {
	hostname string
	aliases  []string
	ips      []string
	macs     []string
	typ      string
}

func addrList(ip string) []string {
	if ip == "" {
		return nil
	}
	return []string{ip}
}

// assetFor finds the asset a host is, or makes one. An address that matches
// with a conflicting MAC or full name is a different machine: the address may
// have been reused, so the old asset is left alone.
func (p *plan) assetFor(h hostFields, path string, line int) *model.Record {
	if id := p.lookupAsset(h); id != "" {
		if a := p.s.Get(model.KindAsset, id); a != nil {
			return p.mergeAsset(a, h, path, line)
		}
	}
	best, bestScore := (*model.Record)(nil), 0
	for _, a := range p.s.Records() {
		if a.Kind != model.KindAsset {
			continue
		}
		score, ok := assetMatch(a, h, p.opts.site)
		if !ok {
			continue
		}
		if score > bestScore || best == nil {
			best, bestScore = a, score
		}
	}
	if best != nil {
		return p.mergeAsset(best, h, path, line)
	}
	a := &model.Record{
		Kind: model.KindAsset, SchemaVersion: model.SchemaVersion,
		Hostname: h.hostname, Aliases: slices.Clone(h.aliases),
		IPs: slices.Clone(h.ips), MACs: slices.Clone(h.macs), Type: h.typ,
		Site: p.opts.site,
	}
	a.ID = p.s.IDs().Next(model.KindAsset)
	if err := a.Validate(); err != nil {
		p.fail(path, line, "records", "asset: %v", err)
		return nil
	}
	if err := p.s.Add(a); err != nil {
		p.fail(path, line, "write", "%v", err)
		return nil
	}
	p.remember(a)
	p.changed[a.ID] = true
	return a
}

func (p *plan) mergeAsset(a *model.Record, h hostFields, path string, line int) *model.Record {
	incoming := &model.Record{
		Kind: model.KindAsset, Hostname: h.hostname, Aliases: h.aliases,
		IPs: h.ips, MACs: h.macs, Type: h.typ,
	}
	next := a.Clone()
	mergeAssetFields(next, incoming)
	if next.Site == "" {
		next.Site = p.opts.site
	}
	if !sameRecord(a, next) {
		if err := p.s.Put(next); err != nil {
			p.fail(path, line, "write", "%v", err)
			return nil
		}
		p.remember(next)
		p.changed[next.ID] = true
		return next
	}
	p.remember(a)
	return a
}

// assetMatch scores an existing asset against one host's evidence. A
// conflicting MAC blocks every match; a reused IP with a different full name
// also does. The returned score is MAC (4), IP (3) or name (2).
func assetMatch(a *model.Record, h hostFields, site string) (int, bool) {
	if site != "" && a.Site != "" && !strings.EqualFold(a.Site, site) {
		return 0, false
	}
	macMatch := shares(a.MACs, h.macs)
	if len(a.MACs) > 0 && len(h.macs) > 0 && !macMatch {
		return 0, false
	}
	nameMatch := sharesName(a, h)
	ipMatch := shares(a.IPs, h.ips)
	switch {
	case macMatch:
		return 4, true
	case ipMatch:
		if assetHasName(a) && hostHasName(h) && !nameMatch {
			return 0, false
		}
		return 3, true
	case nameMatch:
		return 2, true
	}
	return 0, false
}

func (p *plan) lookupAsset(h hostFields) string {
	for _, key := range append(assetKeys(h), h.macs...) {
		if a := p.keys[assetKey(key)]; a != nil {
			return a.ID
		}
	}
	return ""
}

func assetKeys(h hostFields) []string {
	keys := append([]string{h.hostname}, h.aliases...)
	keys = append(keys, h.ips...)
	return keys
}

func assetKey(key string) string { return strings.ToLower(strings.TrimSpace(key)) }

func (p *plan) remember(a *model.Record) {
	p.keys[assetKey(a.ID)] = a
	for _, key := range append(append([]string{a.Hostname}, a.Aliases...), a.IPs...) {
		if key != "" {
			p.keys[assetKey(key)] = a
		}
	}
	for _, key := range a.MACs {
		if key != "" {
			p.keys[assetKey(key)] = a
		}
	}
}

func assetHasName(a *model.Record) bool {
	return a.Hostname != "" || len(a.Aliases) > 0
}

func hostHasName(h hostFields) bool {
	return h.hostname != "" || len(h.aliases) > 0
}

func shares(a, b []string) bool {
	return slices.ContainsFunc(b, func(v string) bool {
		return slices.ContainsFunc(a, func(w string) bool { return strings.EqualFold(w, v) })
	})
}

func sharesName(a *model.Record, h hostFields) bool {
	have := append([]string{a.Hostname}, a.Aliases...)
	want := append([]string{h.hostname}, h.aliases...)
	return slices.ContainsFunc(want, func(b string) bool {
		return slices.ContainsFunc(have, func(x string) bool { return nameMatches(x, b) })
	})
}

// nameMatches reports whether two names are one: equal, or one is the other
// with a domain after it.
func nameMatches(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSuffix(a, ".")), strings.ToLower(strings.TrimSuffix(b, "."))
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}
	return strings.HasPrefix(long, short+".")
}

// componentFor finds or creates the component a shared component record is
// about. Two installations of one product at different places stay two.
func (p *plan) componentFor(asset *model.Record, c *ckrecord.Component, path string, line int) (*model.Record, bool) {
	identity := identityFromComponent(c)
	var best *model.Record
	bestScore := 0
	var sameType []*model.Record
	for _, r := range p.s.Records() {
		if r.Kind != model.KindComponent || r.AssetID != asset.ID || r.Type != string(c.Type) {
			continue
		}
		sameType = append(sameType, r)
		score, ok := componentMatch(r, p.s.Records(), identity, c.Path, c.Port, string(c.Protocol))
		if !ok {
			continue
		}
		if score > bestScore || best == nil {
			best, bestScore = r, score
		}
	}
	// An asset has one system and normally one hardware record. A changed
	// answer is a disagreement about that one record, not a second machine.
	if best == nil && (c.Type == ckrecord.ComponentOS || c.Type == ckrecord.ComponentHardware) && len(sameType) == 1 {
		best = sameType[0]
	}
	if best != nil {
		return best, true
	}
	part := &model.Record{
		Kind: model.KindComponent, SchemaVersion: model.SchemaVersion,
		Type: string(c.Type), AssetID: asset.ID, Path: c.Path,
		Port: c.Port, Protocol: string(c.Protocol),
		Verification: &model.Verification{State: "unverified"},
	}
	if part.Path == "" && part.Port > 0 {
		service := p.ensureService(asset.ID, part.Port, part.Protocol, "", "", "")
		if service == nil {
			return nil, false
		}
		part.ServiceID = service.ID
	}
	part.ID = p.s.IDs().Next(model.KindComponent)
	if err := part.Validate(); err != nil {
		p.fail(path, line, "records", "component: %v", err)
		return nil, false
	}
	if err := p.s.Add(part); err != nil {
		p.fail(path, line, "write", "%v", err)
		return nil, false
	}
	p.changed[part.ID] = true
	return part, true
}

func identityFromComponent(c *ckrecord.Component) model.Identity {
	return model.Identity{
		Manufacturer: c.Manufacturer, Model: c.Model, Product: c.Product,
		Version: c.Version, Edition: c.Edition, Build: c.Build, CPE: c.CPE,
		ProductID: c.ProductID, Release: c.Release, Backported: c.Backported,
		Path: c.Path, Port: c.Port, Protocol: string(c.Protocol),
	}
}

// componentMatch compares a component's place and product with another
// sighting. Versions are evidence, not identity, so a rescan of an upgraded
// product finds the same component.
func componentMatch(r *model.Record, records []*model.Record, identity model.Identity, path string, port int, protocol string) (int, bool) {
	projected := model.Project(r, records)
	score := 0
	cpeScore := sameCPEKey(projected.Identity.CPE, identity.CPE)
	productScore := sameText(projected.Identity.Product, identity.Product)
	modelScore := sameText(projected.Identity.Manufacturer, identity.Manufacturer) ||
		sameText(projected.Identity.Model, identity.Model)
	if cpeScore {
		score += 4
	} else if productScore {
		score += 2
	} else if modelScore && (identity.Manufacturer != "" || identity.Model != "") {
		score++
	} else {
		return 0, false
	}
	if path != "" && r.Path != "" && !samePath(path, r.Path) {
		return 0, false
	}
	if path != "" && r.Path != "" {
		score++
	}
	if port > 0 && r.Port > 0 {
		if port != r.Port || protocol != r.Protocol {
			return 0, false
		}
		score++
	}
	return score, true
}

func sameText(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func samePath(a, b string) bool {
	trim := func(s string) string { return strings.TrimRight(s, `/\`) }
	if strings.Contains(a, `\`) || strings.Contains(b, `\`) {
		return strings.EqualFold(trim(a), trim(b))
	}
	return trim(a) == trim(b)
}

// sameCPEKey says two CPE names are one product, whatever their versions.
func sameCPEKey(a, b string) bool {
	ka, oka := cpeProductKey(a)
	kb, okb := cpeProductKey(b)
	return oka && okb && ka == kb
}

func cpeProductKey(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	var fields []string
	switch {
	case strings.HasPrefix(s, "cpe:2.3:"):
		fields = splitCPE(s[len("cpe:2.3:"):])
	case strings.HasPrefix(s, "cpe:/"):
		fields = splitCPE(s[len("cpe:/"):])
	case strings.HasPrefix(s, "x-cpe:/"):
		fields = splitCPE(s[len("x-cpe:/"):])
	default:
		return "", false
	}
	if len(fields) < 3 {
		return "", false
	}
	for i, f := range fields {
		if f == "*" || f == "-" {
			fields[i] = ""
		}
	}
	if !slices.Contains([]string{"a", "o", "h"}, fields[0]) || fields[1] == "" || fields[2] == "" {
		return "", false
	}
	return strings.Join(fields[:3], ":"), true
}

func splitCPE(s string) []string {
	var out []string
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case s[i] == ':':
			out = append(out, b.String())
			b.Reset()
		default:
			b.WriteByte(s[i])
		}
	}
	return append(out, b.String())
}

// componentObservation appends one sighting of a component. The same scan
// imported again finds its fingerprint and appends nothing.
func (p *plan) componentObservation(part *model.Record, c *ckrecord.Component) (*model.Record, bool) {
	identity := identityFromComponent(c)
	identity.AssetID, identity.ServiceID = part.AssetID, part.ServiceID
	if identity.Path == "" {
		identity.Path = part.Path
	}
	if identity.Port == 0 {
		identity.Port = part.Port
	}
	if identity.Protocol == "" {
		identity.Protocol = part.Protocol
	}
	fingerprint := p.fingerprint("component", c)
	if fingerprint == "" {
		return nil, false
	}
	if p.seen(fingerprint) {
		return nil, true
	}
	o := &model.Record{
		Kind: model.KindObservation, SchemaVersion: model.SchemaVersion,
		Source: &model.Source{Type: p.scanner, ScanID: p.scan.ID},
		Seen:   p.opts.seen, AssetID: part.AssetID, ServiceID: part.ServiceID,
		ComponentID: part.ID, Identity: &identity, Fingerprint: fingerprint,
	}
	if err := p.s.Add(o); err != nil {
		p.fail(p.scan.File, 0, "write", "%v", err)
		return nil, false
	}
	p.fingers[fingerprint] = true
	return o, true
}

// importAssessment stores one assetcheck verdict as the inventory's own
// assessment. The verdict fields need no translation; the assessed identity
// is the shared component's identity plus the asset and service it belongs
// to, which the shared component does not carry.
func (p *plan) importAssessment(a *assessmentRow, path string, line int) {
	component := p.s.Get(model.KindComponent, a.SubjectID)
	if component == nil {
		p.fail(path, line, "exists", "assessment subject %s is not a component in this inventory", a.SubjectID)
		return
	}
	if a.SchemaVersion >= 2 {
		if a.Asset.ID != component.AssetID {
			p.fail(path, line, "relation", "assessment asset %s is not component %s's asset %s", a.Asset.ID, a.SubjectID, component.AssetID)
			return
		}
		if a.Asset.ServiceID != "" && a.Asset.ServiceID != component.ServiceID {
			p.fail(path, line, "relation", "assessment service %s is not component %s's service", a.Asset.ServiceID, a.SubjectID)
			return
		}
		if msg := p.checkEvidenceRelation(a.SubjectID, a.Evidence); msg != "" {
			p.fail(path, line, "relation", "%s", msg)
			return
		}
	}
	identity := identityFromComponent(a.Subject)
	identity.AssetID, identity.ServiceID = component.AssetID, component.ServiceID
	if err := identity.Validate(); err != nil {
		p.fail(path, line, "records", "assessment subject %s has no identity: %v", a.SubjectID, err)
		return
	}
	rec := &model.Record{
		Kind: model.KindAssessment, SchemaVersion: model.SchemaVersion,
		SubjectID: a.SubjectID, Assessed: &identity,
		Asset: a.Asset, Evidence: a.Evidence, Support: a.Support, Vulnx: a.Vulnx,
		Outdated: a.Outdated, Unsupported: a.Unsupported, Action: a.Action,
		Latest: a.Latest, Reasons: slices.Clone(a.Reasons), AssessedAt: a.AssessedAt,
	}
	if p.assessmentExists(rec) {
		return
	}
	rec.ID = p.s.IDs().Next(model.KindAssessment)
	if err := rec.Validate(); err != nil {
		p.fail(path, line, "records", "assessment: %v", err)
		return
	}
	if err := p.s.Add(rec); err != nil {
		p.fail(path, line, "records", "assessment: %v", err)
		return
	}
	p.changed[rec.ID] = true
}

// checkEvidenceRelation confirms every observation that names an inventory
// sighting is still about the assessment's component. Evidence from a direct
// producer without an observation_id is kept as sent.
func (p *plan) checkEvidenceRelation(subjectID string, evidence *model.AssessmentEvidence) string {
	for i, observation := range evidence.Observations {
		componentID := evidenceExtra(observation, "component_id")
		if componentID != "" && componentID != subjectID {
			return fmt.Sprintf("assessment evidence %d is about component %s, not %s", i+1, componentID, subjectID)
		}
		id := evidenceExtra(observation, "observation_id")
		if id == "" {
			continue
		}
		stored := p.s.Get(model.KindObservation, id)
		if stored == nil {
			return fmt.Sprintf("assessment evidence %d names observation %s, which is not in this inventory", i+1, id)
		}
		if stored.ComponentID != subjectID {
			return fmt.Sprintf("assessment evidence %d names observation %s, which is about component %s", i+1, id, stored.ComponentID)
		}
	}
	return ""
}

// evidenceExtra reads one string member of a shared observation's extras.
func evidenceExtra(observation ckrecord.Observation, name string) string {
	raw, ok := observation.Extra[name]
	if !ok {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

// importResolution applies a resolve decision to the component named by
// subject_id. It changes only that component's overrides and approved model;
// no scan, asset, service or sighting is created.
func (p *plan) importResolution(r *resolutionRow, path string, line int) {
	component := p.s.Get(model.KindComponent, r.SubjectID)
	if component == nil {
		p.fail(path, line, "exists", "resolution subject %s is not a component in this inventory", r.SubjectID)
		return
	}
	next := component.Clone()
	changed := false
	setOverride := func(name, value string) {
		if value == "" {
			return
		}
		if next.Overrides == nil {
			next.Overrides = map[string]any{}
		}
		if fmt.Sprint(next.Overrides[name]) != value {
			next.Overrides[name] = value
			changed = true
		}
	}
	setOverride("product_id", r.ProductID)
	setOverride("release", r.Release)
	if r.ApprovedModel != "" && next.ApprovedModel != r.ApprovedModel {
		next.ApprovedModel = r.ApprovedModel
		changed = true
	}
	if !changed {
		return
	}
	if err := next.Validate(); err != nil {
		p.fail(path, line, "records", "resolution: %v", err)
		return
	}
	if err := p.s.Put(next); err != nil {
		p.fail(path, line, "write", "%v", err)
		return
	}
	p.changed[next.ID] = true
}

// assessmentExists reports whether the same verdict about the same identity
// at the same time is already stored, so importing a check run twice appends
// nothing twice.
func (p *plan) assessmentExists(rec *model.Record) bool {
	for _, have := range p.s.Records() {
		if have.Kind != model.KindAssessment {
			continue
		}
		left, right := have.Clone(), rec.Clone()
		left.ID, right.ID = "", ""
		left.Rev, right.Rev = "", ""
		lb, err := model.Encode(left)
		if err != nil {
			continue
		}
		rb, err := model.Encode(right)
		if err != nil {
			continue
		}
		if string(lb) == string(rb) {
			return true
		}
	}
	return false
}

// importObservation appends a scanner claim, attached to the component its
// product names when one exists, and otherwise to the asset it targeted.
func (p *plan) importObservation(o *ckrecord.Observation, path string, line int) {
	host := hostFields{}
	if _, err := netip.ParseAddr(o.Target.Host); err == nil {
		host.ips = []string{o.Target.Host}
	} else {
		host.hostname = o.Target.Host
	}
	if o.Target.IP != "" {
		host.ips = append(host.ips, o.Target.IP)
	}
	asset := p.assetFor(host, path, line)
	if asset == nil {
		return
	}
	var serviceID string
	if o.Target.Port > 0 {
		if service := p.findService(asset.ID, o.Target.Port, string(o.Target.Protocol)); service != nil {
			serviceID = service.ID
		}
	}
	componentID := ""
	if o.Product != nil {
		if part := p.findProduct(asset.ID, o.Product, o.Target.Port, string(o.Target.Protocol)); part != nil {
			componentID = part.ID
			if part.ServiceID != "" {
				serviceID = part.ServiceID
			}
		}
	}
	claim := &model.Claim{
		CheckID: o.CheckID, Title: o.Title, Severity: string(o.Severity),
		CVE: slices.Clone(o.CVE), CWE: slices.Clone(o.CWE),
		Evidence: o.Evidence,
	}
	if o.CVSS != nil {
		claim.CVSS = &model.CVSS{Score: o.CVSS.Score, Vector: o.CVSS.Vector}
	}
	if o.Product != nil {
		claim.Product, claim.CPE, claim.Version = o.Product.Name, o.Product.CPE, o.Product.Version
		claim.FixedVersion = o.Product.FixedVersion
	}
	fingerprint := p.fingerprint("observation", o)
	if fingerprint == "" {
		return
	}
	if p.seen(fingerprint) {
		return
	}
	rec := &model.Record{
		Kind: model.KindObservation, SchemaVersion: model.SchemaVersion,
		Source: &model.Source{Type: p.scanner, ScanID: p.scan.ID},
		Seen:   p.opts.seen, AssetID: asset.ID, ServiceID: serviceID,
		ComponentID: componentID, Claim: claim, Fingerprint: fingerprint,
	}
	if err := p.s.Add(rec); err != nil {
		p.fail(path, line, "write", "%v", err)
		return
	}
	p.fingers[fingerprint] = true
}

// findProduct finds the component a claim's product names on an asset. A port
// is a tie-breaker, never a requirement: a check may be about the product
// rather than the port it was found on.
func (p *plan) findProduct(assetID string, product *ckrecord.ObservationProduct, port int, protocol string) *model.Record {
	var best *model.Record
	bestScore := 0
	for _, r := range p.s.Records() {
		if r.Kind != model.KindComponent || r.AssetID != assetID {
			continue
		}
		projected := model.Project(r, p.s.Records())
		score := 0
		if sameCPEKey(projected.Identity.CPE, product.CPE) {
			score += 4
		} else if sameText(projected.Identity.Product, product.Name) {
			score += 2
		} else {
			continue
		}
		if port > 0 && r.Port > 0 {
			if r.Port == port && r.Protocol == protocol {
				score += 2
			}
		}
		if score > bestScore || best == nil {
			best, bestScore = r, score
		}
	}
	return best
}

// fingerprint identifies a sighting by the scan and the shared record, not by
// the inventory IDs the first import happened to assign. A repeated import or
// a later merge therefore still recognizes its own sighting.
func (p *plan) fingerprint(kind string, subjects ...any) string {
	if p.scan == nil {
		return ""
	}
	h := sha256.New()
	io.WriteString(h, p.scan.ID+"\x00"+kind+"\x00")
	for _, subject := range subjects {
		b, err := json.Marshal(subject, json.Deterministic(true))
		if err != nil {
			p.fail(p.scan.File, 0, "records", "cannot fingerprint a sighting: %v", err)
			return ""
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// seen reports whether this store or this import already has the sighting.
func (p *plan) seen(fingerprint string) bool {
	if fingerprint == "" {
		return false
	}
	if p.fingers[fingerprint] {
		return true
	}
	for _, r := range p.s.Records() {
		if r.Kind == model.KindObservation && r.Fingerprint == fingerprint {
			p.fingers[fingerprint] = true
			return true
		}
	}
	return false
}

// ensureService finds the service at one place, or creates it.
func (p *plan) ensureService(assetID string, port int, protocol, name, product, version string) *model.Record {
	if service := p.findService(assetID, port, protocol); service != nil {
		next := service.Clone()
		if next.Name == "" {
			next.Name = name
		}
		if next.Product == "" {
			next.Product = product
		}
		if next.Version == "" {
			next.Version = version
		}
		if !sameRecord(service, next) {
			if err := p.s.Put(next); err != nil {
				p.fail(p.scan.File, 0, "write", "%v", err)
				return nil
			}
			p.changed[next.ID] = true
			return next
		}
		return service
	}
	r := &model.Record{
		Kind: model.KindService, SchemaVersion: model.SchemaVersion,
		AssetID: assetID, Port: port, Protocol: protocol,
		Name: name, Product: product, Version: version,
	}
	r.ID = p.s.IDs().Next(model.KindService)
	if err := r.Validate(); err != nil {
		p.fail(p.scan.File, 0, "records", "service: %v", err)
		return nil
	}
	if err := p.s.Add(r); err != nil {
		p.fail(p.scan.File, 0, "write", "%v", err)
		return nil
	}
	p.changed[r.ID] = true
	return r
}

func (p *plan) findService(assetID string, port int, protocol string) *model.Record {
	for _, r := range p.s.Records() {
		if r.Kind == model.KindService && r.AssetID == assetID && r.Port == port && r.Protocol == protocol {
			return r
		}
	}
	return nil
}

// importScope seeds or joins an asset from one report scope row. A range names
// many machines and has no asset of its own; the scope file remains its home.
func (p *plan) importScope(r importRecord) {
	row := r.scope
	if _, err := netip.ParsePrefix(row.Host); err == nil || strings.Contains(row.Host, "/") {
		p.warn(r.path, r.line, "scope", "scope row %s names a range; it seeds no asset and range coverage is not stored", row.ID)
		return
	}
	host := hostFields{}
	if _, err := netip.ParseAddr(row.Host); err == nil {
		host.ips = []string{row.Host}
	} else {
		host.hostname = row.Host
	}
	asset := p.assetFor(host, r.path, r.line)
	if asset == nil {
		return
	}
	entry := model.ScopeEntry{Source: "report", ID: row.ID, Host: row.Host, Port: row.Port, Protocol: row.Protocol}
	next := asset.Clone()
	next.Scope = mergeScopeEntries(next.Scope, []model.ScopeEntry{entry})
	if !sameRecord(asset, next) {
		if err := p.s.Put(next); err != nil {
			p.fail(r.path, r.line, "write", "%v", err)
			return
		}
		p.changed[next.ID] = true
	}
	p.remember(next)
}

// sameRecord compares two records without their printed rev.
func sameRecord(a, b *model.Record) bool {
	left, err := model.Encode(a.Stored())
	if err != nil {
		return false
	}
	right, err := model.Encode(b.Stored())
	if err != nil {
		return false
	}
	return string(left) == string(right)
}

// print writes the scan and the joined records the import changed. Sightings
// are evidence and are left to list or show; components carry their review.
func (p *plan) print(cmd *cobra.Command) error {
	if p.scan != nil {
		if err := printRecord(cmd, p.scan); err != nil {
			return err
		}
	}
	var ids []string
	for id := range p.changed {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := p.s.Find(ids[i]), p.s.Find(ids[j])
		if a == nil || b == nil {
			return ids[i] < ids[j]
		}
		if rankOf(a.Kind) != rankOf(b.Kind) {
			return rankOf(a.Kind) < rankOf(b.Kind)
		}
		return a.ID < b.ID
	})
	for _, id := range ids {
		r := p.s.Find(id)
		if r == nil || r == p.scan {
			continue
		}
		switch r.Kind {
		case model.KindObservation:
			continue
		case model.KindComponent:
			if err := printComponent(cmd, p.s, r); err != nil {
				return err
			}
		default:
			if err := printRecord(cmd, r); err != nil {
				return err
			}
		}
	}
	return nil
}

func rankOf(kind string) int {
	switch kind {
	case model.KindAsset:
		return 0
	case model.KindComponent:
		return 1
	case model.KindService:
		return 2
	case model.KindObservation:
		return 3
	}
	return 9
}
