package catalogmodel

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

// VariantBase follows only declared ancestry. Game-only and disc-only bases
// cannot establish the exact pressing or a preferred edition.
func (g *Game) VariantBase(key string) (Target, error) {
	seen := map[string]bool{}
	for key != "" {
		v := g.Variants[key]
		if v == nil || seen[key] {
			return Target{}, fmt.Errorf("unknown or cyclic variant %q", key)
		}
		seen[key] = true
		b := v.BasedOn
		if b == nil {
			return Target{}, nil
		}
		if b.Variant == "" {
			return Target{Edition: b.Edition, Release: b.Release, Disc: b.Disc}, nil
		}
		key = b.Variant
	}
	return Target{}, nil
}

// Projection builds a disposable selection view for one edition. It must
// never be written back. An empty edition deliberately means game scope.
func Projection(c *Card, edition, variant string) (*yaml.Node, error) {
	return projection(c, edition, variant, false)
}

// DisplayProjection adds local disc display hints solely for frontend selection.
// Never use this view to establish provider claims, owner identity or proof.
func DisplayProjection(c *Card, edition, variant string) (*yaml.Node, error) {
	return projection(c, edition, variant, true)
}

func projection(c *Card, edition, variant string, display bool) (*yaml.Node, error) {
	if c == nil || c.Version != 2 {
		return nil, fmt.Errorf("expected a schema 2 card")
	}
	g := &c.Game
	e := g.Editions[edition]
	if edition != "" && e == nil {
		return nil, fmt.Errorf("unknown edition %q", edition)
	}
	var displayDisc string
	if display && edition == "" && variant == "" {
		displayDisc = g.companionDisplayDisc()
	}
	if variant != "" {
		b, err := g.VariantBase(variant)
		if err != nil {
			return nil, err
		}
		if display && b.Disc != "" {
			if d := g.Discs[b.Disc]; d != nil && d.Hold == "" {
				displayDisc = b.Disc
			}
		}
		if b.Edition != edition {
			return nil, fmt.Errorf("variant %q belongs to a different scope", variant)
		}
	}
	view := map[string]any{"title": g.Title}
	for k, n := range g.Extra {
		view[k] = &n
	}
	sources := map[string]Source{}
	// More specific observations precede inherited ones on equal provider rank.
	merge := func(in map[string]Source, release string) error {
		for provider, src := range in {
			out := sources[provider]
			if out.Extra == nil {
				out.Extra = maps.Clone(src.Extra)
			}
			for _, m := range src.Matches {
				keys := []string{}
				if len(m.Targets) == 0 {
					keys = append(keys, release)
				}
				for _, t := range m.Targets {
					switch {
					case t.Variant != "":
						if t.Variant == variant {
							keys = append(keys, "")
						}
					case t.Disc != "":
						if e != nil {
							for _, k := range slices.Sorted(maps.Keys(e.Releases)) {
								if (release == "" || release == k) && withinScope(g, t, edition, k) {
									keys = append(keys, k)
								}
							}
						}
					case t.Edition == edition:
						keys = append(keys, t.Release)
					}
				}
				if slices.Contains(keys, "") {
					keys = []string{""}
				}
				slices.Sort(keys)
				for _, key := range slices.Compact(keys) {
					x := maps.Clone(m.Extra)
					if x == nil {
						x = Extras{}
					}
					if key != "" {
						x["release"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
						if len(m.TargetEvidence) > 0 {
							// The scalar also scopes shared fields for readers that
							// only inspect release. Per-target fields stay nested.
							item := maps.Clone(m.TargetEvidence)
							item["release"] = x["release"]
							var list yaml.Node
							if err := list.Encode([]Extras{item}); err != nil {
								return err
							}
							x["releases"] = list
						}
					}
					out.Matches = append(out.Matches, Match{Extra: x})
				}
			}
			if len(out.Matches) > 0 {
				sources[provider] = out
			}
		}
		return nil
	}
	releases := map[string]*Release{}
	if e != nil {
		for k, n := range e.Extra {
			if gameManual, ok := g.Extra["manual"]; k == "manual" && ok {
				view[k] = projectManual(&gameManual, &n)
			} else {
				view[k] = &n
			}
		}
		if e.Title != "" {
			view["title"] = e.Title
		}
		if e.DefaultRelease != "" {
			view["default_release"] = e.DefaultRelease
		}
		for _, key := range slices.Sorted(maps.Keys(e.Releases)) {
			r := *e.Releases[key]
			if err := merge(r.Sources, key); err != nil {
				return nil, err
			}
			if display && len(r.Regions) == 0 {
				r.Regions = g.setRegions(r.DiscSet)
			}
			r.Sources = nil
			releases[key] = &r
		}
		if err := merge(e.Sources, ""); err != nil {
			return nil, err
		}
	}
	gameSources := g.Sources
	if displayDisc != "" {
		for k, n := range discDisplayFields(g.Discs[displayDisc].Extra) {
			view[k] = &n
		}
		gameSources = g.discDisplaySources(displayDisc, variant)
		if variant == "" {
			view["regions"] = g.discRegions(displayDisc)
		}
	}
	if err := merge(gameSources, ""); err != nil {
		return nil, err
	}
	view["releases"] = releases
	view["sources"] = sources
	// Include exactly the selected chain. Never expose another derivative as
	// an official release or invent a scalar base for a game or disc association.
	variants := map[string]*Variant{}
	var chain []string
	for key := variant; key != ""; {
		v := g.Variants[key]
		variants[key] = v
		if display {
			chain = append(chain, key)
		}
		if v.BasedOn == nil {
			break
		}
		key = v.BasedOn.Variant
	}
	if len(variants) > 0 {
		if display {
			if err := g.displayVariantRegions(variants, chain, displayDisc); err != nil {
				return nil, err
			}
		}
		view["variants"] = variants
	}
	var n yaml.Node
	if err := n.Encode(view); err != nil {
		return nil, err
	}
	return &n, nil
}

// An edition can refine owner metadata without hiding unrelated game overrides.
// IGDB reference decisions inherit by foreign ID, with the edition taking precedence.
func projectManual(game, edition *yaml.Node) *yaml.Node {
	manual := overlayProjectionMapping(game, edition)
	gameRefs := catalogyaml.Value(game, "provider_references")
	editionRefs := catalogyaml.Value(edition, "provider_references")
	if gameRefs == nil || editionRefs == nil || gameRefs.Kind != yaml.MappingNode || editionRefs.Kind != yaml.MappingNode {
		return manual
	}
	refs := overlayProjectionMapping(gameRefs, editionRefs)
	gameIGDB := catalogyaml.Value(gameRefs, "igdb")
	editionIGDB := catalogyaml.Value(editionRefs, "igdb")
	if gameIGDB != nil && editionIGDB != nil && gameIGDB.Kind == yaml.SequenceNode && editionIGDB.Kind == yaml.SequenceNode {
		decisions := *editionIGDB
		decisions.Content = slices.Clone(editionIGDB.Content)
		local := map[int64]bool{}
		fromID := func(entry *yaml.Node) int64 {
			var id int64
			if node := catalogyaml.Value(entry, "from_id"); node != nil {
				_ = node.Decode(&id)
			}
			return id
		}
		for _, entry := range editionIGDB.Content {
			if id := fromID(entry); id > 0 {
				local[id] = true
			}
		}
		for _, entry := range gameIGDB.Content {
			if !local[fromID(entry)] {
				decisions.Content = append(decisions.Content, entry)
			}
		}
		_ = catalogyaml.Set(refs, "igdb", &decisions)
	}
	_ = catalogyaml.Set(manual, "provider_references", refs)
	return manual
}

func overlayProjectionMapping(game, edition *yaml.Node) *yaml.Node {
	if game.Kind != yaml.MappingNode || edition.Kind != yaml.MappingNode {
		return edition
	}
	merged := *game
	merged.Content = slices.Clone(game.Content)
	for i := 0; i < len(edition.Content); i += 2 {
		_ = catalogyaml.Set(&merged, edition.Content[i].Value, edition.Content[i+1])
	}
	return &merged
}

// MediaOwners lists only unambiguous directory names visible from the
// selected edition. Empty owner denotes edition-wide art.
func (g *Game) MediaOwners(edition, variant string) map[string]string {
	result := map[string]string{}
	add := func(key string, t Target, aliases []string) {
		for _, name := range append([]string{key}, aliases...) {
			if owner, ok := g.resolveTarget(name, true); ok && owner == t && cardFolder(name) && g.Editions[name] == nil {
				result[name] = key
			}
		}
	}
	if ed := g.Editions[edition]; ed != nil {
		safe := cardFolder(edition)
		for key, r := range ed.Releases {
			add(key, Target{Edition: edition, Release: key}, r.LegacyKeys)
		}
		for _, e := range g.Editions {
			for k, r := range e.Releases {
				if k == edition || slices.Contains(r.LegacyKeys, edition) {
					safe = false
				}
			}
		}
		for k, v := range g.Variants {
			if k == edition || slices.Contains(v.LegacyKeys, edition) {
				safe = false
			}
		}
		for k, d := range g.Discs {
			if k == edition || slices.Contains(d.LegacyKeys, edition) {
				safe = false
			}
		}
		if safe {
			result[edition] = ""
		}
	}
	for key := variant; key != ""; {
		v := g.Variants[key]
		if v == nil {
			break
		}
		add(key, Target{Variant: key}, v.LegacyKeys)
		if v.BasedOn == nil {
			break
		}
		key = v.BasedOn.Variant
	}
	return result
}

// SelectedVariants reads a validated native projection or a legacy document.
// Only the caller that decoded the original card can select native mode.
// Keep the two namespaces distinct even when a parent variant and an
// official release have exactly the same key.
func SelectedVariants(root *yaml.Node, name string, native bool) ([]string, string, map[string]catalogyaml.Variant, error) {
	byName := map[string]catalogyaml.Variant{}
	if !native {
		chain, base, err := catalogyaml.VariantChain(root, name)
		if err != nil {
			return nil, "", nil, err
		}
		all, err := catalogyaml.Variants(root)
		if err != nil {
			return nil, "", nil, err
		}
		for _, v := range all {
			byName[v.Name] = v
		}
		return chain, base, byName, nil
	}
	var chain []string
	var release string
	nodes := catalogyaml.Value(root, "variants")
	for key := name; key != ""; {
		node := catalogyaml.Value(nodes, key)
		if _, seen := byName[key]; seen || node == nil {
			return nil, "", nil, fmt.Errorf("unknown or cyclic projected variant %q", key)
		}
		field := func(k string) string { return catalogyaml.Scalar(catalogyaml.Value(node, k)) }
		parent := ""
		if base := catalogyaml.Value(node, "based_on"); base != nil {
			parent = catalogyaml.Scalar(catalogyaml.Value(base, "variant"))
			release = catalogyaml.Scalar(catalogyaml.Value(base, "release"))
		}
		v := catalogyaml.Variant{Name: key, Title: field("title"), Kind: field("kind"), BasedOn: parent, Languages: catalogyaml.Strings(catalogyaml.Value(node, "languages")), Group: field("group"), Version: field("version")}
		if parent == "" {
			v.BasedOn = release
		}
		byName[key] = v
		chain = append(chain, key)
		key = parent
	}
	return chain, release, byName, nil
}
