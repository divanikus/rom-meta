package catalogmodel

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

// The compatibility view intentionally tolerates malformed optional fields.
// Migration consumes that view and removes the original keys, so check the
// source nodes before an empty projection could erase unrecognized evidence.
// Keep v1's scalar shorthand for lists and numeric revision/version labels.
func (c *Card) checkLegacyProjection() error {
	doc, err := catalogyaml.Parse(c.gameBytes)
	if err != nil {
		return err
	}
	game := doc.Root()
	v := catalogyaml.Value
	// An owner extension in the source must never acquire migration semantics.
	if catalogyaml.Scalar(v(v(game, "migration_review"), "source")) == deferredDiscSource {
		return fmt.Errorf("reserved migration_review source %q", deferredDiscSource)
	}
	if err := projectedFields(game, "game.yaml", []string{"title"}, nil); err != nil {
		return err
	}
	if n := v(game, "scummvm"); n != nil && n.Kind != yaml.MappingNode {
		return fmt.Errorf("game.yaml.scummvm (line %d): expected mapping", n.Line)
	}
	if err := catalogyaml.Mapping(v(game, "releases"), func(name string, n *yaml.Node) error {
		path := "releases." + name
		// Disc entries preserve the rest as opaque YAML, unlike playable releases.
		if c.Game.Discs[name] != nil {
			return projectedFields(n, path, []string{"title"}, []string{"aliases"})
		}
		if m := v(n, "mame"); m != nil && m.Kind != yaml.MappingNode {
			return fmt.Errorf("%s.mame (line %d): expected mapping", path, m.Line)
		}
		return projectedFields(n, path, []string{"title", "revision", "status"}, []string{"aliases", "regions", "languages"})
	}); err != nil {
		return err
	}
	if err := catalogyaml.Mapping(v(game, "variants"), func(name string, n *yaml.Node) error {
		return projectedFields(n, "variants."+name, []string{"title", "version"}, []string{"languages"})
	}); err != nil {
		return err
	}
	if err := catalogyaml.Mapping(v(game, "disc_sets"), func(name string, n *yaml.Node) error {
		path := "disc_sets." + name
		if err := projectedFields(n, path, []string{"title", "revision", "status"}, []string{"regions", "languages"}); err != nil {
			return err
		}
		discs := v(n, "discs")
		if discs == nil || discs.Kind != yaml.SequenceNode {
			return fmt.Errorf("%s.discs: expected sequence", path)
		}
		for i, slot := range discs.Content {
			slotPath := fmt.Sprintf("%s.discs[%d]", path, i)
			if n := v(slot, "optional"); n != nil {
				return fmt.Errorf("%s.optional (line %d): legacy extension conflicts with schema 2", slotPath, n.Line)
			}
			if err := projectedFields(slot, slotPath, []string{"label", "role"}, []string{"alternatives"}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if c.fingerprintBytes == nil {
		return nil
	}
	fp, err := catalogyaml.Parse(c.fingerprintBytes)
	if err != nil {
		return err
	}
	for _, field := range []string{"roms", "items"} {
		if list := v(fp.Root(), field); list != nil {
			for i, item := range list.Content {
				if err := projectedFields(item, fmt.Sprintf("fingerprints.yaml.%s[%d]", field, i), []string{"id", "release", "variant"}, nil); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func projectedFields(node *yaml.Node, path string, scalars, lists []string) error {
	for _, field := range scalars {
		n := catalogyaml.Value(node, field)
		if n != nil && (n.Kind != yaml.ScalarNode || n.Tag == "!!null") {
			return fmt.Errorf("%s.%s (line %d): expected scalar", path, field, n.Line)
		}
	}
	for _, field := range lists {
		n := catalogyaml.Value(node, field)
		if n == nil {
			continue
		}
		items := []*yaml.Node{n}
		if n.Kind == yaml.SequenceNode {
			items = n.Content
		}
		for i, item := range items {
			if item.Kind != yaml.ScalarNode || item.Tag == "!!null" || strings.TrimSpace(item.Value) == "" {
				return fmt.Errorf("%s.%s[%d] (line %d): expected nonempty scalar", path, field, i, item.Line)
			}
		}
	}
	return nil
}
