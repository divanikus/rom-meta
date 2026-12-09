package catalogfold

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
)

// The preview may contain only the affected folders. Resolve those from the
// inverse, including deletions, and all other cards from the current platform.
// Never let a still-live folder mask a missing target in the restored result.
func validateReversal(ctx context.Context, platformDir string, cards []string, liveDir string) error {
	affected := make(map[string]string, len(cards))
	restored := make(map[string]*yaml.Node)
	owners := make(map[string]string)
	var links []reversalLink
	for _, card := range cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(platformDir, card)
		if err := ensureGamePath(platformDir, path); err != nil {
			return err
		}
		affected[strings.ToLower(card)] = card
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s: restored card must be a directory", card)
		}
		game, err := reversalYAML(path, "game.yaml")
		if err != nil {
			return fmt.Errorf("%s/game.yaml: %w", card, err)
		}
		if err := checkReversalGame(game, card, owners); err != nil {
			return fmt.Errorf("%s/game.yaml: %w", card, err)
		}
		if err := checkReversalFingerprints(path, game); err != nil {
			return fmt.Errorf("%s/fingerprints.yaml: %w", card, err)
		}
		sets, err := catalogyaml.DiscSets(game)
		if err != nil {
			return fmt.Errorf("%s/game.yaml: %w", card, err)
		}
		for _, set := range sets {
			for _, slot := range set.Discs {
				if slot.Card != "" {
					links = append(links, reversalLink{card, set.Name, slot})
				}
			}
		}
		restored[card] = catalogyaml.Value(game, "releases")
	}

	// Keep only the companions needed by the restored documents. Do not run
	// whole-catalog validation on an unrelated owner's manual edits.
	needed := make(map[string]bool)
	for _, link := range links {
		needed[link.slot.Card] = true
	}
	entries, err := os.ReadDir(liveDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		card := entry.Name()
		if exact, ok := affected[strings.ToLower(card)]; ok {
			if card != exact {
				return fmt.Errorf("%s: case collision with restored card %q", card, exact)
			}
			continue
		}
		if !entry.IsDir() || strings.HasPrefix(card, ".") || catalogrules.IsIgnoredGameFolder(card) {
			continue
		}
		file := filepath.Join(liveDir, card, "game.yaml")
		data, err := readReversalFile(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s/game.yaml: %w", card, err)
		}
		game, err := reversalRoot(data)
		if err != nil {
			// A malformed unrelated manual draft does not own a release.
			// Never guess if a companion declaration cannot be inspected.
			if needed[card] || bytes.Contains(data, []byte("disc_sets")) {
				return fmt.Errorf("%s/game.yaml: %w", card, err)
			}
			continue
		}
		releases := catalogyaml.Value(game, "releases")
		if needed[card] {
			restored[card] = releases
		}
		if releases != nil && releases.Kind == yaml.MappingNode {
			for i := 0; i < len(releases.Content); i += 2 {
				key := releases.Content[i].Value
				if owner, ok := owners[key]; ok {
					return fmt.Errorf("%s/game.yaml: release %q also belongs to %s/game.yaml", owner, key, card)
				}
			}
		}
		// Check only incoming edges into this transaction. A defective set
		// elsewhere on the platform must not hold an independent reversal.
		if err := reversalIncoming(game, card, affected, restored); err != nil {
			return err
		}
	}
	for _, link := range links {
		if err := link.check(restored); err != nil {
			return err
		}
	}
	return ctx.Err()
}

type reversalLink struct {
	owner, set string
	slot       catalogyaml.DiscSetSlot
}

func (link reversalLink) check(releases map[string]*yaml.Node) error {
	target := link.slot.Card
	for _, key := range append([]string{link.slot.Preferred}, link.slot.Alternatives...) {
		if catalogyaml.Value(releases[target], key) == nil {
			return fmt.Errorf("%s/game.yaml: disc_sets.%s slot %d requires release %q on companion %s/game.yaml", link.owner, link.set, link.slot.Number, key, target)
		}
	}
	return nil
}

func reversalIncoming(game *yaml.Node, owner string, affected map[string]string, restored map[string]*yaml.Node) error {
	sets := catalogyaml.Value(game, "disc_sets")
	if sets == nil || sets.Kind != yaml.MappingNode {
		return nil
	}
	return catalogyaml.Mapping(sets, func(name string, set *yaml.Node) error {
		discs := catalogyaml.Value(set, "discs")
		if discs == nil || discs.Kind != yaml.SequenceNode {
			return nil
		}
		for _, node := range discs.Content {
			target := catalogyaml.Scalar(catalogyaml.Value(node, "card"))
			if _, ok := affected[strings.ToLower(target)]; !ok {
				continue
			}
			var slot catalogyaml.DiscSetSlot
			if err := node.Decode(&slot); err != nil {
				return fmt.Errorf("%s/game.yaml: invalid disc_sets.%s reference to %q", owner, name, target)
			}
			if err := (reversalLink{owner, name, slot}).check(restored); err != nil {
				return err
			}
		}
		return nil
	})
}

func readReversalFile(file string) ([]byte, error) {
	info, err := catalogfs.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular catalog document")
	}
	return catalogfs.ReadFile(file)
}

func reversalYAML(path, name string) (*yaml.Node, error) {
	data, err := readReversalFile(filepath.Join(path, name))
	if err != nil {
		return nil, err
	}
	root, err := reversalRoot(data)
	if err != nil {
		return nil, err
	}
	return root, uniqueReversalKeys(root)
}

// yaml.Node decoding preserves duplicate keys. Reject ambiguous references
// instead of silently validating only the first of two conflicting values.
func uniqueReversalKeys(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		return catalogyaml.Mapping(n, func(k string, v *yaml.Node) error {
			if seen[k] {
				return fmt.Errorf("duplicate YAML key %q at line %d", k, v.Line)
			}
			seen[k] = true
			return uniqueReversalKeys(v)
		})
	}
	for _, child := range n.Content {
		if err := uniqueReversalKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func reversalRoot(data []byte) (*yaml.Node, error) {
	doc, err := catalogyaml.Parse(data)
	if err != nil {
		return nil, err
	}
	return literalFoldYAML(doc.Root())
}

func checkReversalGame(game *yaml.Node, card string, owners map[string]string) error {
	if strings.TrimSpace(catalogyaml.Scalar(catalogyaml.Value(game, "title"))) == "" {
		return fmt.Errorf("missing title")
	}
	if v := catalogyaml.Value(game, "schema_version"); v != nil && (v.Tag != "!!int" || v.Value != "1") {
		return fmt.Errorf("unsupported schema_version")
	}
	releases := catalogyaml.Value(game, "releases")
	if releases == nil || len(releases.Content) == 0 {
		return fmt.Errorf("missing releases")
	}
	if err := catalogyaml.Mapping(releases, func(key string, n *yaml.Node) error {
		if strings.TrimSpace(key) == "" || n.Kind != yaml.MappingNode {
			return fmt.Errorf("invalid release %q", key)
		}
		if prev, ok := owners[key]; ok {
			return fmt.Errorf("duplicate release %q owned by %s/game.yaml", key, prev)
		}
		owners[key] = card
		return nil
	}); err != nil {
		return err
	}
	if d := catalogyaml.Value(game, "default_release"); d != nil && catalogyaml.Value(releases, catalogyaml.Scalar(d)) == nil {
		return fmt.Errorf("default_release %q is missing", d.Value)
	}
	if _, err := catalogyaml.Variants(game); err != nil {
		return err
	}
	return catalogyaml.Mapping(catalogyaml.Value(game, "sources"), func(source string, stanza *yaml.Node) error {
		return catalogyaml.Sequence(catalogyaml.Value(stanza, "matches"), func(match *yaml.Node) error {
			check := func(item *yaml.Node) error {
				key := splitSourceRelease(item)
				if catalogyaml.Value(releases, key) == nil {
					return fmt.Errorf("source %q references missing release %q", source, key)
				}
				return nil
			}
			if n := catalogyaml.Value(match, "release"); n != nil {
				if err := check(n); err != nil {
					return err
				}
			}
			list := catalogyaml.Value(match, "releases")
			if list != nil && list.Kind == yaml.ScalarNode {
				return check(list)
			}
			return catalogyaml.Sequence(list, check)
		})
	})
}

func checkReversalFingerprints(path string, game *yaml.Node) error {
	doc, err := reversalYAML(path, "fingerprints.yaml")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	items := catalogyaml.Value(doc, "items")
	if items == nil {
		items = catalogyaml.Value(doc, "roms")
	}
	if items != nil && items.Tag == "!!null" {
		return nil
	}
	return catalogyaml.Sequence(items, func(item *yaml.Node) error {
		_, _, err := catalogyaml.FingerprintTarget(game, item)
		return err
	})
}
