package catalogmodel

import (
	"fmt"
	"slices"
	"strings"
)

// PlaceNativeEditions prepares an independent schema 2 card from exact, reviewed
// release placements. The caller must validate the complete platform and any
// external media pins and directories before publishing it.
func PlaceNativeEditions(c *Card, rows []EditionPlacement) (*Card, error) {
	if c == nil || c.Version != 2 || c.Game.SchemaVersion != 2 || c.Game.Editions["base"] == nil {
		return nil, fmt.Errorf("expected a schema 2 card with a base edition")
	}
	if len(rows) == 0 || len(c.Holds) != 0 || len(c.Inventory) != 0 || c.HasDeferredDiscs() {
		return nil, fmt.Errorf("expected reviewed placements on a resolved card")
	}
	raw, fp, err := EncodePreview(c)
	if err != nil {
		return nil, err
	}
	next, err := Decode(c.Folder, raw, fp)
	if err != nil {
		return nil, err
	}
	g := &next.Game
	base := g.Editions["base"]
	if len(base.Extra) > 0 {
		return nil, fmt.Errorf("base edition extension fields require scope review")
	}
	mediaKeys := editionMediaKeys(g)
	owners := map[string]string{}
	var baseTitle string
	for _, p := range rows {
		if p.From != c.Folder || p.Game != c.Folder || !cardFolder(p.Edition) || !localKey(p.Title) || len(p.Releases) == 0 {
			return nil, fmt.Errorf("invalid placement %q -> %q/%q: expected exact card, edition, title and releases", p.From, p.Game, p.Edition)
		}
		for _, k := range mediaKeys {
			if strings.EqualFold(p.Edition, k) {
				return nil, fmt.Errorf("edition %q would shadow an existing edition or media key %q", p.Edition, k)
			}
		}
		mediaKeys = append(mediaKeys, p.Edition)
		if p.BaseTitle != "" {
			if !localKey(p.BaseTitle) || baseTitle != "" && baseTitle != p.BaseTitle {
				return nil, fmt.Errorf("invalid or conflicting base_title %q", p.BaseTitle)
			}
			baseTitle = p.BaseTitle
		}
		ed := &Edition{Title: p.Title, Releases: map[string]*Release{}}
		for _, key := range p.Releases {
			r := base.Releases[key]
			if r == nil || r.DiscSet != nil || r.MAME != nil || r.ScummVM != nil || r.Other != nil || owners[key] != "" {
				return nil, fmt.Errorf("unknown, repeated, specialized or composite base release %q", key)
			}
			for _, name := range append([]string{key}, r.LegacyKeys...) {
				if t, ok := g.ResolveTarget(name); !ok || t != (Target{Edition: "base", Release: key}) {
					return nil, fmt.Errorf("ambiguous media key %q for base release %q", name, key)
				}
			}
			ed.Releases[key] = r
			owners[key] = p.Edition
		}
		g.Editions[p.Edition] = ed
		for _, key := range p.Releases {
			delete(base.Releases, key)
		}
	}
	if len(base.Releases) == 0 {
		return nil, fmt.Errorf("placements must leave a nonempty base edition")
	}
	if baseTitle != "" {
		base.Title = baseTitle
	}

	oldEd, oldKey, oldOK := c.Default()
	if ed := owners[base.DefaultRelease]; ed != "" {
		g.Editions[ed].DefaultRelease = base.DefaultRelease
		base.DefaultRelease = ""
	}
	if oldOK && oldEd == "base" {
		if ed := owners[oldKey]; ed != "" {
			g.DefaultEdition, oldEd = ed, ed
		} else if g.DefaultEdition == "" {
			g.DefaultEdition = "base"
		}
	}

	if err := rebindNativeEditionSources(g, owners); err != nil {
		return nil, err
	}
	for i := range next.Fingerprints.Items {
		f := &next.Fingerprints.Items[i]
		if f.Edition == "base" {
			if f.Release == "" {
				return nil, fmt.Errorf("edition-wide fingerprint %q requires scope review", f.ID)
			}
			if ed := owners[f.Release]; ed != "" {
				f.Edition = ed
			}
		}
	}
	for key, variant := range g.Variants {
		if b := variant.BasedOn; b != nil && b.Edition == "base" {
			if b.Release == "" {
				return nil, fmt.Errorf("edition-wide ancestry of variant %q requires scope review", key)
			}
			if ed := owners[b.Release]; ed != "" {
				b.Edition = ed
			}
		}
	}
	newEd, newKey, newOK := next.Default()
	if oldOK != newOK || oldOK && (oldEd != newEd || oldKey != newKey) {
		return nil, fmt.Errorf("metadata default would change")
	}
	raw, fp, err = EncodePreview(next)
	if err != nil {
		return nil, err
	}
	return Decode(c.Folder, raw, fp)
}

// Unqualified release/media ownership is retained across the move. Reserve
// all existing names, including ones ResolveTarget cannot resolve uniquely.
func editionMediaKeys(g *Game) []string {
	var keys []string
	for key, edition := range g.Editions {
		keys = append(keys, key)
		for name, release := range edition.Releases {
			keys = append(keys, name)
			keys = append(keys, release.LegacyKeys...)
			keys = append(keys, release.Aliases...)
		}
	}
	for name, disc := range g.Discs {
		keys = append(keys, name)
		keys = append(keys, disc.LegacyKeys...)
		keys = append(keys, disc.Aliases...)
	}
	for name, variant := range g.Variants {
		keys = append(keys, name)
		keys = append(keys, variant.LegacyKeys...)
	}
	slices.Sort(keys)
	return keys
}

func rebindNativeEditionSources(g *Game, owners map[string]string) error {
	rebind := func(sources map[string]Source, baseScope bool) error {
		for provider, source := range sources {
			for _, match := range source.Matches {
				if baseScope && len(match.Targets) == 0 {
					return fmt.Errorf("edition-wide source %q requires scope review", provider)
				}
				for i, t := range match.Targets {
					if t.Edition != "base" {
						continue
					}
					if t.Release == "" {
						return fmt.Errorf("edition-wide source %q requires scope review", provider)
					}
					if ed := owners[t.Release]; ed != "" {
						if baseScope {
							return fmt.Errorf("base edition source %q targets moved release %q", provider, t.Release)
						}
						match.Targets[i].Edition = ed
					}
				}
			}
		}
		return nil
	}
	if err := rebind(g.Sources, false); err != nil {
		return err
	}
	base := g.Editions["base"]
	for provider, source := range base.Sources {
		if len(source.Extra) > 0 || len(source.Matches) == 0 {
			return fmt.Errorf("base edition source %q requires scope review", provider)
		}
	}
	if err := rebind(base.Sources, true); err != nil {
		return err
	}
	for _, edition := range g.Editions {
		for _, release := range edition.Releases {
			if err := rebind(release.Sources, false); err != nil {
				return err
			}
		}
	}
	return nil
}
