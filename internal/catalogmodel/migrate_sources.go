package catalogmodel

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

// MigrateSources converts a v1 view after companion resolution, before changing
// edition or release keys. Recheck the raw references so a partially resolved
// match cannot silently lose a target. The input remains a readable v1 view.
func MigrateSources(c *Card) (map[string]Source, error) {
	if c == nil || c.Version != 1 {
		return nil, fmt.Errorf("source migration requires a schema 1 card")
	}
	out := maps.Clone(c.Game.Sources)
	for _, provider := range slices.Sorted(maps.Keys(out)) {
		src, err := qualifySource(out[provider], func(name string) Target { return legacyTarget(c, name) })
		if err != nil {
			return nil, fmt.Errorf("sources.%s.%w", provider, err)
		}
		out[provider] = src
	}
	if err := checkSources(&c.Game, out, "", ""); err != nil {
		return nil, err
	}
	return out, nil
}

// ProviderSource qualifies a flat provider response for one native edition.
func ProviderSource(edition string, node *yaml.Node) (Source, error) {
	if !localKey(edition) || node == nil || node.Kind != yaml.MappingNode {
		return Source{}, fmt.Errorf("expected an edition and provider mapping")
	}
	if err := checkTree(node, 0); err != nil {
		return Source{}, err
	}
	src := Source{Extra: legacyExtras(node, "matches")}
	err := catalogyaml.Sequence(catalogyaml.Value(node, "matches"), func(n *yaml.Node) error {
		if n.Kind != yaml.MappingNode {
			return fmt.Errorf("expected a provider match mapping")
		}
		if list := catalogyaml.Value(n, "releases"); list != nil {
			if list.Kind != yaml.SequenceNode || len(list.Content) == 0 {
				return fmt.Errorf("expected nonempty provider release list")
			}
			// A projected observation may name the same owner again for its
			// nested fields. Keep rejecting contradictory provider responses.
			if single := catalogyaml.Value(n, "release"); single != nil {
				for _, item := range list.Content {
					if item.Kind == yaml.MappingNode {
						item = catalogyaml.Value(item, "release")
					}
					if catalogyaml.Scalar(item) != single.Value {
						return fmt.Errorf("conflicting provider scopes")
					}
				}
			}
		}
		src.Matches = append(src.Matches, Match{Extra: legacyExtras(n)})
		return nil
	})
	if err != nil {
		return Source{}, err
	}
	return qualifySource(src, func(name string) Target { return Target{Edition: edition, Release: name} })
}

func qualifySource(src Source, resolve func(string) Target) (Source, error) {
	out := Source{Extra: maps.Clone(src.Extra)}
	for i, m := range src.Matches {
		matches, err := qualifyMatch(m, resolve)
		if err != nil {
			return Source{}, fmt.Errorf("matches[%d]: %w", i, err)
		}
		out.Matches = append(out.Matches, matches...)
	}
	return out, nil
}

func qualifyMatch(m Match, resolve func(string) Target) ([]Match, error) {
	common := maps.Clone(m.Extra)
	single, one := common["release"]
	list, many := common["releases"]
	delete(common, "release")
	delete(common, "releases")
	for key := range common {
		if key == "targets" || key == "target_evidence" || obsolete("Match", key) {
			return nil, fmt.Errorf("unexpected provider field %q", key)
		}
	}
	if !one && !many {
		if m.Scoped || len(m.Targets) > 0 {
			return nil, fmt.Errorf("missing release scope")
		}
		return []Match{{Extra: common}}, nil
	}
	var refs []*yaml.Node
	if one {
		if single.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("expected a scalar release")
		}
		refs = append(refs, &single)
	}
	if many {
		switch list.Kind {
		case yaml.SequenceNode:
			refs = append(refs, list.Content...)
		case yaml.ScalarNode:
			refs = append(refs, &list)
		default:
			return nil, fmt.Errorf("invalid release list")
		}
	}
	if len(refs) == 0 {
		return nil, fmt.Errorf("empty release scope")
	}
	var targets []Target
	evidence := map[Target]Extras{}
	for _, ref := range refs {
		name := ref
		if ref.Kind == yaml.MappingNode {
			name = catalogyaml.Value(ref, "release")
		}
		if name == nil || name.Kind != yaml.ScalarNode || name.Tag != "!!str" || strings.TrimSpace(name.Value) == "" {
			return nil, fmt.Errorf("invalid provider release reference")
		}
		t := resolve(name.Value)
		if !slices.Contains(targets, t) {
			targets = append(targets, t)
		}
		if fields := legacyExtras(ref, "release"); len(fields) > 0 {
			if old := evidence[t]; old != nil {
				// yaml.Node also contains location information. Compare the encoded
				// values, including their scalar tags, without source line numbers.
				a, err := yaml.Marshal(old)
				if err != nil {
					return nil, err
				}
				b, err := yaml.Marshal(fields)
				if err != nil {
					return nil, err
				}
				if !bytes.Equal(a, b) {
					return nil, fmt.Errorf("conflicting evidence for release %q", name.Value)
				}
			}
			evidence[t] = fields
		}
	}
	if m.Scoped && !slices.Equal(m.Targets, targets) {
		return nil, fmt.Errorf("unresolved or changed release scope")
	}
	if len(evidence) == 0 {
		return []Match{{Targets: targets, Extra: common}}, nil
	}
	// Keep shared and per-release observations separate even when their field
	// names overlap. A single target travels with its evidence through renames.
	out := make([]Match, 0, len(targets))
	for _, t := range targets {
		out = append(out, Match{Targets: []Target{t}, TargetEvidence: evidence[t], Extra: maps.Clone(common)})
	}
	return out, nil
}
