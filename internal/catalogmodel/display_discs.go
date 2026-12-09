package catalogmodel

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

// DiscMediaOwners maps safe local media directories to the required discs of
// the selected set or exact variant base. Keep bonus art with the extra.
// Do not expand a disc back into other sets that happen to reference it.
// Select a variant's official release separately.
func (g *Game) DiscMediaOwners(edition, release, variant string) map[string]string {
	result := map[string]string{}
	add := func(key string) {
		d := g.Discs[key]
		if d == nil || d.Hold != "" {
			return
		}
		for _, name := range append([]string{key}, d.LegacyKeys...) {
			if owner, ok := g.ResolveTarget(name); ok && owner.Disc == key && g.Editions[name] == nil && cardFolder(name) {
				result[name] = key
			}
		}
	}
	var set *DiscSet
	if variant != "" {
		base, err := g.VariantBase(variant)
		if err != nil || release != "" || base.Edition != edition {
			return nil
		}
		set = g.Variants[variant].DiscSet
		if set == nil && base.Disc != "" {
			add(base.Disc)
		}
	} else if edition == "" && release == "" {
		add(g.companionDisplayDisc())
	} else if e := g.Editions[edition]; e != nil && e.Releases[release] != nil {
		set = e.Releases[release].DiscSet
	}
	if set != nil {
		for _, slot := range set.Discs {
			if !slot.Optional && slot.Card == "" {
				add(slot.Disc)
				for _, key := range slot.Alternatives {
					add(key)
				}
			}
		}
	}
	return result
}

func (g *Game) discRegions(key string) []string {
	d := g.Discs[key]
	if d == nil || d.Hold != "" {
		return nil
	}
	regions := d.Extra["regions"]
	items := []*yaml.Node{&regions}
	if regions.Kind == yaml.SequenceNode {
		items = regions.Content
	}
	for _, n := range items {
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" || strings.TrimSpace(n.Value) == "" {
			return nil
		}
	}
	return catalogyaml.Strings(&regions)
}

// Region order affects artwork preference. Require the same complete list on
// every required member, including alternatives. A companion needs its own card.
func (g *Game) setRegions(set *DiscSet) []string {
	if set == nil || len(set.Discs) == 0 {
		return nil
	}
	var agreed []string
	for _, slot := range set.Discs {
		if slot.Optional {
			continue
		}
		if slot.Card != "" {
			return nil
		}
		for _, key := range append([]string{slot.Disc}, slot.Alternatives...) {
			regions := g.discRegions(key)
			if len(regions) == 0 || agreed != nil && !slices.Equal(agreed, regions) {
				return nil
			}
			agreed = regions
		}
	}
	return agreed
}

// Walk the validated chain from its base. An explicit variant region or its
// own output set takes precedence over the underlying disc, even on conflict.
func (g *Game) displayVariantRegions(variants map[string]*Variant, chain []string, baseDisc string) error {
	regions := g.discRegions(baseDisc)
	for _, key := range slices.Backward(chain) {
		v := g.Variants[key]
		if n, ok := v.Extra["regions"]; ok {
			regions = catalogyaml.Strings(&n)
			continue
		}
		if v.DiscSet != nil {
			regions = g.setRegions(v.DiscSet)
		}
		if len(regions) > 0 {
			var n yaml.Node
			if err := n.Encode(regions); err != nil {
				return err
			}
			projected := *v
			projected.Extra = Extras{}
			maps.Copy(projected.Extra, v.Extra)
			projected.Extra["regions"] = n
			variants[key] = &projected
		}
	}
	return nil
}

// Transfer only display fields. In particular a derivative cannot acquire its
// base disc's provider IDs, authority, hashes or technical properties.
func discDisplayFields(extra Extras) Extras {
	out := Extras{}
	for _, key := range []string{"description", "descriptions", "release_date", "developer", "publisher", "genres", "players", "max_players"} {
		if n, ok := extra[key]; ok {
			out[key] = n
		}
	}
	return out
}

func (g *Game) discDisplaySources(disc, variant string) map[string]Source {
	result := maps.Clone(g.Sources)
	for provider, src := range result {
		var direct, inherited, general []Match
		for _, m := range src.Matches {
			switch {
			case variant != "" && slices.Contains(m.Targets, Target{Variant: variant}):
				direct = append(direct, m)
			case slices.Contains(m.Targets, Target{Disc: disc}):
				fields := discDisplayFields(m.Extra)
				maps.Copy(fields, discDisplayFields(m.TargetEvidence))
				if len(fields) > 0 {
					inherited = append(inherited, Match{Extra: fields})
				}
			case len(m.Targets) == 0:
				general = append(general, m)
			}
		}
		src.Matches = slices.Concat(direct, inherited, general)
		result[provider] = src
	}
	return result
}

// companionDisplayDisc identifies a migrated technical card's former display
// default. This is a local metadata hint only, never a playable selection.
func (g *Game) companionDisplayDisc() string {
	def := g.Extra["legacy_default_release"]
	d := g.Discs[def.Value]
	if len(g.LegacyKeys) == 0 || len(g.Editions) != 0 || len(g.Discs) != 1 ||
		def.Kind != yaml.ScalarNode || def.Tag == "!!null" || d == nil || d.Hold != "" || !slices.Contains(d.LegacyKeys, def.Value) {
		return ""
	}
	return def.Value
}
