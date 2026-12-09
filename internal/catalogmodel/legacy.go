package catalogmodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
)

// projectLegacy is a read-only compatibility view. It neither chooses an
// edition from title suffixes nor infers new sets. Keep the exact legacy keys
// for technical records, even when those records have no playable release.
func projectLegacy(c *Card, game, fp *yaml.Node) error {
	v := catalogyaml.Value
	base := &Edition{Releases: map[string]*Release{}}
	c.Game = Game{SchemaVersion: 2, Title: catalogyaml.Scalar(v(game, "title")),
		LegacyKeys: []string{c.Folder}, Editions: map[string]*Edition{"base": base}, Discs: map[string]*Entry{},
		Extra: legacyExtras(game, "schema_version", "title", "releases", "variants", "sources")}
	if strings.TrimSpace(c.Game.Title) == "" {
		c.Holds = append(c.Holds, "missing title")
	}
	entries := map[string]*Entry{}
	if err := catalogyaml.Mapping(v(game, "releases"), func(key string, n *yaml.Node) error {
		if n.Kind != yaml.MappingNode || strings.TrimSpace(key) == "" || entries[key] != nil {
			return fmt.Errorf("invalid or duplicate release %q", key)
		}
		a := v(n, "authority")
		if a != nil && a.Kind != yaml.MappingNode {
			return fmt.Errorf("release %q authority must be a mapping", key)
		}
		entries[key] = &Entry{Title: catalogyaml.Scalar(v(n, "title")),
			LegacyKeys: []string{key}, Aliases: catalogyaml.Strings(v(n, "aliases")), Authority: legacyExtras(a),
			Extra: legacyExtras(n, "title", "aliases", "authority")}
		return nil
	}); err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("missing releases")
	}
	members, err := legacySets(c, game, base, entries)
	if err != nil {
		return err
	}
	if err := catalogyaml.Mapping(v(game, "releases"), func(key string, n *yaml.Node) error {
		if members[key] {
			c.Game.Discs[key] = entries[key]
			return nil
		}
		entry := entries[key]
		rel := legacyRelease(entry)
		authority := v(n, "authority")
		source := strings.ToLower(catalogyaml.Scalar(v(authority, "source")))
		original := catalogyaml.Scalar(v(authority, "entry_name"))
		switch {
		case v(n, "mame") != nil || source == "mame":
			rel.MAME = &Special{Extra: legacyExtras(v(n, "mame"))}
		case v(game, "scummvm") != nil || source == "scummvm":
			rel.ScummVM = &Special{Extra: legacyExtras(v(game, "scummvm"))}
		case catalogrules.IsBIOSName(key) || catalogrules.IsBIOSName(original):
			entry.Hold = "BIOS is not an independent game"
			if c.Inventory == nil {
				c.Inventory = map[string]*Entry{}
			}
			c.Inventory[key] = entry
		case legacyDiscFragment(key) || legacyDiscFragment(original) || slices.ContainsFunc(catalogyaml.Strings(v(n, "tags")), legacyDiscFragment):
			entry.Hold = legacyDiscHold
			c.Game.Discs[key] = entry
		default:
			// A set on a different card may be the only disc declaration.
			if c.legacyCandidates == nil {
				c.legacyCandidates = map[string]*Entry{}
			}
			c.legacyCandidates[key] = entry
		}
		if entry.Hold != "" {
			c.Holds = append(c.Holds, legacyEntryHold(key, entry))
			return nil
		}
		base.Releases[key] = rel
		return nil
	}); err != nil {
		return err
	}
	if err := legacyVariants(c, game); err != nil {
		return err
	}
	if err := legacySources(c, game); err != nil {
		return err
	}
	if err := legacyFingerprints(c, game, fp); err != nil {
		return err
	}
	legacyDefault(c)
	return nil
}

// Use the same typed metadata when a reviewed numbered disc becomes an
// ordinary release. Keep all unconsumed values as their original YAML nodes.
func legacyRelease(entry *Entry) *Release {
	extra := maps.Clone(entry.Extra)
	regions, languages := extra["regions"], extra["languages"]
	revision, status := extra["revision"], extra["status"]
	for _, field := range []string{"regions", "languages", "revision", "status", "mame"} {
		delete(extra, field)
	}
	if len(extra) == 0 {
		extra = nil
	}
	return &Release{Title: entry.Title, LegacyKeys: entry.LegacyKeys, Authority: entry.Authority, Aliases: entry.Aliases,
		Regions: catalogyaml.Strings(&regions), Languages: catalogyaml.Strings(&languages), Revision: catalogyaml.Scalar(&revision), Status: catalogyaml.Scalar(&status), Extra: extra}
}

// Unconsumed mapping values keep YAML tags and nested fields. Nodes here
// share immutable syntax with the parsed document, not with catalog files.
func legacyExtras(n *yaml.Node, omit ...string) Extras {
	var extra Extras
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i].Value
		if slices.Contains(omit, key) {
			continue
		}
		if extra == nil {
			extra = Extras{}
		}
		extra[key] = *n.Content[i+1]
	}
	return extra
}

// Legacy overrides apply to the corresponding logical release. A disc's
// fields cannot be copied to its entire set without owner evidence.
func legacyMetadata(n *yaml.Node) Extras {
	var extra Extras
	for _, field := range []string{"description", "developer", "publisher", "genre", "players", "year"} {
		if value := catalogyaml.Value(n, field); value != nil {
			if extra == nil {
				extra = Extras{}
			}
			extra[field] = *value
		}
	}
	return extra
}

// legacyTarget maps an already verified v1 release key. Keep the distinction
// between the original disc and any logical sets that happen to include it.
func legacyTarget(c *Card, key string) Target {
	if c.Game.Discs[key] != nil {
		return Target{Disc: key}
	}
	if c.Inventory[key] != nil {
		return Target{Inventory: key}
	}
	return Target{Edition: "base", Release: key}
}

func legacyVariants(c *Card, game *yaml.Node) error {
	variants, err := catalogyaml.Variants(game)
	if err != nil {
		return err
	}
	if len(variants) == 0 {
		return nil
	}
	c.Game.Variants = map[string]*Variant{}
	for _, old := range variants {
		n := catalogyaml.Value(catalogyaml.Value(game, "variants"), old.Name)
		out := &Variant{LegacyKeys: []string{old.Name}, Title: old.Title, Kind: old.Kind,
			Languages: old.Languages, Version: old.Version,
			Extra: legacyExtras(n, "title", "kind", "based_on", "version", "languages")}
		if old.BasedOn != "" {
			// A named v1 dump identifies the input declaration, never proof
			// that a particular patch was applied to that image.
			if catalogyaml.Value(catalogyaml.Value(game, "releases"), old.BasedOn) != nil {
				t := legacyTarget(c, old.BasedOn)
				out.BasedOn = &Base{Edition: t.Edition, Release: t.Release, Disc: t.Disc, Inventory: t.Inventory}
			} else {
				out.BasedOn = &Base{Variant: old.BasedOn}
			}
		}
		c.Game.Variants[old.Name] = out
	}
	return nil
}

func legacyFingerprints(c *Card, game, fp *yaml.Node) error {
	if fp == nil {
		return nil
	}
	items := catalogyaml.Value(fp, "items")
	if items == nil {
		items = catalogyaml.Value(fp, "roms")
	} else if catalogyaml.Value(fp, "roms") != nil {
		return fmt.Errorf("ambiguous fingerprint lists items and roms")
	}
	c.Fingerprints = Fingerprints{SchemaVersion: 2, Extra: legacyExtras(fp, "schema_version", "items", "roms")}
	owners := map[fingerprintIdentity]fingerprintOwner{}
	return catalogyaml.Sequence(items, func(item *yaml.Node) error {
		release, variant, err := catalogyaml.FingerprintTarget(game, item)
		if err != nil {
			return err
		}
		owner := release
		target := Target{Variant: variant}
		if variant != "" {
			owner = variant
		} else {
			target = legacyTarget(c, release)
		}
		if err := claimFingerprint(owners, catalogyaml.Value(item, "file"), owner, variant != ""); err != nil {
			return fmt.Errorf("legacy fingerprint %d: %w", len(c.Fingerprints.Items), err)
		}
		c.Fingerprints.Items = append(c.Fingerprints.Items, Fingerprint{
			ID:      catalogyaml.Scalar(catalogyaml.Value(item, "id")),
			Edition: target.Edition, Release: target.Release, Disc: target.Disc, Variant: target.Variant, Inventory: target.Inventory,
			Extra: legacyExtras(item, "id", "release", "variant")})
		return nil
	})
}

// Preserve game-wide, explicitly empty and multi-entry scopes as distinct
// claims. Some old providers used [{release: ...}] with extra evidence.
func legacySources(c *Card, game *yaml.Node) error {
	return catalogyaml.Mapping(catalogyaml.Value(game, "sources"), func(name string, n *yaml.Node) error {
		if n.Kind != yaml.MappingNode {
			return fmt.Errorf("source %q must be a mapping", name)
		}
		src := Source{Extra: legacyExtras(n, "matches")}
		err := catalogyaml.Sequence(catalogyaml.Value(n, "matches"), func(node *yaml.Node) error {
			if node.Kind != yaml.MappingNode {
				return fmt.Errorf("source %q match must be a mapping", name)
			}
			m := Match{Extra: legacyExtras(node)}
			var keys []string
			invalid := false
			add := func(n *yaml.Node) {
				if n.Kind == yaml.MappingNode {
					n = catalogyaml.Value(n, "release")
				}
				key := catalogyaml.Scalar(n)
				if n == nil || n.Tag == "!!null" || strings.TrimSpace(key) == "" || catalogyaml.Value(catalogyaml.Value(game, "releases"), key) == nil {
					invalid = true
					return
				}
				if !slices.Contains(keys, key) {
					keys = append(keys, key)
				}
			}
			for _, field := range []string{"release", "releases"} {
				scope := catalogyaml.Value(node, field)
				if scope == nil {
					continue
				}
				m.Scoped = true
				if field == "releases" && scope.Kind == yaml.SequenceNode {
					for _, value := range scope.Content {
						add(value)
					}
				} else if scope.Kind == yaml.ScalarNode {
					add(scope)
				} else {
					invalid = true
				}
			}
			if invalid || m.Scoped && len(keys) == 0 {
				c.Holds = append(c.Holds, fmt.Sprintf("sources.%s.matches[%d]: empty or unresolved release scope", name, len(src.Matches)))
			}
			if m.Scoped {
				m.Targets = make([]Target, len(keys))
				for i, key := range keys {
					m.Targets[i] = legacyTarget(c, key)
				}
			}
			src.Matches = append(src.Matches, m)
			return nil
		})
		if err != nil {
			return err
		}
		if c.Game.Sources == nil {
			c.Game.Sources = map[string]Source{}
		}
		c.Game.Sources[name] = src
		return nil
	})
}
