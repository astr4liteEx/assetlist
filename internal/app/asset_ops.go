package app

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/astr4liteEx/chainkit/cli"
	"github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/assetlist/internal/model"
)

// assetMergeCommand merges the evidence and decisions of one asset into
// another. The source asset disappears; its sightings and components move.
func assetMergeCommand() *cobra.Command {
	cmd := command("merge <source>", "Merge one asset into another and keep the target",
		"assetlist asset merge A-002 --into A-001", record.RoleSink)
	cmd.Args = cobra.ExactArgs(1)
	cmd.Flags().String("into", "", "The asset to keep (required)")
	addRevisionPairs(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		into := flag(cmd, "into")
		if into == "" {
			return cli.Usagef("merge needs --into naming the asset to keep")
		}
		s, err := open(cmd)
		if err != nil {
			return err
		}
		source := s.Get(model.KindAsset, args[0])
		if source == nil {
			return report(cmd, s.Path, 0, "exists", "there is no asset %s", args[0])
		}
		target := s.Get(model.KindAsset, into)
		if target == nil {
			return report(cmd, s.Path, 0, "exists", "there is no asset %s", into)
		}
		if source.ID == target.ID {
			return cli.Usagef("merge needs two different assets")
		}
		if err := checkRevisionPairs(cmd, s); err != nil {
			return err
		}

		next := target.Clone()
		mergeAssetFields(next, source)
		if err := s.Put(next); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}

		// Services with the same port and protocol on the target are the same
		// service; a moved service keeps its ID when its place is free.
		byPlace := map[string]*model.Record{}
		for _, r := range s.Records() {
			if r.Kind == model.KindService && r.AssetID == target.ID {
				byPlace[servicePlace(r)] = r
			}
		}
		serviceMap := map[string]string{}
		var mergedServices, changedServices []*model.Record
		for _, r := range s.Records() {
			if r.Kind != model.KindService || r.AssetID != source.ID {
				continue
			}
			if existing := byPlace[servicePlace(r)]; existing != nil {
				serviceMap[r.ID] = existing.ID
				mergedServices = append(mergedServices, r)
				if mergedServiceFields(existing, r) {
					if err := s.Put(existing); err != nil {
						return report(cmd, s.Path, 0, "write", "%v", err)
					}
					changedServices = append(changedServices, existing)
				}
				continue
			}
			moved := r.Clone()
			moved.AssetID = target.ID
			if err := s.Put(moved); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			serviceMap[r.ID] = moved.ID
			byPlace[servicePlace(moved)] = moved
			changedServices = append(changedServices, moved)
		}

		movedComponents := map[string]bool{}
		var components []*model.Record
		for _, r := range s.Records() {
			if r.Kind != model.KindComponent || r.AssetID != source.ID {
				continue
			}
			c := r.Clone()
			c.AssetID = target.ID
			if mapped := serviceMap[c.ServiceID]; mapped != "" {
				c.ServiceID = mapped
			}
			if err := s.Put(c); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			movedComponents[c.ID] = true
			components = append(components, c)
		}

		var observations []*model.Record
		for _, r := range s.Records() {
			if r.Kind != model.KindObservation {
				continue
			}
			if !movedComponents[r.ComponentID] && r.AssetID != source.ID && serviceMap[r.ServiceID] == "" {
				continue
			}
			o := r.Clone()
			if movedComponents[o.ComponentID] || o.AssetID == source.ID {
				o.AssetID = target.ID
			}
			if mapped := serviceMap[o.ServiceID]; mapped != "" {
				o.ServiceID = mapped
			}
			if err := s.Retarget(o); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			observations = append(observations, o)
		}

		// Every living reference has moved, so the merged-away services and
		// the source asset can go. Frozen identities and assessments stay as
		// the history of what was decided or seen.
		for _, r := range mergedServices {
			if err := s.Remove(model.KindService, r.ID); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
		}
		if err := s.Remove(model.KindAsset, source.ID); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}

		changed := append([]*model.Record{next}, components...)
		changed = append(changed, changedServices...)
		changed = append(changed, observations...)
		return finish(cmd, s, orderedChanged(changed)...)
	}
	return cmd
}

// assetSplitCommand moves components, their sightings and the services that
// only serve them from one asset to a new one.
func assetSplitCommand() *cobra.Command {
	cmd := command("split <asset> <component>...", "Move components to a new asset",
		"assetlist asset split A-001 C-002 C-003 --hostname web02.example.test",
		record.RoleSink)
	cmd.Args = cobra.MinimumNArgs(2)
	addAssetFlags(cmd)
	addRevisionPairs(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		s, err := open(cmd)
		if err != nil {
			return err
		}
		source := s.Get(model.KindAsset, args[0])
		if source == nil {
			return report(cmd, s.Path, 0, "exists", "there is no asset %s", args[0])
		}
		var components []*model.Record
		moved := map[string]bool{}
		for _, id := range args[1:] {
			c := s.Get(model.KindComponent, id)
			if c == nil {
				return report(cmd, s.Path, 0, "exists", "there is no component %s", id)
			}
			if c.AssetID != source.ID {
				return report(cmd, s.Path, 0, "place", "%s is on %s, not %s", id, c.AssetID, source.ID)
			}
			if moved[id] {
				continue
			}
			moved[id] = true
			components = append(components, c)
		}
		slices.SortFunc(components, func(a, b *model.Record) int {
			return strings.Compare(a.ID, b.ID)
		})
		if err := checkRevisionPairs(cmd, s); err != nil {
			return err
		}

		next := assetFromFlags(cmd)
		next.ID = s.IDs().Next(model.KindAsset)
		if err := next.Validate(); err != nil {
			return cli.Usagef("the new asset needs a name: %v", err)
		}
		if err := s.Add(next); err != nil {
			return report(cmd, s.Path, 0, "write", "%v", err)
		}

		// A service moves when nobody stays behind; otherwise it is copied
		// for the components that leave, so both assets keep their evidence.
		stays := map[string]bool{}
		for _, r := range s.Records() {
			switch {
			case r.Kind == model.KindComponent && !moved[r.ID] && r.ServiceID != "":
				stays[r.ServiceID] = true
			case r.Kind == model.KindObservation && !moved[r.ComponentID] && r.ServiceID != "":
				stays[r.ServiceID] = true
			}
		}
		serviceMap := map[string]string{}
		movedServices := map[string]bool{}
		var changedServices []*model.Record
		for _, c := range components {
			if c.ServiceID == "" {
				continue
			}
			if _, planned := serviceMap[c.ServiceID]; planned {
				continue
			}
			service := s.Get(model.KindService, c.ServiceID)
			if service == nil {
				return report(cmd, s.Path, 0, "write", "%s has no service %s", c.ID, c.ServiceID)
			}
			if stays[service.ID] {
				copyOf := service.Clone()
				copyOf.ID = ""
				copyOf.AssetID = next.ID
				if err := s.Add(copyOf); err != nil {
					return report(cmd, s.Path, 0, "write", "%v", err)
				}
				serviceMap[service.ID] = copyOf.ID
				changedServices = append(changedServices, copyOf)
				continue
			}
			movedService := service.Clone()
			movedService.AssetID = next.ID
			if err := s.Put(movedService); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			serviceMap[service.ID] = movedService.ID
			movedServices[movedService.ID] = true
			changedServices = append(changedServices, movedService)
		}

		for _, r := range components {
			c := r.Clone()
			c.AssetID = next.ID
			if mapped := serviceMap[c.ServiceID]; mapped != "" {
				c.ServiceID = mapped
			}
			if err := s.Put(c); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
		}

		var observations []*model.Record
		for _, r := range s.Records() {
			if r.Kind != model.KindObservation {
				continue
			}
			if !moved[r.ComponentID] && !movedServices[r.ServiceID] {
				continue
			}
			o := r.Clone()
			o.AssetID = next.ID
			if mapped := serviceMap[o.ServiceID]; mapped != "" {
				o.ServiceID = mapped
			}
			if err := s.Retarget(o); err != nil {
				return report(cmd, s.Path, 0, "write", "%v", err)
			}
			observations = append(observations, o)
		}

		changed := append([]*model.Record{next}, components...)
		changed = append(changed, changedServices...)
		changed = append(changed, observations...)
		return finish(cmd, s, orderedChanged(changed)...)
	}
	return cmd
}

// addAssetFlags gives split the same evidence flags as asset add.
func addAssetFlags(cmd *cobra.Command) {
	cmd.Flags().String("hostname", "", "The asset's best name")
	cmd.Flags().StringArray("alias", nil, "Another name for it")
	cmd.Flags().StringArray("ip", nil, "An IP address")
	cmd.Flags().StringArray("mac", nil, "A MAC address")
	cmd.Flags().String("site", "", "Where it is")
	cmd.Flags().String("type", "", "What it is: server, workstation, network-device, printer, mobile, embedded, other")
	cmd.Flags().String("notes", "", "Anything worth keeping")
}

// assetFromFlags reads the evidence for a new asset.
func assetFromFlags(cmd *cobra.Command) *model.Record {
	r := &model.Record{
		Kind: model.KindAsset, SchemaVersion: model.SchemaVersion,
		Hostname: flag(cmd, "hostname"), Site: flag(cmd, "site"),
		Type: flag(cmd, "type"), Notes: flag(cmd, "notes"),
	}
	r.Aliases, _ = cmd.Flags().GetStringArray("alias")
	r.IPs, _ = cmd.Flags().GetStringArray("ip")
	r.MACs, _ = cmd.Flags().GetStringArray("mac")
	return r
}

// mergeAssetFields keeps the target's hand-written values and fills its gaps
// from the source. The source hostname stays an alias, and a target without
// an address keeps the source's.
func mergeAssetFields(into, from *model.Record) {
	if into.Hostname == "" {
		into.Hostname = from.Hostname
	} else if from.Hostname != "" && from.Hostname != into.Hostname {
		into.Aliases = appendUnique(into.Aliases, from.Hostname)
	}
	into.Aliases = appendUnique(into.Aliases, from.Aliases...)
	into.IPs = appendUnique(into.IPs, from.IPs...)
	into.MACs = appendUnique(into.MACs, from.MACs...)
	into.Scope = mergeScopeEntries(into.Scope, from.Scope)
	if into.Site == "" {
		into.Site = from.Site
	}
	if into.Type == "" {
		into.Type = from.Type
	}
	if into.Notes == "" {
		into.Notes = from.Notes
	}
	for name, value := range from.Extra {
		if _, ok := into.Extra[name]; !ok {
			if into.Extra == nil {
				into.Extra = map[string]jsontext.Value{}
			}
			into.Extra[name] = value
		}
	}
}

// mergeScopeEntries unions two assets' scope evidence. A row is the same when
// its source, host, port and protocol are; a newer report of it may update the
// row ID. Stored order is kept for determinism.
func mergeScopeEntries(into, from []model.ScopeEntry) []model.ScopeEntry {
	out := slices.Clone(into)
	for _, entry := range from {
		same := slices.IndexFunc(out, func(e model.ScopeEntry) bool {
			return e.Source == entry.Source && e.Host == entry.Host &&
				e.Port == entry.Port && e.Protocol == entry.Protocol
		})
		if same >= 0 {
			if entry.ID != "" {
				out[same].ID = entry.ID
			}
			continue
		}
		out = append(out, entry)
	}
	return out
}

// mergedServiceFields fills an existing target service from the merged one and
// reports whether anything changed. The target's own values win.
func mergedServiceFields(into, from *model.Record) bool {
	before := *into.Clone()
	if into.Name == "" {
		into.Name = from.Name
	}
	if into.Product == "" {
		into.Product = from.Product
	}
	if into.Version == "" {
		into.Version = from.Version
	}
	if into.Notes == "" {
		into.Notes = from.Notes
	}
	for name, value := range from.Extra {
		if _, ok := into.Extra[name]; !ok {
			if into.Extra == nil {
				into.Extra = map[string]jsontext.Value{}
			}
			into.Extra[name] = value
		}
	}
	b, err := model.Encode(into)
	if err != nil {
		return true
	}
	old, err := model.Encode(&before)
	return err != nil || string(b) != string(old)
}

// appendUnique adds values in order without duplicates or blanks.
func appendUnique(have []string, add ...string) []string {
	for _, value := range add {
		if value == "" || slices.Contains(have, value) {
			continue
		}
		have = append(have, value)
	}
	return have
}

// servicePlace is what makes two services the same place on one asset.
func servicePlace(r *model.Record) string {
	return fmt.Sprintf("%d/%s", r.Port, r.Protocol)
}

// orderedChanged makes the records a command reports deterministic: assets
// first, then components, services and sightings, each by ID.
func orderedChanged(records []*model.Record) []*model.Record {
	rank := map[string]int{
		model.KindAsset: 0, model.KindComponent: 1, model.KindService: 2,
		model.KindObservation: 3, model.KindAssessment: 4, model.KindScan: 5,
	}
	out := slices.Clone(records)
	slices.SortStableFunc(out, func(a, b *model.Record) int {
		if rank[a.Kind] != rank[b.Kind] {
			return rank[a.Kind] - rank[b.Kind]
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}
