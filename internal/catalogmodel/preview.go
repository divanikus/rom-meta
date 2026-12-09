package catalogmodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// EditionPlacement uses exact card and release keys. Migration
// only accepts placements within the existing card.
type EditionPlacement struct {
	From      string   `yaml:"from"`
	Game      string   `yaml:"game"`
	Edition   string   `yaml:"edition"`
	Title     string   `yaml:"title,omitempty"`
	BaseTitle string   `yaml:"base_title,omitempty"`
	Releases  []string `yaml:"releases,omitempty"`
}

// PreviewV2 prepares an independent native card from the resolved v1 view
// returned by ReadPlatform. No disk writes. The caller must Validate the
// complete platform, including held v1 companions, after all placements.
func PreviewV2(c *Card, rows []EditionPlacement) (*Card, error) {
	if c == nil || c.Version != 1 || c.Game.Editions["base"] == nil {
		return nil, fmt.Errorf("expected a v1 card")
	}
	if len(c.Holds) > 0 || len(c.Inventory) > 0 {
		return nil, fmt.Errorf("unresolved v1 records require review")
	}
	if err := c.checkLegacyProjection(); err != nil {
		return nil, fmt.Errorf("v1 fields require review: %w", err)
	}
	next := *c
	next.Version = 2
	g := &next.Game
	g.Extra = maps.Clone(g.Extra)
	delete(g.Extra, "default_release")
	delete(g.Extra, "disc_sets")
	base := *g.Editions["base"]
	base.Releases = maps.Clone(base.Releases)
	g.Editions = map[string]*Edition{}
	if len(base.Releases) > 0 {
		g.Editions["base"] = &base
	}
	sources, err := MigrateSources(c)
	if err != nil {
		return nil, err
	}
	g.Sources = sources
	if len(rows) > 0 {
		if err := next.placeLegacyEditions(rows); err != nil {
			return nil, err
		}
	}
	// No fallback from an old unresolvable default to a different singleton.
	oldEd, oldKey, oldOK := c.Default()
	newEd, newKey, newOK := next.Default()
	if oldOK != newOK || oldKey != newKey || len(rows) == 0 && oldEd != newEd {
		return nil, fmt.Errorf("metadata default would change")
	}
	raw, fp, err := EncodePreview(&next)
	if err != nil {
		return nil, err
	}
	return Decode(c.Folder, raw, fp)
}

// EncodePreview encodes a native projection for migration or replay.
// Return an error on inline field collisions with opaque v1 extensions.
func EncodePreview(c *Card) (game, fp []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			if !strings.Contains(fmt.Sprint(r), "conflicts with struct field") {
				panic(r)
			}
			err = fmt.Errorf("v1 extension conflicts with schema 2: %v", r)
		}
	}()
	return EncodeV2(c)
}

func (c *Card) placeLegacyEditions(rows []EditionPlacement) error {
	g := &c.Game
	owners := map[string]string{}
	for _, p := range rows {
		if p.BaseTitle != "" {
			return fmt.Errorf("base_title is supported only for native edition placement")
		}
		base := g.Editions["base"]
		if p.From != c.Folder || p.Game != c.Folder || !cardFolder(p.Edition) || base == nil || g.Editions[p.Edition] != nil {
			return fmt.Errorf("invalid, cross-card or duplicate placement %q -> %q/%q", p.From, p.Game, p.Edition)
		}
		if _, ok := g.ResolveTarget(p.Edition); ok {
			return fmt.Errorf("edition %q would shadow an existing media key", p.Edition)
		}
		whole := p.Releases == nil
		keys := p.Releases
		if whole {
			keys = slices.Sorted(maps.Keys(base.Releases))
		} else if len(keys) == 0 || len(keys) >= len(base.Releases) {
			return fmt.Errorf("expected a nonempty proper subset of %q", c.Folder)
		}
		ed := &Edition{Title: p.Title, Releases: map[string]*Release{}}
		for _, key := range keys {
			r := base.Releases[key]
			if r == nil || !whole && r.DiscSet != nil {
				return fmt.Errorf("unknown, repeated or composite release %q in split", key)
			}
			ed.Releases[key] = r
			owners[key] = p.Edition
			delete(base.Releases, key)
			if base.DefaultRelease == key {
				base.DefaultRelease = ""
				ed.DefaultRelease = key
				g.DefaultEdition = p.Edition
			}
		}
		if whole {
			delete(g.Editions, "base")
		}
		g.Editions[p.Edition] = ed
	}
	// No variant, disc, authority ID or game-wide observation acquires a
	// release scope just because it has the same spelling.
	c.Fingerprints.Items = slices.Clone(c.Fingerprints.Items)
	for i := range c.Fingerprints.Items {
		f := &c.Fingerprints.Items[i]
		if ed := owners[f.Release]; f.Edition == "base" && ed != "" {
			f.Edition = ed
		}
	}
	g.Variants = maps.Clone(g.Variants)
	for key, v := range g.Variants {
		if b := v.BasedOn; b != nil && b.Edition == "base" && owners[b.Release] != "" {
			copyV, copyB := *v, *b
			copyB.Edition = owners[b.Release]
			copyV.BasedOn = &copyB
			g.Variants[key] = &copyV
		}
	}
	for _, src := range g.Sources {
		for _, m := range src.Matches {
			for i, t := range m.Targets {
				if ed := owners[t.Release]; t.Edition == "base" && ed != "" {
					m.Targets[i].Edition = ed
				}
			}
		}
	}
	return nil
}
