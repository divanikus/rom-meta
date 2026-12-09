package catalogcache

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	cy "rommeta/internal/catalogyaml"
)

// NativeMetadata is stored alongside, never encoded into, unqualified v1 keys.
type NativeMetadata struct {
	AddonFor       string       `json:"addon_for,omitempty"`
	Discs          []string     `json:"discs,omitempty"`
	SchemaVersion  int          `json:"schema_version,omitempty"`
	DefaultEdition string       `json:"default_edition,omitempty"`
	NativeDiscSets []cy.DiscSet `json:"native_disc_sets,omitempty"`
}

func parseCatalogGame(doc *cy.Document, data []byte) (Game, error) {
	root := doc.Root()
	v, err := catalogschema.ExplicitNodeVersion(root)
	if err != nil {
		return Game{}, err
	}
	if v != 2 {
		if err := catalogschema.RequireV1Node(root); err != nil {
			return Game{}, err
		}
		if _, err := cy.Variants(root); err != nil {
			return Game{}, err
		}
		return gameFromDocument(doc), nil
	}
	c, err := cm.Decode("", data, nil)
	if err != nil {
		return Game{}, err
	}
	game := gameFromDocument(doc)
	game.SchemaVersion = 2
	if link := c.Game.AddonFor; link != nil {
		game.AddonFor = link.Card
	}
	addScopedCoverage(&game, &c.Game)
	game.Discs = slices.Sorted(maps.Keys(c.Game.Discs))
	game.DefaultEdition = c.Game.DefaultEdition
	if ed, release, ok := c.Default(); ok {
		game.DefaultEdition, game.DefaultRelease = ed, release
	}
	addSet := func(label string, set *cm.DiscSet) {
		if set == nil {
			return
		}
		d := cy.DiscSet{Name: label, Boot: set.Boot}
		for _, slot := range set.Discs {
			d.Discs = append(d.Discs, cy.DiscSetSlot{Label: slot.Label, Role: slot.Role, Card: slot.Card, Number: slot.Number, Preferred: slot.Disc, Alternatives: slot.Alternatives})
		}
		game.NativeDiscSets = append(game.NativeDiscSets, d)
	}
	_ = cy.Mapping(cy.Value(root, "editions"), func(ed string, e *yaml.Node) error {
		edition := c.Game.Editions[ed]
		return cy.Mapping(cy.Value(e, "releases"), func(name string, node *yaml.Node) error {
			r := releaseFromNode(name, node)
			r.Edition, r.EditionTitle = ed, edition.Title
			r.Title, _ = c.Game.Metadata(ed, name, "title")
			release := edition.Releases[name]
			r.Languages = release.Languages
			game.Releases = append(game.Releases, r)
			addSet(ed+" / "+name, release.DiscSet)
			return nil
		})
	})
	game.Variants = nil
	_ = cy.Mapping(cy.Value(root, "variants"), func(name string, node *yaml.Node) error {
		v := c.Game.Variants[name]
		item := cy.Variant{Name: name, Title: v.Title, Kind: v.Kind, Languages: v.Languages, Version: v.Version, Group: cy.Scalar(cy.Value(node, "group"))}
		if base := v.BasedOn; base != nil {
			item.BasedOn = firstNonEmpty(base.Disc, base.Variant, base.Edition)
			if base.Release != "" {
				item.BasedOn = base.Edition + " / " + base.Release
			}
		}
		game.Variants = append(game.Variants, item)
		addSet("variant / "+name, v.DiscSet)
		return nil
	})
	return game, nil
}

func isFilenameHint(file *yaml.Node) bool {
	return (cm.Fingerprint{Extra: cm.Extras{"file": *file}}).FilenameHint()
}

func readBundleFingerprints(game Game, path string, gameData []byte) ([]Fingerprint, error) {
	fp, err := catalogfs.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if game.SchemaVersion != 2 {
		if err := catalogschema.RequireV1(fp); err != nil {
			return nil, err
		}
		return parseFingerprintsYAML(fp)
	}
	if gameData == nil {
		gameData, err = catalogfs.ReadFile(filepath.Join(game.Path, "game.yaml"))
		if err != nil {
			return nil, err
		}
	}
	card, err := cm.Decode(game.Folder, gameData, fp)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	rows, err := parseFingerprintsYAML(fp)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(card.Fingerprints.Items) {
		return nil, fmt.Errorf("%s: incomplete fingerprint projection", path)
	}
	for i, f := range card.Fingerprints.Items {
		rows[i].FilenameHint = f.FilenameHint()
	}
	return rows, nil
}

// Preserve provider snapshots and invalidate pre-v8 rows which could have
// silently cached a native card as a title without releases.
func (c *cache) migrateNative() error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var present int
	if err := tx.QueryRow("SELECT count(*) FROM pragma_table_info('catalog_games') WHERE name = 'native_json'").Scan(&present); err != nil {
		return err
	}
	if present == 0 {
		if _, err := tx.Exec("ALTER TABLE catalog_games ADD COLUMN native_json TEXT NOT NULL DEFAULT '{}'"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE catalog_games SET size = -2 WHERE releases_json IN ('null','[]')"); err != nil {
		return err
	}
	return tx.Commit()
}

// SourceStats describes coverage anywhere on a card. Do not mark scoped
// providers as completed for a different edition in the resume index.
func addScopedCoverage(game *Game, g *cm.Game) {
	stats := map[string]SourceStat{}
	for _, s := range game.SourceStats {
		stats[s.Source] = s
	}
	accumulate := func(sources map[string]cm.Source) {
		for name, src := range sources {
			stat, exists := stats[name]
			stat.Source = name
			status := src.Extra["status"].Value
			if !exists {
				stat.Status = status
			} else if stat.Status != status {
				stat.Status = ""
			}
			stat.MatchCount += len(src.Matches)
			stats[name] = stat
		}
	}
	for _, e := range g.Editions {
		accumulate(e.Sources)
		for _, r := range e.Releases {
			accumulate(r.Sources)
		}
	}
	game.SourceStats = nil
	for _, key := range slices.Sorted(maps.Keys(stats)) {
		game.SourceStats = append(game.SourceStats, stats[key])
	}
}
