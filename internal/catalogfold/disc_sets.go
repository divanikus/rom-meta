package catalogfold

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
)

type discReference struct {
	owner, set string
}

type discReferences struct {
	path     string
	byTarget map[string][]discReference
	addons   map[string][]string
	folders  map[string]bool
	err      error
}

func (refs *discReferences) load() error {
	if refs.byTarget != nil {
		return refs.err
	}
	refs.byTarget = make(map[string][]discReference)
	refs.addons = make(map[string][]string)
	refs.folders = make(map[string]bool)
	refs.err = refs.scan()
	return refs.err
}

func (refs *discReferences) scan() error {
	entries, err := catalogfs.ReadDir(refs.path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		owner := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(owner, ".") || catalogrules.IsIgnoredGameFolder(owner) {
			continue
		}
		path := filepath.Join(refs.path, owner, "game.yaml")
		data, err := catalogfs.ReadFile(path)
		if os.IsNotExist(err) && strings.HasPrefix(owner, "_") {
			continue
		}
		if err != nil {
			return err
		}
		doc, err := catalogyaml.Parse(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		refs.folders[owner] = true
		if parent := catalogyaml.Scalar(catalogyaml.Value(catalogyaml.Value(doc.Root(), "addon_for"), "card")); parent != "" {
			refs.addons[parent] = append(refs.addons[parent], owner)
		}
		// Inspect raw references even in an unrelated declaration with invalid
		// local membership. Removing its target would make that declaration worse.
		err = catalogyaml.Mapping(catalogyaml.Value(doc.Root(), "disc_sets"), func(name string, set *yaml.Node) error {
			return catalogyaml.Sequence(catalogyaml.Value(set, "discs"), func(slot *yaml.Node) error {
				if card := catalogyaml.Scalar(catalogyaml.Value(slot, "card")); card != "" {
					key := strings.ToLower(card)
					refs.byTarget[key] = append(refs.byTarget[key], discReference{owner, name})
				}
				return nil
			})
		})
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

type discReferenceHold struct{ reason string }

func (hold *discReferenceHold) Error() string { return hold.reason }

func preserveDiscReferences(data []byte, games []catalogGame, group *Group) ([]byte, error) {
	group.DiscSetChanges = nil
	platformPath := filepath.Dir(games[0].Path)
	refs := group.discRefs
	if refs == nil || refs.path != platformPath {
		refs = &discReferences{path: platformPath}
	}
	if err := refs.load(); err != nil {
		return nil, err
	}
	members := make(map[string]catalogGame, len(games))
	releaseNodes := make(map[string]*yaml.Node)
	conflictingKeys := make(map[string]bool)
	for _, game := range games {
		members[game.Folder] = game
		err := catalogyaml.Mapping(catalogyaml.Value(game.Document.Root(), "releases"), func(key string, release *yaml.Node) error {
			if previous := releaseNodes[key]; previous != nil && !equalNode(previous, release) {
				conflictingKeys[key] = true
			}
			releaseNodes[key] = release
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, removed := range games[1:] {
		for _, ref := range refs.byTarget[strings.ToLower(removed.Folder)] {
			if _, inside := members[ref.owner]; !inside {
				return nil, &discReferenceHold{fmt.Sprintf("disc set %q on %q references removed card %q; review the companion declaration before folding", ref.set, ref.owner, removed.Folder)}
			}
		}
	}

	doc, err := catalogyaml.Parse(data)
	if err != nil {
		return nil, err
	}
	sets, err := catalogyaml.DiscSets(doc.Root())
	if err != nil {
		return nil, &discReferenceHold{err.Error()}
	}
	for _, set := range sets {
		discs := catalogyaml.Value(catalogyaml.Value(catalogyaml.Value(doc.Root(), "disc_sets"), set.Name), "discs")
		for i, slot := range set.Discs {
			keys := append([]string{slot.Preferred}, slot.Alternatives...)
			target, local := members[slot.Card]
			if slot.Card == "" || local {
				for _, key := range keys {
					if conflictingKeys[key] {
						return nil, &discReferenceHold{fmt.Sprintf("disc set %q slot %d refers to conflicting definitions of release %q", set.Name, slot.Number, key)}
					}
				}
			}
			if slot.Card == "" {
				continue
			}
			if !local {
				if !refs.folders[slot.Card] {
					return nil, &discReferenceHold{fmt.Sprintf("disc set %q slot %d cannot resolve exact companion card %q", set.Name, slot.Number, slot.Card)}
				}
				path := filepath.Join(platformPath, slot.Card)
				if err = ensureGamePath(platformPath, path); err == nil {
					target, err = readGameYAML(catalogGame{Path: path})
				}
				if err != nil {
					return nil, &discReferenceHold{fmt.Sprintf("disc set %q slot %d cannot resolve companion card %q: %v", set.Name, slot.Number, slot.Card, err)}
				}
			}
			releases := catalogyaml.Value(target.Document.Root(), "releases")
			for _, key := range keys {
				if catalogyaml.Value(releases, key) == nil {
					return nil, &discReferenceHold{fmt.Sprintf("disc set %q slot %d references missing release %q on %q", set.Name, slot.Number, key, slot.Card)}
				}
			}
			if local {
				node := discs.Content[i]
				for j := 0; j < len(node.Content); j += 2 {
					if node.Content[j].Value == "card" {
						node.Content = slices.Delete(node.Content, j, j+2)
						break
					}
				}
				group.DiscSetChanges = append(group.DiscSetChanges, fmt.Sprintf("%s slot %d becomes local (from %s)", set.Name, slot.Number, slot.Card))
			}
		}
	}
	if len(group.DiscSetChanges) == 0 {
		return data, nil
	}
	if _, err := catalogyaml.DiscSets(doc.Root()); err != nil {
		return nil, &discReferenceHold{err.Error()}
	}
	return doc.Marshal()
}
