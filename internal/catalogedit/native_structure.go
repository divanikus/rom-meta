package catalogedit

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	cy "rommeta/internal/catalogyaml"
)

type nativeReleaseID struct {
	edition, name string
}

func (id nativeReleaseID) String() string {
	return fmt.Sprintf("%q/%q", id.edition, id.name)
}

func nativeKey(key string) bool {
	return registerText(key) && key == strings.TrimSpace(key) && key != "__proto__" && key != "prototype" && key != "constructor"
}

func ensureNativeMapping(mapping *yaml.Node, key string) (*yaml.Node, error) {
	added := cy.Value(mapping, key) == nil
	node, err := cy.EnsureMapping(mapping, key)
	if err == nil && added {
		mapping.Content[len(mapping.Content)-2].Tag = "!!str"
	}
	return node, err
}

func prepareNativeEditions(editions *yaml.Node, edits []EditionEdit) ([]string, error) {
	var deleted []string
	seen := map[string]bool{}
	for _, edit := range edits {
		key := edit.Original
		if key == "" {
			key = edit.Name
		}
		if !nativeKey(key) || seen[key] || edit.Name != "" && edit.Name != key {
			return nil, fmt.Errorf("invalid or duplicate edition %q", key)
		}
		seen[key] = true
		node := cy.Value(editions, key)
		if edit.Original == "" {
			if node != nil || edit.Delete {
				return nil, fmt.Errorf("invalid edition addition %q", key)
			}
			var err error
			node, err = ensureNativeMapping(editions, key)
			if err != nil {
				return nil, err
			}
			if _, err := cy.EnsureMapping(node, "releases"); err != nil {
				return nil, err
			}
		} else if node == nil {
			return nil, fmt.Errorf("unknown edition %q", key)
		}
		if edit.Delete {
			deleted = append(deleted, key)
		} else if edit.Title != nil {
			var value any
			if *edit.Title != "" {
				value = *edit.Title
				if err := validRecordValue("title", value); err != nil {
					return nil, err
				}
			}
			if err := patchRegisterNode(node, Patch{"title": value}); err != nil {
				return nil, err
			}
		}
	}
	return deleted, nil
}

func removeNativeEditions(editions *yaml.Node, deleted []string) error {
	for _, key := range deleted {
		ed := cy.Value(editions, key)
		if len(cy.Value(ed, "releases").Content) != 0 {
			return fmt.Errorf("move or delete the remaining releases before deleting edition %q", key)
		}
		if err := cy.Mapping(ed, func(field string, node *yaml.Node) error {
			switch field {
			case "title", "default_release", "releases":
				return nil
			case "sources":
				if len(node.Content) == 0 {
					return nil
				}
			}
			return fmt.Errorf("edition %q still contains %s", key, field)
		}); err != nil {
			return err
		}
		Delete(editions, key)
	}
	return nil
}

type nativeReleaseChange struct {
	edit       ReleaseEdit
	from, to   nativeReleaseID
	old, dest  *yaml.Node
	key, value *yaml.Node
}

// Check all identities before mutating any release. A destination cannot
// replace another identity, even when that identity is edited in the same save.
func planNativeReleases(editions *yaml.Node, edits []ReleaseEdit) ([]nativeReleaseChange, error) {
	seenOld := map[nativeReleaseID]bool{}
	seenDest := map[nativeReleaseID]bool{}
	changes := make([]nativeReleaseChange, 0, len(edits))
	for _, edit := range edits {
		from := nativeReleaseID{edit.OriginalEdition, edit.Original}
		to := nativeReleaseID{edit.Edition, edit.Name}
		if from.edition == "" {
			from.edition = to.edition
		}
		if edit.Replacement != "" || edit.OriginalEdition != "" && from.name == "" ||
			edit.Delete && (from.name == "" || from.edition != to.edition || to.name != "" && from.name != to.name) {
			return nil, fmt.Errorf("invalid release operation")
		}
		dest := cy.Value(cy.Value(editions, to.edition), "releases")
		if dest == nil {
			return nil, fmt.Errorf("choose an existing edition for each release")
		}
		change := nativeReleaseChange{edit: edit, from: from, to: to, dest: dest}
		if from.name != "" {
			change.old = cy.Value(cy.Value(editions, from.edition), "releases")
			change.value = cy.Value(change.old, from.name)
			if change.value == nil || seenOld[from] {
				return nil, fmt.Errorf("unknown or repeated release %s", from)
			}
			seenOld[from] = true
			for i := 0; i < len(change.old.Content); i += 2 {
				if change.old.Content[i].Value == from.name {
					change.key = change.old.Content[i]
					break
				}
			}
			if (edit.Delete || from != to) && cy.Value(change.value, "mame") != nil {
				return nil, fmt.Errorf("release %s has MAME snapshot bindings", from)
			}
		}
		if !edit.Delete {
			if !nativeKey(to.name) || seenDest[to] || from != to && cy.Value(dest, to.name) != nil {
				return nil, fmt.Errorf("invalid or occupied release %s", to)
			}
			seenDest[to] = true
		}
		changes = append(changes, change)
	}
	return changes, nil
}

func editNativeReleases(editions *yaml.Node, changes []nativeReleaseChange, prior *cm.Game) (map[nativeReleaseID]nativeReleaseID, error) {
	moves := map[nativeReleaseID]nativeReleaseID{}
	for _, change := range changes {
		from, to, node := change.from, change.to, change.value
		if change.edit.Delete {
			Delete(change.old, from.name)
			continue
		}
		if node == nil {
			var err error
			node, err = ensureNativeMapping(change.dest, to.name)
			if err != nil {
				return nil, err
			}
		} else if from != to {
			moves[from] = to
			if from.name != to.name {
				old, ok := prior.ResolveTarget(from.name)
				if ok && old == (cm.Target{Edition: from.edition, Release: from.name}) {
					addNativeLegacyKey(node, from.name)
				}
			}
			if change.old != change.dest {
				Delete(change.old, from.name)
				change.dest.Content = append(change.dest.Content, change.key, node)
			}
			change.key.Value = to.name
			if from.edition == to.edition {
				ed := cy.Value(editions, from.edition)
				if def := cy.Value(ed, "default_release"); cy.Scalar(def) == from.name {
					def.Value = to.name
				}
			}
		}
		if err := patchNativeRelease(node, change.edit.Fields, change.edit.SlotOrigins); err != nil {
			return nil, fmt.Errorf("release %s: %w", to, err)
		}
		if date := cy.Scalar(cy.Value(node, "release_date")); date != "" && !validDate(date) {
			return nil, fmt.Errorf("invalid release date for %s", to)
		}
	}
	return moves, nil
}

func addNativeLegacyKey(release *yaml.Node, key string) {
	old := cy.Value(release, "legacy_keys")
	if slices.Contains(cy.Strings(old), key) {
		return
	}
	if old == nil {
		old = cy.StringSequence(nil)
		_ = cy.Set(release, "legacy_keys", old)
	}
	old.Content = append(old.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key})
}

func nativeRef(node *yaml.Node) nativeReleaseID {
	return nativeReleaseID{cy.Scalar(cy.Value(node, "edition")), cy.Scalar(cy.Value(node, "release"))}
}

func rewriteNativeRef(node *yaml.Node, moves map[nativeReleaseID]nativeReleaseID) bool {
	id, ok := moves[nativeRef(node)]
	if ok {
		cy.Value(node, "edition").Value = id.edition
		cy.Value(node, "release").Value = id.name
	}
	return ok
}

// A typed reference follows a changed owner. An old unqualified media/identity
// key cannot start selecting a different pre-existing or newly created record.
func checkNativeReleaseKeys(prior, next *cm.Game, changes []nativeReleaseChange, moves map[nativeReleaseID]nativeReleaseID) error {
	for _, change := range changes {
		if change.from == change.to && !change.edit.Delete {
			continue
		}
		var keys []string
		if change.from.name != "" {
			r := prior.Editions[change.from.edition].Releases[change.from.name]
			keys = append([]string{change.from.name}, r.LegacyKeys...)
		}
		if !change.edit.Delete {
			keys = append(keys, change.to.name)
		}
		for _, key := range keys {
			old, hadOld := prior.ResolveTarget(key)
			if !hadOld {
				continue
			}
			got, exists := next.ResolveTarget(key)
			expected := old
			oldID := nativeReleaseID{old.Edition, old.Release}
			if id, moved := moves[oldID]; moved {
				expected = cm.Target{Edition: id.edition, Release: id.name}
			}
			if oldID == change.from && change.edit.Delete && !exists {
				continue
			}
			if exists && got != expected {
				return fmt.Errorf("release edit would change or obscure the owner of key %q", key)
			}
		}
	}
	return nil
}
