package catalogfold

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/catalogyaml"
)

func unresolvedAddon(cards []*cm.Card) error {
	missing := cm.UnresolvedAddons(cards)
	for _, owner := range slices.Sorted(maps.Keys(missing)) {
		return fmt.Errorf("%s: addon_for requires missing base card %q", owner, missing[owner])
	}
	return nil
}

// An existing portable partial collection can still be edited. A native
// transaction cannot newly strand an add-on or silently turn it into a game.
func checkAddonTransition(before map[string]bool, unresolved map[string]string, after []*cm.Card) error {
	for _, c := range after {
		if wasAddon, ok := before[c.Folder]; ok && wasAddon != (c.Game.AddonFor != nil) {
			return fmt.Errorf("%s: changing addon_for classification requires explicit ownership review", c.Folder)
		}
	}
	for folder, parent := range cm.UnresolvedAddons(after) {
		if unresolved[folder] != parent {
			return fmt.Errorf("%s: change would leave addon_for unresolved: %q", folder, parent)
		}
	}
	return nil
}

// A pure one-to-one folder move preserves both source documents. An edit
// that changes the card at the same time needs an explicit link decision.
// Never infer a move from a title, provider ID, legacy alias or directory order.
func (tx *platformTransaction) retargetAddonRename(files []catalogtxn.Change) (bool, error) {
	var removed, added []string
	for _, f := range files {
		if strings.Contains(f.Path, "/") {
			continue
		}
		if f.Before == nil && f.After.Mode.IsDir() {
			added = append(added, f.Path)
		}
		if f.After == nil && f.Before.Mode.IsDir() {
			removed = append(removed, f.Path)
		}
	}
	if len(removed) != 1 || len(added) != 1 {
		return false, nil
	}
	before, err := cm.ReadNativePlatform(tx.originalPath)
	if err != nil {
		return false, err
	}
	var old *cm.Card
	var affected []string
	for _, c := range before {
		if c.Folder == removed[0] {
			old = c
		}
		if ref := c.Game.AddonFor; ref != nil && ref.Card == removed[0] {
			affected = append(affected, c.Folder)
		}
	}
	if old == nil || len(affected) == 0 {
		return false, nil
	}
	packed, err := catalogfs.PlatformLayout(tx.stagePath)
	if err != nil {
		return false, err
	}
	game, fp, err := catalogfs.ReadCardDocuments(filepath.Join(tx.stagePath, added[0]), packed)
	if err != nil {
		return false, err
	}
	a, b := old.OriginalDocuments()
	if !bytes.Equal(a, game) || !bytes.Equal(b, fp) {
		return false, nil
	}
	changed := false
	for _, folder := range affected {
		file := filepath.Join(tx.stagePath, folder, "game.yaml")
		data, err := catalogfs.ReadFile(file)
		if err != nil {
			return false, err
		}
		doc, err := catalogyaml.Parse(data)
		if err != nil {
			return false, err
		}
		link := catalogyaml.Value(catalogyaml.Value(doc.Root(), "addon_for"), "card")
		if link == nil || link.Value != removed[0] {
			continue
		}
		link.Value = added[0]
		out, err := doc.Marshal()
		if err != nil {
			return false, err
		}
		if err = catalogfs.WriteFile(file, out, 0644); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}
