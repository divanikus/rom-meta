package catalogmodel

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
)

// ReadPlatform resolves references only among cards copied to this platform.
// The caller supplies the platform directory. No headers or user config are
// required. A storage marker is required when using metadata.zip.
func ReadPlatform(dir string) ([]*Card, error) {
	if err := checkDirectory(dir); err != nil {
		return nil, err
	}
	packed, err := catalogfs.PlatformLayout(dir)
	if err != nil {
		return nil, err
	}
	folders, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	cards := make([]*Card, 0, len(folders))
	for _, folder := range folders {
		if strings.HasPrefix(folder.Name(), ".") {
			continue
		}
		if folder.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("linked platform member %q", folder.Name())
		}
		if !catalogfs.IsCardDir(dir, folder) {
			continue
		}
		path := filepath.Join(dir, folder.Name())
		game, fp, err := catalogfs.ReadCardDocuments(path, packed)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", folder.Name(), err)
		}
		c, err := Decode(folder.Name(), game, fp)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", folder.Name(), err)
		}
		cards = append(cards, c)
	}
	if err := resolveLegacyCompanions(cards); err != nil {
		return nil, err
	}
	return cards, nil
}

// UnresolvedAddons reports missing base folders in an already validated
// platform. Return add-on folder -> requested folder, without resolving aliases.
func UnresolvedAddons(cards []*Card) map[string]string {
	folders := make(map[string]bool, len(cards))
	for _, c := range cards {
		folders[c.Folder] = true
	}
	missing := map[string]string{}
	for _, c := range cards {
		if ref := c.Game.AddonFor; ref != nil && !folders[ref.Card] {
			missing[c.Folder] = ref.Card
		}
	}
	return missing
}

func checkDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a platform directory: %s", dir)
	}
	return nil
}

// Default selects metadata only. It never selects a boot slot or a pressing
// by map iteration order. A missing explicit choice is safe only for a singleton.
func (c *Card) Default() (edition, release string, ok bool) {
	g := &c.Game
	edition = g.DefaultEdition
	if edition == "" && len(g.Editions) == 1 && c.Version == 2 {
		for k := range g.Editions {
			edition = k
		}
	}
	e := g.Editions[edition]
	if e == nil {
		return "", "", false
	}
	release = e.DefaultRelease
	if release == "" && len(e.Releases) == 1 && c.Version == 2 {
		// The original default is physical evidence awaiting review. A lone
		// unrelated playable release must not replace it on a native read.
		if c.HasDeferredDefault() {
			return "", "", false
		}
		for k := range e.Releases {
			release = k
		}
	}
	if e.Releases[release] == nil {
		return "", "", false
	}
	return edition, release, true
}

// ResolveTarget translates an unqualified saved key only if it has one
// owner. Equal release names in different editions require a qualified target.
func (g *Game) ResolveTarget(key string) (Target, bool) {
	return g.resolveTarget(key, false)
}

// A standalone release may wrap its own namesake disc. Its original
// artwork stays with the release even if another edition uses that disc.
// Saved references still need an explicit release or disc target.
func (g *Game) resolveTarget(key string, media bool) (Target, bool) {
	var found Target
	count := 0
	match := func(t Target, name string, aliases []string) {
		if key != "" && (name == key || slices.Contains(aliases, key)) {
			found, count = t, count+1
		}
	}
	for ed, e := range g.Editions {
		for name, r := range e.Releases {
			match(Target{Edition: ed, Release: name}, name, r.LegacyKeys)
		}
	}
	for name, d := range g.Discs {
		if media && name == key && count == 1 && found.Release == key && d.Hold == "" &&
			g.Editions[key] == nil && g.Editions[found.Edition].Releases[key].WrapsDisc(key) {
			continue
		}
		match(Target{Disc: name}, name, d.LegacyKeys)
	}
	for name, v := range g.Variants {
		match(Target{Variant: name}, name, v.LegacyKeys)
	}
	if count != 1 {
		return Target{}, false
	}
	return found, true
}

// WrapsDisc reports whether the release consists only of the named local disc.
func (r *Release) WrapsDisc(key string) bool {
	if r.DiscSet == nil || len(r.DiscSet.Discs) != 1 {
		return false
	}
	slot := r.DiscSet.Discs[0]
	return slot.Card == "" && slot.Disc == key && !slot.Optional && len(slot.Alternatives) == 0
}

// MediaKeys filters directory names for old layouts. Never let an ambiguous
// or unsafe name borrow the artwork of a different edition or variant.
func (g *Game) MediaKeys(key string) []string {
	t, ok := g.resolveTarget(key, true)
	if !ok {
		return nil
	}
	var names []string
	switch {
	case t.Disc != "":
		names = append([]string{t.Disc}, g.Discs[t.Disc].LegacyKeys...)
	case t.Variant != "":
		names = append([]string{t.Variant}, g.Variants[t.Variant].LegacyKeys...)
	default:
		names = append([]string{t.Release}, g.Editions[t.Edition].Releases[t.Release].LegacyKeys...)
	}
	var keys []string
	for _, candidate := range names {
		if !cardFolder(candidate) || slices.Contains(keys, candidate) {
			continue
		}
		if owner, ok := g.resolveTarget(candidate, true); ok && owner == t {
			keys = append(keys, candidate)
		}
	}
	return keys
}

// Metadata resolves only field values explicitly present at the selected
// levels. Technical and provider evidence has its own scope. No other edition
// participates in inheritance, even when it has a matching provider ID.
func (g *Game) Metadata(edition, release, field string) (string, bool) {
	e := g.Editions[edition]
	if e == nil {
		return "", false
	}
	r := e.Releases[release]
	if r == nil {
		return "", false
	}
	switch field {
	case "title":
		for _, title := range []string{r.Title, e.Title, g.Title} {
			if title != "" {
				return title, true
			}
		}
	case "description", "developer", "publisher", "genre", "players", "year":
		for _, extra := range []Extras{r.Extra, e.Extra, g.Extra} {
			if n, ok := extra[field]; ok {
				return n.Value, n.Kind == yaml.ScalarNode && n.Tag != "!!null"
			}
		}
	}
	return "", false
}
