package catalogfold

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/releasepolicy"
)

// Native partitioning preserves local YAML keys. No title or filename
// inference is involved. Ambiguous owners require an explicit plan.
type nativeSplit struct {
	source *cm.Card
	cards  map[string]*cm.Card
	owners map[cm.Target]string
}

func renderNativeSplit(gameBytes, fpBytes []byte, group SplitGroup, opts SplitOptions) (map[string]splitDocument, int, int, error) {
	c, err := cm.Decode(group.Folder, gameBytes, fpBytes)
	if err != nil {
		return nil, 0, 0, err
	}
	if c.Game.AddonFor != nil {
		return nil, 0, 0, fmt.Errorf("splitting an addon_for card requires explicit ownership review")
	}
	p := nativeSplit{c, map[string]*cm.Card{}, map[cm.Target]string{}}
	count, err := p.partition(group, opts)
	if err != nil {
		return nil, 0, 0, err
	}
	if err = p.payloads(); err != nil {
		return nil, 0, 0, err
	}
	if err = p.sources(group); err != nil {
		return nil, 0, 0, err
	}
	primary := p.cards[c.Folder]
	primary.Fingerprints.Extra = c.Fingerprints.Extra
	if fpBytes != nil {
		primary.Fingerprints.SchemaVersion = 2
	}
	for _, f := range c.Fingerprints.Items {
		owner := p.owners[cm.Target{Edition: f.Edition, Release: f.Release, Disc: f.Disc, Variant: f.Variant}]
		if p.cards[owner] == nil {
			return nil, 0, 0, fmt.Errorf("unowned fingerprint %q", f.ID)
		}
		fp := &p.cards[owner].Fingerprints
		fp.SchemaVersion = 2
		fp.Items = append(fp.Items, f)
	}
	docs := map[string]splitDocument{}
	for _, part := range group.Parts {
		card := p.cards[part.Folder]
		g, fp, err := cm.EncodeV2(card)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("split part %q: %w", part.Folder, err)
		}
		docs[part.Folder] = splitDocument{g, fp}
	}
	return docs, count, len(c.Fingerprints.Items), nil
}

func (p *nativeSplit) partition(group SplitGroup, opts SplitOptions) (int, error) {
	src := p.source.Game
	byName := map[string][]SplitRelease{}
	total := 0
	for ed, e := range src.Editions {
		for key, r := range e.Releases {
			if r.MAME != nil {
				return 0, fmt.Errorf("MAME bindings cannot be split here")
			}
			byName[key] = append(byName[key], SplitRelease{ed, key})
			total++
		}
	}
	assigned := 0
	for _, part := range group.Parts {
		dest := &cm.Card{Version: 2, Folder: part.Folder, Game: cm.Game{SchemaVersion: 2, Title: part.Title, Editions: map[string]*cm.Edition{}, Discs: map[string]*cm.Entry{}, Variants: map[string]*cm.Variant{}, Extra: cm.Extras{}}}
		p.cards[part.Folder] = dest
		g := &dest.Game
		if part.Folder == group.Folder {
			maps.Copy(g.Extra, src.Extra)
			// Restored folders become live identifiers again. Incoming disc
			// references are checked against the complete staged graph.
			for _, alias := range src.LegacyKeys {
				if !slices.ContainsFunc(group.Parts, func(part SplitPart) bool { return part.Folder == alias }) {
					g.LegacyKeys = append(g.LegacyKeys, alias)
				}
			}
		}
		fold := &yaml.Node{Kind: yaml.MappingNode}
		if old, ok := src.Extra["fold"]; ok {
			fold = cloneSplitNode(&old)
		}
		if err := catalogyaml.Set(fold, "content_key", &yaml.Node{Kind: yaml.ScalarNode, Value: part.ContentKey, Style: yaml.DoubleQuotedStyle}); err != nil {
			return 0, err
		}
		g.Extra["fold"] = *fold
		selected := slices.Clone(part.Targets)
		for _, ed := range part.Editions {
			if src.Editions[ed] == nil {
				return 0, fmt.Errorf("unknown edition %q", ed)
			}
			for _, k := range slices.Sorted(maps.Keys(src.Editions[ed].Releases)) {
				selected = append(selected, SplitRelease{ed, k})
			}
		}
		for _, k := range part.Releases {
			if len(byName[k]) != 1 {
				return 0, fmt.Errorf("ambiguous or unknown release %q: specify edition and release in targets", k)
			}
			selected = append(selected, byName[k][0])
		}
		for _, s := range selected {
			e := src.Editions[s.Edition]
			t := cm.Target{Edition: s.Edition, Release: s.Release}
			if e == nil || e.Releases[s.Release] == nil || p.owners[t] != "" {
				return 0, fmt.Errorf("unknown or repeated release %q/%q", s.Edition, s.Release)
			}
			if g.Editions[s.Edition] == nil {
				copy := *e
				copy.Releases = map[string]*cm.Release{}
				g.Editions[s.Edition] = &copy
			}
			g.Editions[s.Edition].Releases[s.Release] = e.Releases[s.Release]
			p.owners[t] = part.Folder
			assigned++
		}
		if len(g.Editions) == 0 {
			return 0, fmt.Errorf("split part %q has no release", part.Folder)
		}
		if g.Editions[src.DefaultEdition] != nil {
			g.DefaultEdition = src.DefaultEdition
		} else if len(g.Editions) == 1 {
			g.DefaultEdition = selected[0].Edition
		}
		for _, ed := range g.Editions {
			if ed.DefaultRelease != "" && ed.Releases[ed.DefaultRelease] == nil {
				ed.DefaultRelease = releasepolicy.Choose(slices.Sorted(maps.Keys(ed.Releases)), opts.RegionPriority, opts.RegionGroups)
			}
		}
		for _, key := range part.Discs {
			t := cm.Target{Disc: key}
			if src.Discs[key] == nil || p.owners[t] != "" {
				return 0, fmt.Errorf("unknown or repeated disc %q", key)
			}
			p.owners[t] = part.Folder
		}
		for _, key := range part.Variants {
			t := cm.Target{Variant: key}
			if src.Variants[key] == nil || p.owners[t] != "" {
				return 0, fmt.Errorf("unknown or repeated variant %q", key)
			}
			p.owners[t] = part.Folder
		}
	}
	if assigned != total {
		return 0, fmt.Errorf("split omits %d releases", total-assigned)
	}
	return total, nil
}

// A shared local disc must have one reviewed owner. Other partitions
// reference it as a companion, subject to the model's first-slot rule.
func (p *nativeSplit) payloads() error {
	src := p.source.Game
	explicit := maps.Clone(p.owners)
	place := func(set *cm.DiscSet, folder string) error {
		if set == nil {
			return nil
		}
		for i := range set.Discs {
			slot := &set.Discs[i]
			if slot.Card != "" {
				continue
			}
			owner := folder
			for _, k := range append([]string{slot.Disc}, slot.Alternatives...) {
				if dest := explicit[cm.Target{Disc: k}]; dest != "" {
					owner = dest
				}
			}
			for _, k := range append([]string{slot.Disc}, slot.Alternatives...) {
				t := cm.Target{Disc: k}
				if p.owners[t] != "" && p.owners[t] != owner {
					return fmt.Errorf("shared disc %q or its alternatives need one explicit owner in discs", k)
				}
				p.owners[t] = owner
			}
			if owner != folder {
				slot.Card = owner
			}
		}
		return nil
	}
	for _, folder := range slices.Sorted(maps.Keys(p.cards)) {
		for _, ed := range p.cards[folder].Game.Editions {
			for _, r := range ed.Releases {
				if err := place(r.DiscSet, folder); err != nil {
					return err
				}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(src.Variants)) {
		// Decode has already rejected cycles. Memoize each resolved ancestry path.
		var chain []string
		owner := p.source.Folder
		for k := key; k != ""; {
			t := cm.Target{Variant: k}
			if p.owners[t] != "" {
				owner = p.owners[t]
				break
			}
			chain = append(chain, k)
			b := src.Variants[k].BasedOn
			if b == nil {
				break
			}
			if b.Variant != "" {
				k = b.Variant
				continue
			}
			if b.Edition != "" && b.Release == "" {
				owner = ""
				for folder, c := range p.cards {
					if c.Game.Editions[b.Edition] != nil {
						if owner != "" {
							return fmt.Errorf("variant %q needs a reviewed owner in variants", k)
						}
						owner = folder
					}
				}
			} else if f := p.owners[cm.Target{Edition: b.Edition, Release: b.Release, Disc: b.Disc}]; f != "" {
				owner = f
			}
			break
		}
		for _, k := range chain {
			p.owners[cm.Target{Variant: k}] = owner
		}
		v := src.Variants[key]
		p.cards[owner].Game.Variants[key] = v
		if err := place(v.DiscSet, owner); err != nil {
			return err
		}
	}
	for k, d := range src.Discs {
		t := cm.Target{Disc: k}
		if p.owners[t] == "" {
			p.owners[t] = p.source.Folder
		}
		p.cards[p.owners[t]].Game.Discs[k] = d
	}
	return nil
}

func (p *nativeSplit) sources(group SplitGroup) error {
	type address struct {
		name  string
		index int
	}
	routes := map[address]string{}
	for _, r := range group.SourceRoutes {
		a := address{r.Source, r.MatchIndex}
		src := p.source.Game.Sources[r.Source]
		if p.cards[r.Folder] == nil || r.MatchIndex < 0 || r.MatchIndex >= len(src.Matches) || routes[a] != "" || len(src.Matches[r.MatchIndex].Targets) != 0 {
			return fmt.Errorf("invalid, duplicate or already scoped source route %q/%d", r.Source, r.MatchIndex)
		}
		routes[a] = r.Folder
	}
	for edition, ed := range p.source.Game.Editions {
		for _, s := range ed.Sources {
			for _, m := range s.Matches {
				for _, t := range m.Targets {
					if t.Disc != "" && p.cards[p.owners[t]].Game.Editions[edition] == nil {
						return fmt.Errorf("disc %q would lose provider evidence from edition %q", t.Disc, edition)
					}
				}
			}
		}
	}
	for folder, c := range p.cards {
		project := func(original map[string]cm.Source, edition string) map[string]cm.Source {
			out := map[string]cm.Source{}
			for name, s := range original {
				selected := cm.Source{Extra: s.Extra}
				for i, m := range s.Matches {
					if len(m.Targets) == 0 {
						dest := routes[address{name, i}]
						if dest == "" {
							dest = group.Folder
						}
						if edition != "" || dest == folder {
							selected.Matches = append(selected.Matches, m)
						}
						continue
					}
					var targets []cm.Target
					for _, t := range m.Targets {
						if p.owners[t] == folder || t.Edition != "" && t.Release == "" && c.Game.Editions[t.Edition] != nil {
							targets = append(targets, t)
						}
					}
					if len(targets) > 0 {
						m.Targets = targets
						selected.Matches = append(selected.Matches, m)
					}
				}
				if len(selected.Matches) > 0 || folder == group.Folder || edition != "" {
					out[name] = selected
				}
			}
			return out
		}
		c.Game.Sources = project(p.source.Game.Sources, "")
		for key, ed := range c.Game.Editions {
			ed.Sources = project(ed.Sources, key)
		}
	}
	return nil
}
