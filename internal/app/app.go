// Package app holds the assetlist command table and its in-process entry
// point. Tests call Run with a temporary file, never a real inventory.
package app

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	"github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/assetlist/internal/model"
	"github.com/astr4liteEx/assetlist/internal/store"
)

// Version is a development build's version; the shared release script stamps
// it from the tag.
var Version = "dev"

// DefaultFile is the inventory of the folder a command is run in.
const DefaultFile = "assetlist.jsonl"

// NewTool describes the command once.
func NewTool() *cli.Tool {
	t := &cli.Tool{
		Name:    "assetlist",
		Summary: "Keep a project's assets, components and the evidence about them in one file",
		Long: "assetlist keeps one project's assets, components, services, scans and\n" +
			"observations in one local JSON Lines file. It is the file's only writer.\n" +
			"Hand-added components are verified; scan-created ones are not, until a person\n" +
			"verifies or rejects them.",
		Version:        Version,
		SchemaVersions: schemaVersions(),
		Commands: []*cobra.Command{
			initCommand(),
			importCommand(),
			assetCommand(),
			componentCommand(),
			summaryCommand(),
			listCommand(),
			showCommand(),
		},
	}
	t.Globals = func(root *cobra.Command) {
		root.PersistentFlags().String("file", "", "The inventory ($ASSETLIST_FILE, or ./"+DefaultFile+")")
	}
	return t
}

// Run is the whole program apart from the process's streams.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runTool(ctx, NewTool(), args, stdin, stdout, stderr)
}

// runTool is Run with the tool supplied, so a test can replace extension
// dispatch without running another process.
func runTool(ctx context.Context, tool *cli.Tool, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return cli.Run(ctx, tool, carryTUIFile(args), stdin, stdout, stderr)
}

func schemaVersions() map[string]int {
	out := map[string]int{}
	for _, kind := range model.Kinds {
		out[kind.Name] = model.SchemaVersion
	}
	out[summaryKind] = summarySchemaVersion
	return out
}

// filePath is the inventory a command is about.
func filePath(cmd *cobra.Command) string {
	if path, _ := cmd.Flags().GetString("file"); path != "" {
		return path
	}
	if path := os.Getenv("ASSETLIST_FILE"); path != "" {
		return path
	}
	return DefaultFile
}

// command returns a fresh command with the metadata every entry shares.
func command(use, short, example string, roles ...string) *cobra.Command {
	if len(roles) == 0 {
		roles = []string{record.RoleSource}
	}
	slices.Sort(roles)
	roles = slices.Compact(roles)
	return &cobra.Command{
		Use:          use,
		Short:        short,
		Example:      example,
		Annotations:  map[string]string{cli.InputAnnotation: "", cli.OutputAnnotation: "records", cli.RolesAnnotation: strings.Join(roles, ",")},
		SilenceUsage: true,
	}
}

// emitProblem writes one problem on both streams.
func emitProblem(cmd *cobra.Command, path string, line int, rule, format string, a ...any) error {
	return emitProblemAt(cmd, path, line, rule, record.Error, format, a...)
}

// emitProblemAt writes one problem at a level on both streams. A warning
// does not change the exit code; a caller that reports an error exits 1.
func emitProblemAt(cmd *cobra.Command, path string, line int, rule string, level record.Level, format string, a ...any) error {
	p := record.Problem{
		Kind: record.KindProblem, SchemaVersion: 1, Path: path, Line: line,
		Rule: rule, Level: level, Message: fmt.Sprintf(format, a...), Command: "assetlist",
	}
	if err := record.Emit(cmd.OutOrStdout(), p); err != nil {
		return err
	}
	where := path
	if line > 0 {
		where = fmt.Sprintf("%s:%d", path, line)
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "assetlist: %s: %s\n", where, p.Message)
	return nil
}

// report writes one problem on both streams and ends the command with exit 1.
func report(cmd *cobra.Command, path string, line int, rule, format string, a ...any) error {
	if err := emitProblem(cmd, path, line, rule, format, a...); err != nil {
		return cli.Exit(cli.ExitProblems, err)
	}
	return cli.Exit(cli.ExitProblems, nil)
}

// reportUnavailable writes one problem on both streams and ends the command
// with exit 3: the command could not do the work, and the output says nothing
// about the input. A stale revision, a lock timeout and a failed write use it.
func reportUnavailable(cmd *cobra.Command, path string, line int, rule, format string, a ...any) error {
	if err := emitProblem(cmd, path, line, rule, format, a...); err != nil {
		return cli.Exit(cli.ExitUnavailable, err)
	}
	return cli.Exit(cli.ExitUnavailable, nil)
}

// open loads the inventory, or reports why it cannot.
func open(cmd *cobra.Command) (*store.Store, error) {
	path := filePath(cmd)
	s, problems, err := store.Load(path)
	switch {
	case err != nil:
		return nil, report(cmd, path, 0, "readable", "%v", err)
	case len(problems) > 0:
		for _, p := range problems {
			if err := emitProblem(cmd, p.Path, p.Line, p.Rule, "%s", p.Message); err != nil {
				return nil, cli.Exit(cli.ExitProblems, err)
			}
		}
		return nil, cli.Exit(cli.ExitProblems, nil)
	case !s.Exists:
		return nil, report(cmd, path, 0, "readable", "there is no inventory here: make one with assetlist init, or name one with --file")
	}
	return s, nil
}

// finish saves and prints the records the command changed.
func finish(cmd *cobra.Command, s *store.Store, changed ...*model.Record) error {
	if err := s.Save(); err != nil {
		rule := "write"
		if errors.Is(err, store.ErrChanged) {
			rule = "rev"
		}
		return reportUnavailable(cmd, s.Path, 0, rule, "%v", err)
	}
	for _, rec := range changed {
		if rec.Kind == model.KindComponent {
			if err := printComponent(cmd, s, rec); err != nil {
				return err
			}
			continue
		}
		if err := printRecord(cmd, rec); err != nil {
			return err
		}
	}
	return nil
}

func printRecord(cmd *cobra.Command, rec *model.Record) error {
	out := rec.Stored()
	out.Rev = revision(rec)
	if err := record.Emit(cmd.OutOrStdout(), out); err != nil {
		return cli.Exit(cli.ExitProblems, err)
	}
	return nil
}

func revision(rec *model.Record) string {
	b, err := model.Encode(rec.Stored())
	if err != nil {
		return ""
	}
	// The file's revision is for the whole file; a record's rev identifies
	// the record as it was printed.
	sum := revisionHash(b)
	return sum
}

// ifRev refuses a change to a record whose rev is not the one the caller
// read. The command's normal save still refuses a file changed underneath it;
// this closes the gap between the view a caller showed and the record it
// decides about.
func ifRev(cmd *cobra.Command, rec *model.Record) error {
	want := flag(cmd, "if-rev")
	if want == "" {
		return nil
	}
	if got := revision(rec); got != want {
		return reportUnavailable(cmd, filePath(cmd), 0, "rev", "%s changed since it was read; refreshed, try again", rec.ID)
	}
	return nil
}

// addIfRev gives a command the per-record revision flag. It is only useful
// on a command that changes one named record.
func addIfRev(cmd *cobra.Command) {
	cmd.Flags().String("if-rev", "", "Refuse the change if the record's rev is not this one")
}

// addRevisionPairs gives a multi-record command a repeatable ID=REV guard.
func addRevisionPairs(cmd *cobra.Command) {
	cmd.Flags().StringArray("if-rev", nil, "Refuse the change unless this record still has this rev: ID=REV (repeatable)")
}

// checkRevisionPairs refuses a multi-record change whose preview saw an older
// revision of a guarded record. Nothing has been changed when it runs.
func checkRevisionPairs(cmd *cobra.Command, s *store.Store) error {
	pairs, _ := cmd.Flags().GetStringArray("if-rev")
	for _, pair := range pairs {
		id, want, ok := strings.Cut(pair, "=")
		if !ok || id == "" || want == "" {
			return cli.Usagef("--if-rev takes ID=REV, not %q", pair)
		}
		rec := s.Find(id)
		if rec == nil {
			return reportUnavailable(cmd, s.Path, 0, "rev", "%s is not here any more; re-read and try again", id)
		}
		if got := revision(rec); got != want {
			return reportUnavailable(cmd, s.Path, 0, "rev", "%s changed since it was read; refreshed, try again", id)
		}
	}
	return nil
}

func revisionHash(b []byte) string {
	const hex = "0123456789abcdef"
	h := uint64(1469598103934665603)
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	var out [16]byte
	for i := range out {
		out[15-i] = hex[h&0xf]
		h >>= 4
	}
	return string(out[:])
}

func initCommand() *cobra.Command {
	cmd := command("init", "Make an empty inventory in this folder", "assetlist init", record.RoleSink)
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		path := filePath(cmd)
		s, problems, err := store.Load(path)
		if err != nil {
			return report(cmd, path, 0, "readable", "%v", err)
		}
		if len(problems) > 0 || s.Exists {
			return report(cmd, path, 0, "write", "there is an inventory here already")
		}
		if err := s.Save(); err != nil {
			return reportUnavailable(cmd, path, 0, "write", "%v", err)
		}
		return nil
	}
	return cmd
}

func assetCommand() *cobra.Command {
	noun := command("asset", "Assets: machines and devices", "assetlist asset add --hostname web01 --ip 192.0.2.10")
	add := command("add", "Add an asset by hand", "assetlist asset add --hostname web01 --ip 192.0.2.10", record.RoleSink)
	get := command("get [<id>...]", "Print assets, all or some", "assetlist asset get\nassetlist asset get A-001", record.RoleSource)
	set := command("set <id> <member> <value>", "Fill in an asset member", "assetlist asset set A-001 site headquarters", record.RoleSink)
	merge := assetMergeCommand()
	split := assetSplitCommand()
	noun.AddCommand(add, get, set, merge, split)

	add.Flags().String("hostname", "", "The asset's best name")
	add.Flags().StringArray("alias", nil, "Another name for it")
	add.Flags().StringArray("ip", nil, "An IP address")
	add.Flags().StringArray("mac", nil, "A MAC address")
	add.Flags().String("site", "", "Where it is")
	add.Flags().String("type", "", "What it is: "+strings.Join(model.AssetTypes, ", "))
	add.Flags().String("notes", "", "Anything worth keeping")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return cli.Usagef("takes flags, not arguments")
		}
		r := &model.Record{Kind: model.KindAsset, SchemaVersion: model.SchemaVersion, Hostname: flag(cmd, "hostname"), Site: flag(cmd, "site"), Type: flag(cmd, "type"), Notes: flag(cmd, "notes")}
		r.Aliases, _ = cmd.Flags().GetStringArray("alias")
		r.IPs, _ = cmd.Flags().GetStringArray("ip")
		r.MACs, _ = cmd.Flags().GetStringArray("mac")
		s, err := open(cmd)
		if err != nil {
			return err
		}
		r.ID = s.IDs().Next(model.KindAsset)
		if err := r.Validate(); err != nil {
			return cli.Usagef("%v", err)
		}
		if err := s.Add(r); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}
		return finish(cmd, s, r)
	}

	get.RunE = func(cmd *cobra.Command, args []string) error {
		s, err := open(cmd)
		if err != nil {
			return err
		}
		if len(args) == 0 {
			for _, r := range s.Records() {
				if r.Kind == model.KindAsset {
					if err := printRecord(cmd, r); err != nil {
						return err
					}
				}
			}
			return nil
		}
		for _, id := range args {
			r := s.Get(model.KindAsset, id)
			if r == nil {
				return report(cmd, s.Path, 0, "exists", "there is no asset %s", id)
			}
			if err := printRecord(cmd, r); err != nil {
				return err
			}
		}
		return nil
	}

	set.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) != 3 {
			return cli.Usagef("needs an ID, a member and a value")
		}
		member, value := args[1], args[2]
		s, err := open(cmd)
		if err != nil {
			return err
		}
		r := s.Get(model.KindAsset, args[0])
		if r == nil {
			return report(cmd, s.Path, 0, "exists", "there is no asset %s", args[0])
		}
		if err := ifRev(cmd, r); err != nil {
			return err
		}
		next := r.Clone()
		switch member {
		case "hostname":
			next.Hostname = value
		case "site":
			next.Site = value
		case "type":
			next.Type = value
		case "notes":
			next.Notes = value
		default:
			return cli.Usagef("asset has no member %s", member)
		}
		if err := s.Put(next); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}
		return finish(cmd, s, next)
	}
	addIfRev(set)
	return noun
}

func componentCommand() *cobra.Command {
	noun := command("component", "Components: operating systems, hardware and software", "assetlist component add --type software --asset A-001 --product Apache --version 1.2")
	add := command("add", "Add a component by hand", "assetlist component add --type software --asset A-001 --product Apache --version 1.2", record.RoleSink)
	get := command("get [<id>...]", "Print components with their computed identity", "assetlist component get\nassetlist component get --todo\nassetlist component get C-001", record.RoleSource)
	set := command("set <id> <member> <value>", "Correct one identity member, or a component note", "assetlist component set C-001 version 8.5.62", record.RoleSink)
	unset := command("unset <id> <member>", "Clear one correction or note", "assetlist component unset C-001 version", record.RoleSink)
	verify := verifyCommand()
	reject := rejectCommand()
	noun.AddCommand(add, get, set, unset, verify, reject)

	add.Flags().String("from", "", "Add several by hand from a JSON Lines file")
	add.Flags().String("type", "", "os, hardware or software")
	add.Flags().String("asset", "", "The asset it belongs to")
	add.Flags().String("service", "", "The service where it was found, when one applies")
	add.Flags().String("path", "", "Where the software is installed")
	add.Flags().Int("port", 0, "The port where it was found")
	add.Flags().String("protocol", "", "tcp or udp")
	for _, f := range []struct{ name, help string }{
		{"manufacturer", "Who made it"},
		{"model", "The model, never a serial number"},
		{"product", "The product's name"},
		{"version", "The installed version"},
		{"edition", "The edition"},
		{"build", "The build"},
		{"cpe", "The product's CPE name"},
		{"product-id", "The lifecycle source's name for it"},
		{"release", "The lifecycle source's release"},
	} {
		add.Flags().String(f.name, "", f.help)
	}
	add.Flags().Bool("backported", false, "Fixes are back-ported")
	add.Flags().Bool("verified", false, "Mark the new component verified")
	add.Flags().Bool("unverified", false, "Leave the new component unverified")
	add.Flags().String("notes", "", "Anything worth keeping")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return cli.Usagef("takes flags, not arguments")
		}
		if cmd.Flags().Changed("verified") && cmd.Flags().Changed("unverified") {
			return cli.Usagef("--verified and --unverified cannot both be given")
		}
		if from := flag(cmd, "from"); from != "" {
			for _, name := range []string{"type", "asset", "service", "path", "port", "protocol",
				"manufacturer", "model", "product", "version", "edition", "build", "cpe",
				"product-id", "release", "backported", "notes"} {
				if cmd.Flags().Changed(name) {
					return cli.Usagef("--from cannot be combined with --%s", name)
				}
			}
			s, err := open(cmd)
			if err != nil {
				return err
			}
			return addBulk(cmd, s, from)
		}
		identity := identityFromFlags(cmd)
		if err := identity.Validate(); err != nil {
			return cli.Usagef("no identity member: %v", err)
		}
		c := &model.Record{
			Kind: model.KindComponent, SchemaVersion: model.SchemaVersion,
			Type: flag(cmd, "type"), AssetID: flag(cmd, "asset"), ServiceID: flag(cmd, "service"),
			Path: flag(cmd, "path"), Port: intFlag(cmd, "port"), Protocol: flag(cmd, "protocol"),
			Notes: flag(cmd, "notes"),
		}
		state := "verified"
		if boolFlag(cmd, "unverified") {
			state = "unverified"
		}
		// The decided identity is filled in after the hand sighting exists.
		c.Verification = &model.Verification{State: "unverified"}
		s, err := open(cmd)
		if err != nil {
			return err
		}
		c.ID = s.IDs().Next(model.KindComponent)
		if err := c.Validate(); err != nil {
			return cli.Usagef("%v", err)
		}
		seen := time.Now().UTC().Format("2006-01-02")
		o := &model.Record{
			Kind: model.KindObservation, SchemaVersion: model.SchemaVersion,
			Source: &model.Source{Type: "manual"}, Seen: seen,
			AssetID: c.AssetID, ServiceID: c.ServiceID, ComponentID: c.ID,
			Identity: &identity,
		}
		if err := s.Add(c); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}
		o.ComponentID = c.ID
		if err := s.Add(o); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}
		if state == "verified" {
			p := model.Project(c, s.Records())
			c.Verification.State = state
			c.Verification.At = time.Now().UTC().Format(time.RFC3339)
			c.Verification.Note = "added by hand"
			c.Verification.Identity = &p.Identity
			if err := s.Put(c); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
		} else {
			c.Verification.State = state
			if err := s.Put(c); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
		}
		return finish(cmd, s, c)
	}

	get.Flags().Bool("todo", false, "Only components a person still has to look at")
	get.RunE = func(cmd *cobra.Command, args []string) error {
		s, err := open(cmd)
		if err != nil {
			return err
		}
		todo := boolFlag(cmd, "todo")
		ids := args
		if len(ids) == 0 {
			for _, r := range s.Records() {
				if r.Kind == model.KindComponent {
					ids = append(ids, r.ID)
				}
			}
		}
		for _, id := range ids {
			c := s.Get(model.KindComponent, id)
			if c == nil {
				return report(cmd, s.Path, 0, "exists", "there is no component %s", id)
			}
			if todo && !reviewOf(s, c).Todo {
				continue
			}
			if err := printComponentWithEvidence(cmd, s, c); err != nil {
				return err
			}
		}
		return nil
	}

	edit := func(clear bool) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			if clear && len(args) != 2 {
				return cli.Usagef("needs an ID and a member")
			}
			if !clear && len(args) != 3 {
				return cli.Usagef("needs an ID, a member and a value")
			}
			member := args[1]
			if member != "notes" && !slices.Contains(model.IdentityMembers, member) {
				return cli.Usagef("%s is not an identity member", member)
			}
			s, err := open(cmd)
			if err != nil {
				return err
			}
			c := s.Get(model.KindComponent, args[0])
			if c == nil {
				return report(cmd, s.Path, 0, "exists", "there is no component %s", args[0])
			}
			if err := ifRev(cmd, c); err != nil {
				return err
			}
			next := c.Clone()
			if member == "notes" {
				if clear {
					next.Notes = ""
				} else {
					next.Notes = args[2]
				}
				if err := s.Put(next); err != nil {
					return report(cmd, s.Path, 0, "write", "%v", err)
				}
				return finish(cmd, s, next)
			}
			if next.Overrides == nil {
				next.Overrides = map[string]any{}
			}
			if clear {
				delete(next.Overrides, member)
			} else {
				value := args[2]
				if member == "backported" {
					switch value {
					case "yes", "true":
						next.Overrides[member] = true
					case "no", "false":
						next.Overrides[member] = false
					default:
						return cli.Usagef("backported takes yes or no")
					}
				} else if member == "port" {
					var n int
					if _, err := fmt.Sscanf(value, "%d", &n); err != nil || n < 1 || n > 65535 {
						return cli.Usagef("%q is not a port", value)
					}
					next.Overrides[member] = n
				} else {
					next.Overrides[member] = value
				}
			}
			if len(next.Overrides) == 0 {
				next.Overrides = nil
			}
			if err := s.Put(next); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			return finish(cmd, s, next)
		}
	}
	set.RunE = edit(false)
	unset.RunE = edit(true)
	addIfRev(set)
	addIfRev(unset)
	return noun
}

func identityFromFlags(cmd *cobra.Command) model.Identity {
	i := model.Identity{
		Manufacturer: flag(cmd, "manufacturer"), Model: flag(cmd, "model"),
		Product: flag(cmd, "product"), Version: flag(cmd, "version"),
		Edition: flag(cmd, "edition"), Build: flag(cmd, "build"),
		CPE: flag(cmd, "cpe"), ProductID: flag(cmd, "product-id"),
		Release: flag(cmd, "release"),
	}
	if cmd.Flags().Changed("backported") {
		b := boolFlag(cmd, "backported")
		i.Backported = &b
	}
	return i
}

// assetView is the asset context a component belongs to. It lets a consumer
// relate a component and its scanner claims without guessing by product name.
type assetView struct {
	ID        string   `json:"id"`
	ServiceID string   `json:"service_id,omitzero"`
	Hostname  string   `json:"hostname,omitzero"`
	Aliases   []string `json:"aliases,omitzero"`
	IPs       []string `json:"ips,omitzero"`
	MACs      []string `json:"macs,omitzero"`
	Site      string   `json:"site,omitzero"`
	Type      string   `json:"type,omitzero"`
}

// serviceView is the service place a component was found at, when it has one.
type serviceView struct {
	ID       string `json:"id"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol,omitzero"`
	Name     string `json:"name,omitzero"`
	Product  string `json:"product,omitzero"`
	Version  string `json:"version,omitzero"`
}

// ComponentViewVersion is the version of the derived `component get` view.
// The stored component keeps its own schema_version; this names the asset
// context, related observations and review facts added around it.
const ComponentViewVersion = 1

type componentOutput struct {
	*model.Record
	ViewVersion int            `json:"view_version"`
	Identity    model.Identity `json:"identity"`
	Asset       *assetView     `json:"asset,omitzero"`
	Service     *serviceView   `json:"service,omitzero"`
	Review      model.Review   `json:"review"`
}

// reviewOf derives a component's to-do state from the store as it is now.
func reviewOf(s *store.Store, c *model.Record) model.Review {
	records := s.Records()
	return model.ReviewComponent(c, model.Project(c, records), records, records, records)
}

// assetOf is the asset context a component read carries. The service ID is
// part of the component's place, so it travels with the asset context.
func assetOf(s *store.Store, c *model.Record) *assetView {
	asset := s.Get(model.KindAsset, c.AssetID)
	if asset == nil {
		if c.AssetID == "" {
			return nil
		}
		return &assetView{ID: c.AssetID, ServiceID: c.ServiceID}
	}
	return &assetView{
		ID: asset.ID, ServiceID: c.ServiceID,
		Hostname: asset.Hostname, Aliases: slices.Clone(asset.Aliases),
		IPs: slices.Clone(asset.IPs), MACs: slices.Clone(asset.MACs),
		Site: asset.Site, Type: asset.Type,
	}
}

func printComponent(cmd *cobra.Command, s *store.Store, c *model.Record) error {
	records := s.Records()
	projection := model.Project(c, records)
	view := componentOutput{
		Record:      c.Stored(),
		ViewVersion: ComponentViewVersion,
		Identity:    projection.Identity,
		Asset:       assetOf(s, c),
		Review:      model.ReviewComponent(c, projection, records, records, records),
	}
	if c.ServiceID != "" {
		if service := s.Get(model.KindService, c.ServiceID); service != nil {
			view.Service = &serviceView{
				ID: service.ID, Port: service.Port, Protocol: service.Protocol,
				Name: service.Name, Product: service.Product, Version: service.Version,
			}
		}
	}
	view.Rev = revision(c)
	if err := record.Emit(cmd.OutOrStdout(), view); err != nil {
		return cli.Exit(cli.ExitProblems, err)
	}
	return nil
}

// printComponentWithEvidence is `component get`: it prints the component view
// and then the shared observation records the inventory relates to it, so
// assetcheck receives the relation and the scanner claims together.
func printComponentWithEvidence(cmd *cobra.Command, s *store.Store, c *model.Record) error {
	if err := printComponent(cmd, s, c); err != nil {
		return err
	}
	projection := model.Project(c, s.Records())
	for _, o := range s.Records() {
		if o.Kind != model.KindObservation || o.ComponentID != c.ID {
			continue
		}
		if err := record.Emit(cmd.OutOrStdout(), sharedObservation(s, c, projection, o)); err != nil {
			return cli.Exit(cli.ExitProblems, err)
		}
	}
	return nil
}

// sharedObservation turns one stored sighting into the shared observation
// shape. The product is the component's projected identity, because the stock
// scanner observation kind has no product of its own; the component_id and
// observation_id extras keep the inventory's relation.
func sharedObservation(s *store.Store, c *model.Record, p model.Projection, o *model.Record) record.Observation {
	obs := record.Observation{
		Kind: record.KindObservation, SchemaVersion: 1,
		ObservedAt: o.Seen,
	}
	if o.Source != nil {
		obs.Scanner = o.Source.Type
		if o.Source.ScanID != "" {
			if scan := s.Get(model.KindScan, o.Source.ScanID); scan != nil && scan.Scanner != "" {
				obs.Scanner = scan.Scanner
			}
		}
	}
	if obs.Scanner == "" {
		obs.Scanner = "assetlist"
	}
	if claim := o.Claim; claim != nil {
		obs.CheckID, obs.Title = claim.CheckID, claim.Title
		obs.Severity, obs.Evidence = record.Severity(claim.Severity), claim.Evidence
		obs.CVE, obs.CWE = slices.Clone(claim.CVE), slices.Clone(claim.CWE)
		if claim.CVSS != nil {
			obs.CVSS = &record.CVSS{Score: claim.CVSS.Score, Vector: claim.CVSS.Vector}
		}
	}
	if obs.CheckID == "" {
		obs.CheckID = o.ID
	}
	if obs.Title == "" {
		obs.Title = "sighting " + o.ID
	}
	name := p.Identity.Product
	if name == "" {
		name = strings.TrimSpace(strings.TrimSpace(p.Identity.Manufacturer) + " " + strings.TrimSpace(p.Identity.Model))
	}
	version := p.Identity.Release
	if version == "" {
		version = p.Identity.Version
	}
	if version == "" {
		version = p.Identity.Build
	}
	fixed := ""
	if o.Claim != nil {
		fixed = o.Claim.FixedVersion
	}
	if name != "" || p.Identity.CPE != "" || version != "" || fixed != "" {
		obs.Product = &record.ObservationProduct{
			Name: name, CPE: p.Identity.CPE, Version: version, FixedVersion: fixed,
		}
	}
	host, ip := "", ""
	if asset := assetOf(s, c); asset != nil {
		host = asset.Hostname
		if len(asset.IPs) > 0 {
			ip = asset.IPs[0]
			if host == "" {
				host = ip
			}
		}
	}
	port, protocol := c.Port, c.Protocol
	if o.Identity != nil {
		if o.Identity.Port != 0 {
			port = o.Identity.Port
		}
		if o.Identity.Protocol != "" {
			protocol = o.Identity.Protocol
		}
	}
	obs.Target = record.ObservationTarget{
		Host: host, IP: ip, Port: port, Protocol: record.Protocol(protocol),
	}
	obs.Extra = map[string]jsontext.Value{
		"component_id":   extraValue(c.ID),
		"observation_id": extraValue(o.ID),
	}
	if o.Claim != nil && o.Claim.Status != "" {
		obs.Extra["claim"] = extraValue(o.Claim.Status)
	}
	return obs
}

func extraValue(value string) jsontext.Value {
	raw, _ := json.Marshal(value)
	return jsontext.Value(raw)
}

func listCommand() *cobra.Command {
	cmd := command("list", "Print every inventory record", "assetlist list\nassetlist list --kind inventory-component", record.RoleSource)
	cmd.Flags().StringArray("kind", nil, "Only these kinds")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return cli.Usagef("takes no arguments; name kinds with --kind")
		}
		s, err := open(cmd)
		if err != nil {
			return err
		}
		kinds, _ := cmd.Flags().GetStringArray("kind")
		for _, r := range s.Records() {
			if len(kinds) > 0 && !slices.ContainsFunc(kinds, func(k string) bool {
				kind, ok := model.KindNamed(k)
				return ok && kind.Name == r.Kind
			}) {
				continue
			}
			if err := printRecord(cmd, r); err != nil {
				return err
			}
		}
		return nil
	}
	return cmd
}

func showCommand() *cobra.Command {
	cmd := command("show <id>", "Print one record with what is derived about it", "assetlist show C-001")
	cmd.Args = cobra.ExactArgs(1)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		s, err := open(cmd)
		if err != nil {
			return err
		}
		r := s.Find(args[0])
		if r == nil {
			return report(cmd, s.Path, 0, "exists", "there is no record %s", args[0])
		}
		if r.Kind == model.KindComponent {
			return printComponent(cmd, s, r)
		}
		return printRecord(cmd, r)
	}
	return cmd
}

func flag(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func boolFlag(cmd *cobra.Command, name string) bool {
	v, _ := cmd.Flags().GetBool(name)
	return v
}

func intFlag(cmd *cobra.Command, name string) int {
	v, _ := cmd.Flags().GetInt(name)
	return v
}
