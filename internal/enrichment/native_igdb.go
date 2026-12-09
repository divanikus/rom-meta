package enrichment

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gopkg.in/yaml.v3"
	"rommeta/internal/atomicfile"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	cy "rommeta/internal/catalogyaml"
	"rommeta/internal/igdb"
	"rommeta/internal/store"
	"rommeta/internal/taskprogress"
)

type igdbCard struct {
	path    string
	before  []byte
	doc     *cy.Document
	changed bool
}

type igdbView struct {
	card       *igdbCard
	path, name string
	before     []byte
	edition    *yaml.Node
	matches    []*yaml.Node
}

func runNativeIGDB(job Job, o Options, config store.SourcesConfig, progress taskprogress.Func, runner Runner, root string, cards []*cm.Card) (any, error) {
	if job.Source != "igdb" || job.Type != "metadata" || o.RefreshLinks == o.RefreshRelations {
		return nil, fmt.Errorf("select one IGDB metadata maintenance operation")
	}
	reviewed := map[string]map[string]bool{}
	if o.RefreshLinks {
		addresses, err := igdb.NativeLinkReviewAddresses(igdb.ImportOptions{
			DataRoot: o.DataRoot, Platform: o.Platform, LinkReview: o.LinkReview,
			ForceOverwrite: o.ForceOverwrite, Limit: o.Limit,
		})
		if err != nil {
			return nil, err
		}
		for _, address := range addresses {
			if reviewed[address.Game] == nil {
				reviewed[address.Game] = map[string]bool{}
			}
			reviewed[address.Game][address.Edition] = true
		}
	}
	scratch, err := os.MkdirTemp("", "rommeta-igdb-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	o.CatalogRoot = scratch
	platformDir := filepath.Join(scratch, "platforms", o.Platform)
	if err = os.MkdirAll(platformDir, 0700); err != nil {
		return nil, err
	}
	maintenance := &igdb.Maintenance{Links: map[igdb.ReviewAddress]igdb.ReviewTarget{}, RelationNames: map[string]string{}}
	o.igdbMaintenance = maintenance
	var views []igdbView
	var originals []*igdbCard
	addView := func(v igdbView, node *yaml.Node) (string, error) {
		var err error
		v.before, err = yaml.Marshal(node)
		if err != nil {
			return "", err
		}
		dir := filepath.Join(platformDir, fmt.Sprintf("scope-%08d", len(views)))
		if err := os.Mkdir(dir, 0700); err != nil {
			return "", err
		}
		v.path = filepath.Join(dir, "game.yaml")
		if err := os.WriteFile(v.path, v.before, 0600); err != nil {
			return "", err
		}
		views = append(views, v)
		return v.path, nil
	}
	for _, card := range cards {
		game := filepath.ToSlash(filepath.Join("platforms", o.Platform, card.Folder))
		if o.RefreshLinks && reviewed[game] == nil {
			continue
		}
		original := &igdbCard{path: filepath.Join(root, "platforms", o.Platform, card.Folder, "game.yaml")}
		original.before, err = catalogfs.ReadFile(original.path)
		if err != nil {
			return nil, err
		}
		original.doc, err = cy.Parse(original.before)
		if err != nil {
			return nil, err
		}
		originals = append(originals, original)
		raw := original.doc.Root()
		gameMatches := igdbMatches(raw)
		if o.RefreshRelations && o.Edition == "" && len(gameMatches) > 0 {
			path, err := addView(igdbView{card: original, name: game, matches: gameMatches}, relationshipView(gameMatches))
			if err != nil {
				return nil, err
			}
			maintenance.RelationNames[path] = game
		}
		for _, key := range slices.Sorted(maps.Keys(card.Game.Editions)) {
			if o.Edition != "" && o.Edition != key || o.RefreshLinks && !reviewed[game][key] {
				continue
			}
			edition := cy.Value(cy.Value(raw, "editions"), key)
			name := game + " / " + key
			v := igdbView{card: original, name: name, edition: edition}
			if o.RefreshLinks {
				node, inherited, err := igdbLinkView(card, key, edition)
				if err != nil {
					return nil, err
				}
				path, err := addView(v, node)
				if err != nil {
					return nil, err
				}
				maintenance.Links[igdb.ReviewAddress{Game: game, Edition: key}] = igdb.ReviewTarget{ViewPath: path, SourcePath: original.path, InheritedIGDB: inherited}
				continue
			}
			v.matches = append(v.matches, igdbMatches(edition)...)
			releases := cy.Value(edition, "releases")
			for _, release := range slices.Sorted(maps.Keys(card.Game.Editions[key].Releases)) {
				v.matches = append(v.matches, igdbMatches(cy.Value(releases, release))...)
			}
			if o.Edition != "" {
				for _, match := range gameMatches {
					if exclusivelyEdition(match, key) {
						v.matches = append(v.matches, match)
					}
				}
			}
			path, err := addView(v, relationshipView(v.matches))
			if err != nil {
				return nil, err
			}
			maintenance.RelationNames[path] = name
		}
	}
	if o.RefreshRelations && len(views) == 0 && o.Edition != "" {
		return nil, fmt.Errorf("no matching playable edition %q in %s", o.Edition, o.Platform)
	}
	output, err := runner(job, o, config, progress)
	if err != nil || !o.Apply {
		return output, err
	}
	for _, v := range views {
		after, err := os.ReadFile(v.path)
		if err != nil {
			return nil, err
		}
		if bytes.Equal(after, v.before) {
			continue
		}
		doc, err := cy.Parse(after)
		if err == nil {
			if o.RefreshLinks {
				err = v.mergeLinks(doc.Root())
			} else {
				err = v.mergeRelationships(doc.Root())
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", v.name, err)
		}
		v.card.changed = true
	}

	// Verify all inputs before the first write to the staged platform.
	for _, card := range originals {
		if !card.changed {
			continue
		}
		current, err := catalogfs.ReadFile(card.path)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(card.before, current) {
			return nil, fmt.Errorf("%s changed after projection", card.path)
		}
	}
	writes := 0
	for _, card := range originals {
		if !card.changed {
			continue
		}
		data, err := card.doc.Marshal()
		if err != nil {
			return nil, err
		}
		info, err := catalogfs.Stat(card.path)
		if err != nil {
			return nil, err
		}
		if err = atomicfile.WriteFile(card.path, data, info.Mode().Perm()); err != nil {
			return nil, err
		}
		writes++
	}
	if result, ok := output.(igdb.ImportResult); ok {
		result.WrittenFileCount = writes
		output = result
	}
	return output, nil
}

func igdbSource(root *yaml.Node) *yaml.Node {
	return cy.Value(cy.Value(root, "sources"), "igdb")
}

func igdbMatches(root *yaml.Node) []*yaml.Node {
	if list := cy.Value(igdbSource(root), "matches"); list != nil {
		return list.Content
	}
	return nil
}

func exclusivelyEdition(match *yaml.Node, edition string) bool {
	targets := cy.Value(match, "targets")
	if targets == nil || len(targets.Content) == 0 {
		return false
	}
	for _, target := range targets.Content {
		if cy.Scalar(cy.Value(target, "edition")) != edition {
			return false
		}
	}
	return true
}

func relationshipView(matches []*yaml.Node) *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode}
	sources, _ := cy.EnsureMapping(root, "sources")
	igdb, _ := cy.EnsureMapping(sources, "igdb")
	_ = cy.Set(igdb, "matches", &yaml.Node{Kind: yaml.SequenceNode, Content: matches})
	return root
}

func (v igdbView) mergeRelationships(after *yaml.Node) error {
	matches := igdbMatches(after)
	if len(matches) != len(v.matches) {
		return fmt.Errorf("relationship refresh changed the match count")
	}
	for i, match := range matches {
		original := v.matches[i]
		if cy.Scalar(cy.Value(match, "igdb_id")) != cy.Scalar(cy.Value(original, "igdb_id")) {
			return fmt.Errorf("relationship refresh changed an IGDB ID")
		}
		for _, field := range []string{"relationships", "game_type"} {
			if value := cy.Value(match, field); value != nil {
				if err := cy.Set(original, field, value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func igdbLinkView(card *cm.Card, key string, edition *yaml.Node) (*yaml.Node, bool, error) {
	projected, err := cm.Projection(card, key, "")
	if err != nil {
		return nil, false, err
	}
	// The provider must see every visible own ID for the conflict check.
	// Keep the exact writable edition block when there are no other IDs.
	withoutLocal := *card
	withoutLocal.Game.Editions = maps.Clone(card.Game.Editions)
	local := *withoutLocal.Game.Editions[key]
	local.Sources = maps.Clone(local.Sources)
	delete(local.Sources, "igdb")
	withoutLocal.Game.Editions[key] = &local
	inherited, err := cm.Projection(&withoutLocal, key, "")
	if err != nil {
		return nil, false, err
	}
	for _, match := range igdbMatches(inherited) {
		if cy.Scalar(cy.Value(match, "igdb_id")) != "" {
			return projected, true, nil
		}
	}
	sources := cy.Value(projected, "sources")
	source := igdbSource(edition)
	if source == nil {
		source = &yaml.Node{Kind: yaml.MappingNode}
	}
	return projected, false, cy.Set(sources, "igdb", source)
}

func (v igdbView) mergeLinks(after *yaml.Node) error {
	if source := igdbSource(after); source != nil && len(source.Content) != 0 {
		sources, err := cy.EnsureMapping(v.edition, "sources")
		if err != nil {
			return err
		}
		if err = cy.Set(sources, "igdb", source); err != nil {
			return err
		}
	}
	providerRefs := func(root *yaml.Node) *yaml.Node {
		return cy.Value(cy.Value(cy.Value(root, "manual"), "provider_references"), "igdb")
	}
	before, err := cy.Parse(v.before)
	if err != nil {
		return err
	}
	refs := providerRefs(after)
	old := providerRefs(before.Root())
	// Only the appended decision belongs to this edition. The preceding
	// rows may include inherited game decisions that belong in their original block.
	oldCount := 0
	if old != nil {
		oldCount = len(old.Content)
	}
	if refs == nil || len(refs.Content) == oldCount {
		return nil
	}
	if len(refs.Content) != oldCount+1 {
		return fmt.Errorf("link writer returned an unexpected decision count")
	}
	manual, err := cy.EnsureMapping(v.edition, "manual")
	if err != nil {
		return err
	}
	references, err := cy.EnsureMapping(manual, "provider_references")
	if err != nil {
		return err
	}
	local := cy.Value(references, "igdb")
	if local == nil {
		local = &yaml.Node{Kind: yaml.SequenceNode}
		if err := cy.Set(references, "igdb", local); err != nil {
			return err
		}
	}
	if local.Kind != yaml.SequenceNode {
		return fmt.Errorf("edition IGDB references must be a sequence")
	}
	local.Content = append(local.Content, refs.Content[oldCount])
	return nil
}
