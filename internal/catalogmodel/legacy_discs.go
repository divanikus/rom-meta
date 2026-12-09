package catalogmodel

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
)

const legacyDiscHold = "disc fragment without an accepted set"

// LegacyDiscFragment reports unresolved standalone v1 disc evidence.
// An invalid declaration or an explicit owner hold requires separate review.
func (c *Card) LegacyDiscFragment(key string) bool {
	d := c.Game.Discs[key]
	return c.Version == 1 && d != nil && d.Hold == legacyDiscHold
}

func legacyEntryHold(key string, e *Entry) string { return fmt.Sprintf("entry %q: %s", key, e.Hold) }

// A numbered medium without a declaration is inventory. Recognize labels,
// including CD and Roman or alphabetic slots, without guessing a set from them.
var legacyQualifier = regexp.MustCompile(`\(([^()]*)\)|\[([^\[\]]*)\]`)

func legacyDiscFragment(name string) bool { return legacyDiscMarker(name, true) }

func numberedLegacyDisc(name string) bool { return legacyDiscMarker(name, false) }

func legacyDiscMarker(name string, includeRoles bool) bool {
	label := func(s string) bool {
		s = strings.Join(strings.Fields(s), " ")
		switch strings.ToLower(s) {
		case "opening disc", "install disc", "content install disc", "play disc", "game disc", "bonus disc", "movie disc", "trailer disc":
			return includeRoles
		}
		if len(s) > 3 && strings.EqualFold(s[:3], "CD ") {
			s = "Disc " + s[3:]
		}
		_, _, ok := catalogrules.DiscQualifier(s)
		return ok
	}
	if label(name) {
		return true
	}
	for _, match := range legacyQualifier.FindAllStringSubmatch(name, -1) {
		if label(match[1] + match[2]) {
			return true
		}
	}
	return false
}

// Allocate all unchanged set names first. A generated suffix must never take
// another set's key or claim the media directory of a v1 release or variant.
func legacySetKeys(game, sets *yaml.Node, entries map[string]*Entry) (map[string]string, error) {
	reserved := map[string]bool{"base": true}
	for name := range entries {
		reserved[strings.ToLower(name)] = true
	}
	if err := catalogyaml.Mapping(catalogyaml.Value(game, "variants"), func(name string, _ *yaml.Node) error {
		reserved[strings.ToLower(name)] = true
		return nil
	}); err != nil {
		return nil, err
	}
	var names []string
	if err := catalogyaml.Mapping(sets, func(name string, _ *yaml.Node) error {
		names = append(names, name)
		return nil
	}); err != nil {
		return nil, err
	}
	slices.Sort(names)
	keys := make(map[string]string, len(names))
	for _, name := range names {
		if lower := strings.ToLower(name); !reserved[lower] {
			keys[name], reserved[lower] = name, true
		}
	}
	for _, name := range names {
		if _, ok := keys[name]; ok {
			continue
		}
		for i := 2; ; i++ {
			key := fmt.Sprintf("%s (set %d)", name, i)
			if lower := strings.ToLower(key); !reserved[lower] {
				keys[name], reserved[lower] = key, true
				break
			}
		}
	}
	return keys, nil
}

func legacySets(c *Card, game *yaml.Node, base *Edition, entries map[string]*Entry) (map[string]bool, error) {
	v := catalogyaml.Value
	members := map[string]bool{}
	sets := v(game, "disc_sets")
	if sets == nil {
		return members, nil
	}
	keys, err := legacySetKeys(game, sets, entries)
	if err != nil {
		return nil, err
	}
	err = catalogyaml.Mapping(sets, func(name string, node *yaml.Node) error {
		// Inspect each declaration independently. An incomplete set must not
		// turn the known slots into a set of standalone ROMs on a bad import.
		var local []string
		discs := v(node, "discs")
		if discs != nil && discs.Kind == yaml.SequenceNode {
			for _, slot := range discs.Content {
				if catalogyaml.Scalar(v(slot, "card")) != "" {
					continue
				}
				for _, key := range append(catalogyaml.Strings(v(slot, "alternatives")), catalogyaml.Scalar(v(slot, "preferred"))) {
					if entries[key] != nil {
						local = append(local, key)
						members[key] = true
					}
				}
			}
		}
		root := &yaml.Node{Kind: yaml.MappingNode}
		single := &yaml.Node{Kind: yaml.MappingNode}
		_ = catalogyaml.Set(single, name, node)
		_ = catalogyaml.Set(root, "releases", v(game, "releases"))
		_ = catalogyaml.Set(root, "disc_sets", single)
		parsed, err := catalogyaml.DiscSets(root)
		set := &DiscSet{Extra: legacyExtras(node, "discs", "boot")}
		if err == nil {
			for i, d := range parsed[0].Discs {
				raw := discs.Content[i]
				set.Discs = append(set.Discs, Disc{Number: d.Number, Disc: d.Preferred, Card: d.Card, Alternatives: d.Alternatives,
					Label: catalogyaml.Scalar(v(raw, "label")), Role: catalogyaml.Scalar(v(raw, "role")),
					Extra: legacyExtras(raw, "number", "preferred", "card", "alternatives", "label", "role")})
			}
			if boot := v(node, "boot"); boot != nil {
				var n int
				if boot.Tag != "!!int" || boot.Decode(&n) != nil || n < set.Discs[0].Number || n > set.Discs[len(set.Discs)-1].Number {
					err = fmt.Errorf("disc_sets.%s has an invalid boot slot", name)
				} else {
					set.Boot = &n
				}
			}
		}
		if err != nil {
			c.Holds = append(c.Holds, err.Error())
			for _, member := range local {
				entries[member].Hold = err.Error()
			}
			return nil
		}
		key := keys[name]
		rel := &Release{Title: catalogyaml.Scalar(v(node, "title")),
			Regions: catalogyaml.Strings(v(node, "regions")), Languages: catalogyaml.Strings(v(node, "languages")),
			Revision: catalogyaml.Scalar(v(node, "revision")), Status: catalogyaml.Scalar(v(node, "status")),
			DiscSet: set, Extra: legacyMetadata(node)}
		if key == name {
			rel.LegacyKeys = []string{name}
		} else {
			// The old set name is provenance only. An unqualified v1 link
			// still identifies the original release, disc or variant.
			if rel.Extra == nil {
				rel.Extra = Extras{}
			}
			if _, exists := set.Extra["legacy_disc_set_key"]; exists {
				c.Holds = append(c.Holds, fmt.Sprintf("disc_sets.%s: existing legacy_disc_set_key requires review", name))
			}
			rel.Extra["legacy_disc_set_key"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}
		}
		base.Releases[key] = rel
		return nil
	})
	if err != nil {
		return nil, err
	}
	// An invalid declaration does not undo a separate valid use of the same disc.
	for _, rel := range base.Releases {
		for _, slot := range rel.DiscSet.Discs {
			if slot.Card != "" {
				continue
			}
			for _, key := range append([]string{slot.Disc}, slot.Alternatives...) {
				entries[key].Hold = ""
			}
		}
	}
	return members, nil
}

// LegacyDefaultOwners lists the logical releases containing the explicit v1
// default disc on this card, including alternative pressings. A remote slot
// with the same key belongs to a different card.
func (c *Card) LegacyDefaultOwners() []string {
	if c == nil || c.Version != 1 || len(c.Game.Editions) != 1 || c.Game.Editions["base"] == nil {
		return nil
	}
	def := c.Game.Extra["default_release"]
	if def.Kind != yaml.ScalarNode || def.Tag == "!!null" {
		return nil
	}
	return c.LocalDiscOwners(def.Value)
}

// LocalDiscOwners returns sorted release keys across all editions. Preserve
// repeated keys in distinct editions so a new owner cannot go unnoticed.
func (c *Card) LocalDiscOwners(disc string) []string {
	if c == nil || c.Game.Discs[disc] == nil {
		return nil
	}
	var owners []string
	for _, edition := range c.Game.Editions {
		if edition == nil {
			continue
		}
		for key, release := range edition.Releases {
			if ownsLocalDisc(release, disc) {
				owners = append(owners, key)
			}
		}
	}
	slices.Sort(owners)
	return owners
}

func ownsLocalDisc(r *Release, key string) bool {
	return r != nil && r.DiscSet != nil && slices.ContainsFunc(r.DiscSet.Discs, func(slot Disc) bool {
		return slot.Card == "" && (slot.Disc == key || slices.Contains(slot.Alternatives, key))
	})
}

// AmbiguousDefaultError carries the exact choices available after assembly.
type AmbiguousDefaultError struct {
	Disc   string
	Owners []string
}

func (e *AmbiguousDefaultError) Error() string {
	return fmt.Sprintf("default_release: %q matches multiple logical releases %q", e.Disc, e.Owners)
}

func (c *Card) ambiguousDefault() *AmbiguousDefaultError {
	owners := c.LegacyDefaultOwners()
	if len(owners) < 2 {
		return nil
	}
	return &AmbiguousDefaultError{Disc: c.Game.Extra["default_release"].Value, Owners: owners}
}

func legacyDefault(c *Card) {
	base := c.Game.Editions["base"]
	c.Game.DefaultEdition = ""
	base.DefaultRelease = ""
	c.Holds = slices.DeleteFunc(c.Holds, func(reason string) bool { return strings.HasPrefix(reason, "default_release: ") })
	def, explicit := c.Game.Extra["default_release"]
	if !explicit && len(base.Releases) == 0 {
		return
	}
	var selected string
	for key, r := range base.Releases {
		if explicit {
			found := (r.DiscSet == nil && key == def.Value) || ownsLocalDisc(r, def.Value)
			if !found || def.Kind != yaml.ScalarNode || def.Tag == "!!null" {
				continue
			}
		}
		if selected != "" {
			if ambiguity := c.ambiguousDefault(); ambiguity != nil {
				c.Holds = append(c.Holds, ambiguity.Error())
			} else {
				c.Holds = append(c.Holds, fmt.Sprintf("default_release: %q matches multiple logical releases", def.Value))
			}
			return
		}
		selected = key
	}
	if selected == "" {
		c.Holds = append(c.Holds, fmt.Sprintf("default_release: %q has no playable release", def.Value))
		return
	}
	c.Game.DefaultEdition = "base"
	base.DefaultRelease = selected
}

// During validation an unlabelled v1 release can become a companion disc.
// Return the same pointer for repeated references without mutating the view.
func legacyCompanion(c *Card, key string) *Entry {
	if disc := c.Game.Discs[key]; disc != nil {
		return disc
	}
	return c.legacyCandidates[key]
}

// Promote candidates only after validating the complete platform. Rewrite
// projected links while keeping all original v1 evidence and bytes intact.
func resolveLegacyCompanion(c *Card, key string) {
	if c == nil || c.Version != 1 {
		return
	}
	e := legacyCompanion(c, key)
	if e == nil {
		return
	}
	defer preserveCompanionDefault(c, key)
	if e.Hold == legacyDiscHold {
		reason := legacyEntryHold(key, e)
		c.Holds = slices.DeleteFunc(c.Holds, func(s string) bool { return s == reason })
		e.Hold = ""
	}
	if c.legacyCandidates[key] == nil {
		return
	}
	promoteLegacyDisc(c, key, e)
}

// Preserve the raw entry, including fields omitted from the typed release.
// Both legacy companions and explicitly reviewed main discs use this path.
func promoteLegacyDisc(c *Card, key string, e *Entry) {
	c.Game.Discs[key] = e
	delete(c.legacyCandidates, key)
	delete(c.Game.Editions["base"].Releases, key)
	c.remapLegacyLinks(map[string]bool{key: true}, true)
	legacyDefault(c)
}

// A validated external slot may account for the entire legacy card. Its
// physical default remains provenance, never an independent playable choice.
// Do not guess if the card has any other inventory or conflicting evidence.
func preserveCompanionDefault(c *Card, key string) {
	g := &c.Game
	def, ok := g.Extra["default_release"]
	if !ok || def.Kind != yaml.ScalarNode || def.Tag == "!!null" || def.Value != key ||
		len(g.Editions["base"].Releases) != 0 || len(g.Discs) != 1 || g.Discs[key] == nil ||
		len(c.Inventory) != 0 || len(c.Holds) != 1 || !strings.HasPrefix(c.Holds[0], "default_release: ") {
		return
	}
	if _, exists := g.Extra["legacy_default_release"]; exists {
		c.Holds = append(c.Holds, "legacy_default_release: conflicts with companion provenance")
		return
	}
	g.Extra["legacy_default_release"] = def
	delete(g.Extra, "default_release")
	c.Holds = nil
}
