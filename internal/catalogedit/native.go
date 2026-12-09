package catalogedit

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"maps"
	"os"
	"path/filepath"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	cy "rommeta/internal/catalogyaml"
	"rommeta/internal/curation"
	"slices"
)

func nativeFields(root *yaml.Node) error {
	check := func(n *yaml.Node) error {
		for _, k := range Fields {
			if field := cy.Value(n, k); field != nil {
				var v any
				if err := field.Decode(&v); err != nil {
					return err
				}
				if err := validRecordValue(k, v); err != nil {
					return fmt.Errorf("%s: %w", k, err)
				}
			}
		}
		return nil
	}
	if err := check(root); err != nil {
		return err
	}
	return cy.Mapping(cy.Value(root, "editions"), func(_ string, e *yaml.Node) error {
		if err := check(e); err != nil {
			return err
		}
		return cy.Mapping(cy.Value(e, "releases"), func(_ string, r *yaml.Node) error { return check(r) })
	})
}

// A valid local pair can still invalidate a companion's disc references.
// Check the complete graph before publishing either document.
func checkNativeDraft(path, folder string, game, fp []byte, registry curation.Registry) error {
	next, err := cm.Decode(folder, game, fp)
	if err != nil {
		return fmt.Errorf("schema_version 2: %w", err)
	}
	cards, err := cm.ReadNativePlatform(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("schema_version 2 platform: %w", err)
	}
	for i, old := range cards {
		if old.Folder != folder {
			continue
		}
		if (old.Game.AddonFor == nil) != (next.Game.AddonFor == nil) {
			return fmt.Errorf("editor cannot convert between a game and an add-on")
		}
		if link := next.Game.AddonFor; link != nil && link.Card != old.Game.AddonFor.Card {
			found := false
			for _, target := range cards {
				if target.Folder == link.Card {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("missing add-on parent %q", link.Card)
			}
		}
		prior := nativeSources(old)
		for source := range nativeSources(next) {
			if curation.IsManual(source) && !registry.Contains(source) && !prior[source] {
				return fmt.Errorf("create a named source before adding %q", source)
			}
		}
		// An owner rename can keep its old media key explicitly. Never silently
		// detach media or assign an ambiguous key to an arbitrary edition.
		entries, err := catalogfs.ReadDir(filepath.Join(path, "media"))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		oldMedia, newMedia := old.Game.MediaDirectories(), next.Game.MediaDirectories()
		for _, entry := range entries {
			if !entry.IsDir() || entry.Name() == "_fold" {
				continue
			}
			name := entry.Name()
			if oldMedia[name] && !newMedia[name] {
				return fmt.Errorf("media key %q would lose its owner, retain it as an unambiguous legacy key", name)
			}
		}
		cards[i] = next
		return cm.Validate(cards)
	}
	return fmt.Errorf("card %q is outside the platform graph", folder)
}

func nativeSources(c *cm.Card) map[string]bool {
	names := map[string]bool{}
	add := func(src map[string]cm.Source) {
		for k := range src {
			names[k] = true
		}
	}
	add(c.Game.Sources)
	for _, ed := range c.Game.Editions {
		add(ed.Sources)
		for _, r := range ed.Releases {
			add(r.Sources)
		}
	}
	return names
}

func inspectNativeRegister(r Register, root *yaml.Node, game, fp []byte) (Register, error) {
	c, err := cm.Decode("", game, fp)
	if err != nil {
		return r, fmt.Errorf("schema_version 2: %w", err)
	}
	r.SchemaVersion = 2
	r.DefaultEdition = c.Game.DefaultEdition
	r.DefaultReleases = map[string]string{}
	r.EditionTitles = map[string]string{}
	r.DiscTitles = nativeDiscTitles(c)
	r.Discs = slices.Sorted(maps.Keys(c.Game.Discs))
	for _, key := range slices.Sorted(maps.Keys(c.Game.Editions)) {
		e := c.Game.Editions[key]
		r.DefaultReleases[key] = e.DefaultRelease
		r.EditionTitles[key] = e.Title
		if key == r.DefaultEdition {
			r.DefaultRelease = e.DefaultRelease
		}
		ed := cy.Value(cy.Value(root, "editions"), key)
		err = cy.Mapping(cy.Value(ed, "releases"), func(name string, node *yaml.Node) error {
			fields, err := recordFields(node, "")
			if err != nil {
				return err
			}
			r.Releases = append(r.Releases, ReleaseRecord{Edition: key, Name: name, Fields: fields})
			return nil
		})
		if err != nil {
			return r, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Game.Variants)) {
		v := c.Game.Variants[name]
		if v.DiscSet != nil {
			r.CompositeVariants = append(r.CompositeVariants, name)
		}
		r.Variants = append(r.Variants, cy.Variant{Name: name, Title: v.Title, Kind: v.Kind, Languages: v.Languages, Version: v.Version})
	}
	_, items, err := fingerprintDocument(fp)
	if err != nil {
		return r, err
	}
	for i, item := range items.Content {
		fields, err := recordFields(item, "")
		if err != nil {
			return r, err
		}
		r.Fingerprints = append(r.Fingerprints, FingerprintRecord{Index: i, Fields: fields})
	}
	return r, nil
}

func setNativeDefault(node *yaml.Node, key, value string) error {
	if node == nil {
		return fmt.Errorf("unknown edition for %s", key)
	}
	if value == "" {
		Delete(node, key)
		return nil
	}
	return cy.Set(node, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
}

func applyNativeRegister(game, fingerprints []byte, doc, fp *cy.Document, items *yaml.Node, patch RegisterPatch) ([]byte, []byte, error) {
	if err := applyDiscEdits(doc.Root(), patch.Discs); err != nil {
		return nil, nil, err
	}
	if patch.DefaultRelease != nil {
		return nil, nil, fmt.Errorf("use edition-scoped default_releases")
	}
	editions := cy.Value(doc.Root(), "editions")
	deleted, err := prepareNativeEditions(editions, patch.Editions)
	if err != nil {
		return nil, nil, err
	}
	changes, err := planNativeReleases(editions, patch.Releases)
	if err != nil {
		return nil, nil, err
	}
	var prior *cm.Card
	var moves map[nativeReleaseID]nativeReleaseID
	if len(changes) != 0 {
		prior, err = cm.Decode("", game, fingerprints)
		if err != nil {
			return nil, nil, fmt.Errorf("schema_version 2: %w", err)
		}
	}
	fingerprintsChanged := len(patch.Fingerprints) > 0
	if prior != nil {
		moves, err = editNativeReleases(editions, changes, &prior.Game)
		if err != nil {
			return nil, nil, err
		}
		if len(moves) > 0 {
			if err := cy.Mapping(cy.Value(doc.Root(), "variants"), func(_ string, variant *yaml.Node) error {
				rewriteNativeRef(cy.Value(variant, "based_on"), moves)
				return nil
			}); err != nil {
				return nil, nil, err
			}
			if err := rewriteNativeSources(doc.Root(), editions, &prior.Game, moves); err != nil {
				return nil, nil, err
			}
			for _, item := range items.Content {
				fingerprintsChanged = rewriteNativeRef(item, moves) || fingerprintsChanged
			}
		}
	}
	if err := removeNativeEditions(editions, deleted); err != nil {
		return nil, nil, err
	}
	if err := applyNativeDefaults(doc.Root(), editions, patch); err != nil {
		return nil, nil, err
	}
	if len(patch.Fingerprints) > 0 {
		if _, err = patchFingerprintItems(items, patch.Fingerprints); err != nil {
			return nil, nil, err
		}
	}
	if fingerprintsChanged {
		if len(fingerprints) == 0 {
			if err = cy.Set(fp.Root(), "schema_version", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "2"}); err != nil {
				return nil, nil, err
			}
		}
		fingerprints, err = fp.Marshal()
		if err != nil {
			return nil, nil, err
		}
	}
	if len(patch.Editions)+len(patch.Releases)+len(patch.Discs) > 0 || patch.DefaultEdition != nil || len(patch.DefaultReleases) > 0 {
		game, err = doc.Marshal()
		if err != nil {
			return nil, nil, err
		}
	}
	if len(fingerprints) == 0 {
		fingerprints = nil
	}
	next, err := cm.Decode("", game, fingerprints)
	if err != nil {
		return nil, nil, fmt.Errorf("schema_version 2: %w", err)
	}
	if prior != nil {
		if err := checkNativeReleaseKeys(&prior.Game, &next.Game, changes, moves); err != nil {
			return nil, nil, err
		}
	}
	return game, fingerprints, nil
}

func applyNativeDefaults(root, editions *yaml.Node, patch RegisterPatch) error {
	if patch.DefaultEdition != nil {
		if err := setNativeDefault(root, "default_edition", *patch.DefaultEdition); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(patch.DefaultReleases)) {
		if err := setNativeDefault(cy.Value(editions, key), "default_release", patch.DefaultReleases[key]); err != nil {
			return err
		}
	}
	return nil
}
