package scummvm

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/taskprogress"
)

type existingGame struct {
	path     string
	contents []byte
	document *catalogyaml.Document
	origins  []*yaml.Node
}

type existingCatalog struct {
	games  map[string]existingGame
	native []*catalogmodel.Card
}

func readExisting(platformPath string, version int, progress taskprogress.Func) (existingCatalog, error) {
	result := existingCatalog{games: map[string]existingGame{}}
	entries, err := os.ReadDir(platformPath)
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	packed, err := catalogfs.PlatformLayout(platformPath)
	if err != nil {
		return result, err
	}
	for i, entry := range entries {
		report(progress, "reading existing cards", i+1, len(entries), entry.Name())
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return result, fmt.Errorf("ScummVM card must not be a symlink: %s", entry.Name())
		}
		if !catalogfs.IsCardDir(platformPath, entry) {
			continue
		}
		dir := filepath.Join(platformPath, entry.Name())
		present, err := hasCardDocuments(dir)
		if err != nil {
			return result, err
		}
		if !present {
			continue
		}
		contents, fingerprints, err := catalogfs.ReadCardDocuments(dir, packed)
		if err != nil {
			return result, fmt.Errorf("%s: %w", dir, err)
		}
		path := filepath.Join(dir, "game.yaml")
		document, err := catalogyaml.Parse(contents)
		if err != nil {
			return result, fmt.Errorf("%s: %w", path, err)
		}
		switch version {
		case 1:
			if err := catalogschema.RequireV1Node(document.Root()); err != nil {
				return result, fmt.Errorf("%s: %w", path, err)
			}
			if err := catalogschema.RequireV1(fingerprints); err != nil {
				return result, fmt.Errorf("%s/fingerprints.yaml: %w", dir, err)
			}
		case 2:
			card, err := catalogmodel.Decode(entry.Name(), contents, fingerprints)
			if err != nil {
				return result, fmt.Errorf("%s: %w", dir, err)
			}
			if card.Version != 2 {
				return result, fmt.Errorf("%s: expected native schema_version 2; found v%d", path, card.Version)
			}
			result.native = append(result.native, card)
		}
		id, origins, err := cardOrigins(document.Root(), version)
		if err != nil {
			return result, fmt.Errorf("%s: %w", path, err)
		}
		if id == "" {
			continue
		}
		if _, ok := result.games[id]; ok {
			return result, fmt.Errorf("duplicate ScummVM ID %s in existing catalog", id)
		}
		result.games[id] = existingGame{path: path, contents: contents, document: document, origins: origins}
	}
	return result, catalogmodel.Validate(result.native)
}

func hasCardDocuments(dir string) (bool, error) {
	for _, name := range []string{"game.yaml", "metadata.zip", "fingerprints.yaml"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			return err == nil, err
		}
	}
	return false, nil
}

// V1 stored the ID on the game. V2 stores it on the release payload and can
// retain the game-level mapping on cards converted from v1.
func cardOrigins(root *yaml.Node, version int) (string, []*yaml.Node, error) {
	var id string
	var origins []*yaml.Node
	record := func(node *yaml.Node, required bool) error {
		if node == nil {
			return nil
		}
		key := catalogyaml.Value(node, "id")
		if key == nil && !required {
			return nil
		}
		value := catalogyaml.Scalar(key)
		if !qualifiedID.MatchString(value) {
			return fmt.Errorf("invalid scummvm.id")
		}
		if id != "" && value != id {
			return fmt.Errorf("conflicting ScummVM IDs %s and %s", id, value)
		}
		id = value
		origins = append(origins, node)
		return nil
	}
	if version == 2 {
		err := catalogyaml.Mapping(catalogyaml.Value(root, "editions"), func(_ string, edition *yaml.Node) error {
			return catalogyaml.Mapping(catalogyaml.Value(edition, "releases"), func(_ string, release *yaml.Node) error {
				return record(catalogyaml.Value(release, "scummvm"), false)
			})
		})
		if err != nil {
			return "", nil, err
		}
	}
	if err := record(catalogyaml.Value(root, "scummvm"), true); err != nil {
		return "", nil, err
	}
	return id, origins, nil
}

func newCard(folder string, version int, game Game, provenance origin) ([]byte, error) {
	key := safeTitle(game.Title)
	node := &yaml.Node{}
	if err := node.Encode(provenance); err != nil {
		return nil, err
	}
	if version == 1 {
		seed := fmt.Sprintf("title: %q\ndefault_release: %q\nreleases:\n  %q:\n    title: %q\n    authority:\n      source: scummvm\n      entry_id: %q\n", game.Title, key, key, game.Title, game.ID)
		doc, err := catalogyaml.Parse([]byte(seed))
		if err != nil {
			return nil, err
		}
		if err := catalogyaml.Set(doc.Root(), "scummvm", node); err != nil {
			return nil, err
		}
		return doc.Marshal()
	}
	extra := catalogmodel.Extras{}
	if err := catalogyaml.Mapping(node, func(key string, value *yaml.Node) error {
		extra[key] = *value
		return nil
	}); err != nil {
		return nil, err
	}
	release := &catalogmodel.Release{
		Title: game.Title,
		Authority: catalogmodel.Extras{
			"source":   {Kind: yaml.ScalarNode, Tag: "!!str", Value: "scummvm"},
			"entry_id": {Kind: yaml.ScalarNode, Tag: "!!str", Value: game.ID},
		},
		ScummVM: &catalogmodel.Special{Extra: extra},
	}
	card := &catalogmodel.Card{Folder: folder, Version: 2, Game: catalogmodel.Game{
		SchemaVersion:  2,
		Title:          game.Title,
		DefaultEdition: "base",
		Editions: map[string]*catalogmodel.Edition{
			"base": {DefaultRelease: key, Releases: map[string]*catalogmodel.Release{key: release}},
		},
	}}
	contents, _, err := catalogmodel.EncodeV2(card)
	return contents, err
}

func updateExistingCard(item existingGame, provenance origin, official bool) ([]byte, error) {
	changed := false
	for _, target := range item.origins {
		var previous origin
		decoded := target.Decode(&previous) == nil
		next := provenance
		// Replaying the same normalized snapshot and version through the file
		// mode preserves official provenance already verified on this mapping.
		if decoded && !official && previous.Version == next.Version && previous.ListSHA256 == next.ListSHA256 {
			next.SourceURL = previous.SourceURL
			next.SourceRevision = previous.SourceRevision
			next.Support = previous.Support
		}
		if decoded && previous == next {
			continue
		}
		node := &yaml.Node{}
		if err := node.Encode(next); err != nil {
			return nil, err
		}
		if err := catalogyaml.Mapping(node, func(key string, value *yaml.Node) error {
			return catalogyaml.Set(target, key, value)
		}); err != nil {
			return nil, err
		}
		changed = true
	}
	if !changed {
		return nil, nil
	}
	root := item.document.Root()
	if catalogyaml.Scalar(catalogyaml.Value(root, "title")) != provenance.ListTitle {
		aliases := catalogyaml.Strings(catalogyaml.Value(root, "aliases"))
		if !slices.Contains(aliases, provenance.ListTitle) {
			if err := catalogyaml.Set(root, "aliases", catalogyaml.StringSequence(append(aliases, provenance.ListTitle))); err != nil {
				return nil, err
			}
		}
	}
	return item.document.Marshal()
}
