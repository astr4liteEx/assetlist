package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	"github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/inventory/internal/model"
	"github.com/astr4liteEx/inventory/internal/store"
)

// identityFlag is one identity member a command can correct.
type identityFlag struct {
	Member, Flag, Help string
}

// identityFlags are the members a person can correct before verifying.
var identityFlags = []identityFlag{
	{"manufacturer", "manufacturer", "Who made it"},
	{"model", "model", "The model, never a serial number"},
	{"product", "product", "The product's name"},
	{"version", "version", "The installed version"},
	{"edition", "edition", "The edition"},
	{"build", "build", "The build"},
	{"cpe", "cpe", "The product's CPE name"},
	{"product_id", "product-id", "The lifecycle source's name for it"},
	{"release", "release", "The lifecycle source's release"},
	{"backported", "backported", "Fixes are back-ported"},
	{"path", "path", "Where the software is installed"},
	{"port", "port", "The port where it was found"},
	{"protocol", "protocol", "tcp or udp"},
}

// addIdentityFlags gives a command the flags that correct an identity.
func addIdentityFlags(cmd *cobra.Command) {
	for _, f := range identityFlags {
		switch f.Member {
		case "backported":
			cmd.Flags().Bool(f.Flag, false, f.Help)
		case "port":
			cmd.Flags().Int(f.Flag, 0, f.Help)
		default:
			cmd.Flags().String(f.Flag, "", f.Help)
		}
	}
}

// overridesFromFlags returns the identity members the command's flags set.
func overridesFromFlags(cmd *cobra.Command) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range identityFlags {
		if !cmd.Flags().Changed(f.Flag) {
			continue
		}
		var value any
		switch f.Member {
		case "backported":
			value = boolFlag(cmd, f.Flag)
		case "port":
			value = intFlag(cmd, f.Flag)
		default:
			value = flag(cmd, f.Flag)
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		var identity model.Identity
		if err := identity.SetMember(f.Member, value); err != nil {
			return nil, err
		}
		out[f.Member] = identity.GetMember(f.Member)
	}
	return out, nil
}

// verifyCommand confirms the computed identity of one or more components and
// freezes it in the verification.
func verifyCommand() *cobra.Command {
	cmd := command("verify <id>...", "Confirm a component's exact identity",
		"inventory component verify C-001 --note \"checked the version page\"", record.RoleSink)
	cmd.Args = cobra.MinimumNArgs(1)
	cmd.Flags().String("note", "", "How it was checked (required)")
	addIdentityFlags(cmd)
	addIfRev(cmd)

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		note := strings.TrimSpace(flag(cmd, "note"))
		if note == "" {
			return cli.Usagef("verify needs --note saying how it was checked")
		}
		if flag(cmd, "if-rev") != "" && len(args) > 1 {
			return cli.Usagef("--if-rev names one record; verify one component at a time")
		}
		overrides, err := overridesFromFlags(cmd)
		if err != nil {
			return cli.Usagef("%v", err)
		}
		s, err := open(cmd)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var changed []*model.Record
		for _, id := range args {
			c := s.Get(model.KindComponent, id)
			if c == nil {
				return report(cmd, s.Path, 0, "exists", "there is no component %s", id)
			}
			if err := ifRev(cmd, c); err != nil {
				return err
			}
			next := c.Clone()
			if len(overrides) > 0 {
				if next.Overrides == nil {
					next.Overrides = map[string]any{}
				}
				for name, value := range overrides {
					next.Overrides[name] = value
				}
			}
			projection := model.Project(next, s.Records())
			if err := projection.Identity.Validate(); err != nil {
				return report(cmd, s.Path, 0, "identity", "%s has no identity to verify: %v", id, err)
			}
			next.Verification = &model.Verification{
				State: "verified", At: now, Note: note, Identity: &projection.Identity,
			}
			if err := s.Put(next); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			changed = append(changed, next)
		}
		return finish(cmd, s, changed...)
	}
	return cmd
}

// rejectCommand records that a component is not real or not wanted. It never
// deletes the component, so a later scan cannot present it as new.
func rejectCommand() *cobra.Command {
	cmd := command("reject <id>...", "Mark a component as not real or not wanted",
		"inventory component reject C-009 --note \"removed, stale registry entry\"", record.RoleSink)
	cmd.Args = cobra.MinimumNArgs(1)
	cmd.Flags().String("note", "", "How it was checked (required)")
	addIfRev(cmd)

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		note := strings.TrimSpace(flag(cmd, "note"))
		if note == "" {
			return cli.Usagef("reject needs --note saying how it was checked")
		}
		if flag(cmd, "if-rev") != "" && len(args) > 1 {
			return cli.Usagef("--if-rev names one record; reject one component at a time")
		}
		s, err := open(cmd)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var changed []*model.Record
		for _, id := range args {
			c := s.Get(model.KindComponent, id)
			if c == nil {
				return report(cmd, s.Path, 0, "exists", "there is no component %s", id)
			}
			if err := ifRev(cmd, c); err != nil {
				return err
			}
			projection := model.Project(c, s.Records())
			if err := projection.Identity.Validate(); err != nil {
				return report(cmd, s.Path, 0, "identity", "%s has no identity to reject: %v", id, err)
			}
			next := c.Clone()
			next.Verification = &model.Verification{
				State: "rejected", At: now, Note: note, Identity: &projection.Identity,
			}
			if err := s.Put(next); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			changed = append(changed, next)
		}
		return finish(cmd, s, changed...)
	}
	return cmd
}

// componentInput is one hand addition from a batch file. The identity object
// holds the members a manual sighting claims; the rest of the record is the
// component's place.
type componentInput struct {
	Type      string          `json:"type"`
	AssetID   string          `json:"asset_id"`
	ServiceID string          `json:"service_id"`
	Path      string          `json:"path"`
	Port      int             `json:"port"`
	Protocol  string          `json:"protocol"`
	Notes     string          `json:"notes"`
	Identity  *model.Identity `json:"identity"`
}

// validate checks a hand addition before it is written.
func (in componentInput) validate() error {
	if in.Type == "" {
		return fmt.Errorf("needs a type")
	}
	if in.AssetID == "" {
		return fmt.Errorf("needs an asset_id")
	}
	if in.Identity == nil {
		return fmt.Errorf("needs an identity")
	}
	return in.Identity.Validate()
}

// readComponentInputs reads a hand-addition file, one JSON object per line.
// The line number is returned with a read or parse error.
func readComponentInputs(path string) ([]componentInput, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var out []componentInput
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var in componentInput
		if err := json.Unmarshal([]byte(text), &in); err != nil {
			return nil, line, fmt.Errorf("not a readable component: %w", err)
		}
		if err := in.validate(); err != nil {
			return nil, line, err
		}
		out = append(out, in)
	}
	if err := scanner.Err(); err != nil {
		return nil, 0, err
	}
	return out, 0, nil
}

// addBulk adds the components in from, asking once whether a bulk hand
// addition is verified. A scan import never comes here and is never asked.
func addBulk(cmd *cobra.Command, s *store.Store, from string) error {
	inputs, line, err := readComponentInputs(from)
	if err != nil {
		return report(cmd, from, line, "readable", "%v", err)
	}
	if len(inputs) == 0 {
		return cli.Usagef("%s names no components", from)
	}
	mode := ""
	switch {
	case cmd.Flags().Changed("verified") && cmd.Flags().Changed("unverified"):
		return cli.Usagef("--verified and --unverified cannot both be given")
	case cmd.Flags().Changed("verified"):
		mode = "verified"
	case cmd.Flags().Changed("unverified"):
		mode = "unverified"
	}
	if mode == "" {
		if len(inputs) == 1 {
			mode = "verified"
		} else if cli.IsTerminal(cmd.InOrStdin()) && cli.IsTerminal(cmd.ErrOrStderr()) {
			verified, proceed := askBulk(len(inputs), cmd.InOrStdin(), cmd.ErrOrStderr())
			if !proceed {
				return cli.Exit(cli.ExitProblems, errors.New("no components added"))
			}
			if verified {
				mode = "verified"
			} else {
				mode = "unverified"
			}
		} else {
			return cli.Usagef("needs --verified or --unverified when there is no terminal to ask on")
		}
	}

	seen := time.Now().UTC().Format("2006-01-02")
	now := time.Now().UTC().Format(time.RFC3339)
	var changed []*model.Record
	for i, in := range inputs {
		c := &model.Record{
			Kind: model.KindComponent, SchemaVersion: model.SchemaVersion,
			Type: in.Type, AssetID: in.AssetID, ServiceID: in.ServiceID,
			Path: in.Path, Port: in.Port, Protocol: in.Protocol, Notes: in.Notes,
			Verification: &model.Verification{State: "unverified"},
		}
		c.ID = s.IDs().Next(model.KindComponent)
		if err := c.Validate(); err != nil {
			return report(cmd, from, i+1, "readable", "%v", err)
		}
		if err := s.Add(c); err != nil {
			return report(cmd, from, i+1, "write", "%v", err)
		}
		identity := *in.Identity
		identity.AssetID = c.AssetID
		identity.ServiceID = c.ServiceID
		o := &model.Record{
			Kind: model.KindObservation, SchemaVersion: model.SchemaVersion,
			Source: &model.Source{Type: "manual"}, Seen: seen,
			AssetID: c.AssetID, ServiceID: c.ServiceID, ComponentID: c.ID,
			Identity: &identity,
		}
		if err := s.Add(o); err != nil {
			return report(cmd, from, i+1, "write", "%v", err)
		}
		if mode == "verified" {
			projection := model.Project(c, s.Records())
			c.Verification = &model.Verification{
				State: "verified", At: now, Note: "added by hand", Identity: &projection.Identity,
			}
			if err := s.Put(c); err != nil {
				return report(cmd, from, i+1, "write", "%v", err)
			}
		}
		changed = append(changed, c)
	}
	return finish(cmd, s, changed...)
}

// askBulk asks once whether a bulk hand addition is verified. End of input
// before an answer adds nothing, as Ctrl-C does.
func askBulk(n int, in io.Reader, out io.Writer) (verified, proceed bool) {
	fmt.Fprintf(out, "Add %d items as verified? [y/n] ", n)
	answer, err := bufio.NewReader(in).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer == "" && err != nil {
		return false, false
	}
	return answer == "y" || answer == "yes", true
}
