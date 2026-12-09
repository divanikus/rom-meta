package catalogmodel

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"rommeta/internal/catalogschema"
)

// ValidateLocal checks a single document pair. References to separately
// portable cards require Validate with all cards in their platform.
func ValidateLocal(c *Card) error { return validateCards([]*Card{c}, false, nil) }

// Validate checks a platform, including companions, without mutating cards.
// V1 readers retain unresolved local evidence as holds.
func Validate(cards []*Card) error { return validateCards(cards, true, nil) }

type graph struct {
	companions map[locatedEntry]bool
	full       bool
	folders    map[string]*Card
	oldDiscs   map[*Card]map[string]string
	// An empty owner denotes original material. A shared original disc
	// cannot also be the output of a variant.
	owners map[*Entry]string
	// Original discs in single-slot or optional sets can carry CHD header evidence.
	headerMembers map[*Entry]bool
}

func validateCards(cards []*Card, full bool, companions map[locatedEntry]bool) error {
	g := graph{
		full: full, companions: companions, folders: map[string]*Card{},
		oldDiscs: map[*Card]map[string]string{}, owners: map[*Entry]string{},
	}
	for i, c := range cards {
		if c == nil {
			return fmt.Errorf("nil card at index %d", i)
		}
		if c.Version != 1 && c.Version != 2 {
			return fmt.Errorf("unsupported schema version %d", c.Version)
		}
		if c.Version == 1 && !full {
			continue
		}
		if err := g.index(c); err != nil {
			return fmt.Errorf("card %q: %w", c.Folder, err)
		}
	}
	for _, c := range cards {
		if c.Version == 1 && !full {
			continue
		}
		if err := g.checkCard(c); err != nil {
			return fmt.Errorf("game %q: %w", c.Folder, err)
		}
	}
	for _, c := range cards {
		if c.Version == 2 {
			if err := g.checkFingerprints(c); err != nil {
				return fmt.Errorf("game %q: %w", c.Folder, err)
			}
		}
	}
	return nil
}

func localKey(v string) bool {
	return v != "" && strings.TrimSpace(v) == v && strings.IndexFunc(v, unicode.IsControl) < 0
}

// Only one exact, visible folder in this platform can be a companion.
// No document-supplied value is ever opened as a path.
func cardFolder(v string) bool {
	return localKey(v) && !strings.HasPrefix(v, ".") && !strings.HasSuffix(v, ".") &&
		!strings.ContainsAny(v, "/\\:<>\"|?*") && filepath.IsLocal(v)
}

func claimLegacy[T comparable](names map[string]T, key string, owner T) error {
	if !localKey(key) {
		return fmt.Errorf("invalid legacy key %q", key)
	}
	if prior, ok := names[key]; ok && prior != owner {
		return fmt.Errorf("ambiguous legacy key %q", key)
	}
	names[key] = owner
	return nil
}

func (g *graph) index(c *Card) error {
	game := &c.Game
	if g.full || c.Folder != "" {
		if err := claimLegacy(g.folders, c.Folder, c); err != nil {
			return err
		}
	}
	for _, key := range game.LegacyKeys {
		if c.Version == 2 && !cardFolder(key) {
			return fmt.Errorf("invalid legacy folder %q", key)
		}
		if err := claimLegacy(g.folders, key, c); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(game.Discs)) {
		e := game.Discs[key]
		if e == nil || !localKey(key) {
			return fmt.Errorf("invalid disc %q", key)
		}
		for _, old := range e.LegacyKeys {
			if old == key {
				continue
			}
			if game.Discs[old] != nil {
				return fmt.Errorf("legacy key %q collides with a disc", old)
			}
			if g.oldDiscs[c] == nil {
				g.oldDiscs[c] = map[string]string{}
			}
			if err := claimLegacy(g.oldDiscs[c], old, key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *graph) checkCard(c *Card) error {
	game := &c.Game
	v2 := c.Version == 2
	if v2 {
		if _, collision := game.Extra["addon_for"]; collision {
			return fmt.Errorf("addon_for conflicts with an extension field")
		}
		if game.AddonFor == nil {
			if game.SchemaVersion != 2 {
				return fmt.Errorf("expected schema_version 2")
			}
		} else {
			if game.SchemaVersion != catalogschema.AddonVersion {
				return fmt.Errorf("addon_for requires schema_version 3")
			}
			name := game.AddonFor.Card
			parent := g.folders[name]
			if !cardFolder(name) || strings.EqualFold(name, c.Folder) || parent == c {
				return fmt.Errorf("invalid addon_for card %q", name)
			}
			// An absent exact target is portable. Never infer it from legacy keys.
			if parent != nil && parent.Folder == name && parent.Game.AddonFor != nil {
				return fmt.Errorf("addon_for card %q is itself an add-on", name)
			}
		}
		if strings.TrimSpace(game.Title) == "" || game.Editions == nil || len(game.Editions)+len(game.Discs)+len(game.Variants) == 0 {
			return fmt.Errorf("expected title, editions and at least one edition, disc or variant")
		}
		if game.DefaultEdition != "" && game.Editions[game.DefaultEdition] == nil {
			return fmt.Errorf("unknown default_edition %q", game.DefaultEdition)
		}
		if err := checkSources(game, game.Sources, "", ""); err != nil {
			return err
		}
	}
	oldReleases := map[string][2]string{}
	for _, key := range slices.Sorted(maps.Keys(game.Editions)) {
		ed := game.Editions[key]
		if ed == nil || !localKey(key) {
			return fmt.Errorf("invalid edition %q", key)
		}
		if v2 {
			if len(ed.Releases) == 0 {
				return fmt.Errorf("edition %q has no releases", key)
			}
			if ed.DefaultRelease != "" && ed.Releases[ed.DefaultRelease] == nil {
				return fmt.Errorf("edition %q has unknown default_release %q", key, ed.DefaultRelease)
			}
			if err := checkSources(game, ed.Sources, key, ""); err != nil {
				return fmt.Errorf("edition %q: %w", key, err)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(ed.Releases)) {
			r := ed.Releases[name]
			if r == nil || !localKey(name) {
				return fmt.Errorf("invalid release %q in %q", name, key)
			}
			if v2 {
				for _, old := range r.LegacyKeys {
					if err := claimLegacy(oldReleases, old, [2]string{key, name}); err != nil {
						return err
					}
				}
				if err := checkSources(game, r.Sources, key, name); err != nil {
					return fmt.Errorf("release %q: %w", name, err)
				}
			}
			if err := g.payload(c, r); err != nil {
				return fmt.Errorf("release %q in %q: %w", name, key, err)
			}
		}
	}
	oldVariants := map[string]string{}
	variants := slices.Sorted(maps.Keys(game.Variants))
	for _, key := range variants {
		v := game.Variants[key]
		if v == nil || !localKey(key) {
			return fmt.Errorf("invalid variant %q", key)
		}
		if v2 {
			for _, old := range v.LegacyKeys {
				if err := claimLegacy(oldVariants, old, key); err != nil {
					return err
				}
			}
			if strings.TrimSpace(v.Kind) == "" {
				return fmt.Errorf("variant %q requires kind", key)
			}
			if err := g.checkBase(game, v.BasedOn); err != nil {
				return fmt.Errorf("variant %q based_on: %w", key, err)
			}
		}
		if v.DiscSet != nil {
			// The separator cannot appear in either checked local key.
			if err := g.discs(c, v.DiscSet, c.Folder+"\x00"+key); err != nil {
				return fmt.Errorf("variant %q: %w", key, err)
			}
		}
	}
	if !v2 {
		return nil
	}
	return checkVariantCycles(game, variants)
}

func checkSources(game *Game, sources map[string]Source, edition, release string) error {
	for _, provider := range slices.Sorted(maps.Keys(sources)) {
		for i, m := range sources[provider].Matches {
			if m.Targets != nil && len(m.Targets) == 0 {
				return fmt.Errorf("sources.%s.matches[%d] has empty targets", provider, i)
			}
			if m.TargetEvidence != nil {
				if len(m.TargetEvidence) == 0 || len(m.Targets) != 1 || (m.Targets[0].Release == "" && m.Targets[0].Disc == "") {
					return fmt.Errorf("sources.%s.matches[%d] requires nonempty target_evidence on one release or disc", provider, i)
				}
				if _, exists := m.TargetEvidence["release"]; exists {
					return fmt.Errorf("sources.%s.matches[%d] cannot redefine release in target_evidence", provider, i)
				}
			}
			seen := map[Target]bool{}
			for _, t := range m.Targets {
				if err := checkTarget(game, t.Edition, t.Release, t.Disc, t.Variant); err != nil {
					return fmt.Errorf("sources.%s.matches[%d]: %w", provider, i, err)
				}
				if t.Inventory != "" || seen[t] || !withinScope(game, t, edition, release) {
					return fmt.Errorf("sources.%s.matches[%d] has a repeated or out-of-scope target", provider, i)
				}
				seen[t] = true
			}
		}
	}
	return nil
}

// A nested match may narrow its enclosing scope. A disc is in scope only
// when a local slot or alternative actually links it to that release.
func withinScope(game *Game, t Target, edition, release string) bool {
	if edition == "" {
		return true
	}
	if t.Disc == "" {
		return t.Edition == edition && (release == "" || t.Release == release)
	}
	for key, r := range game.Editions[edition].Releases {
		if release != "" && key != release || r == nil || r.DiscSet == nil {
			continue
		}
		for _, slot := range r.DiscSet.Discs {
			if slot.Card == "" && (slot.Disc == t.Disc || slices.Contains(slot.Alternatives, t.Disc)) {
				return true
			}
		}
	}
	return false
}

func checkTarget(game *Game, edition, release, disc, variant string) error {
	switch {
	case edition != "" && disc == "" && variant == "":
		ed := game.Editions[edition]
		if ed == nil || release != "" && ed.Releases[release] == nil {
			return fmt.Errorf("unknown edition or release %q/%q", edition, release)
		}
	case disc != "" && variant == "" && edition == "" && release == "":
		if game.Discs[disc] == nil {
			return fmt.Errorf("unknown disc %q", disc)
		}
	case variant != "" && disc == "" && edition == "" && release == "":
		if game.Variants[variant] == nil {
			return fmt.Errorf("unknown variant %q", variant)
		}
	default:
		return fmt.Errorf("expected exactly one edition, edition with release, disc or variant")
	}
	return nil
}

func (g *graph) checkBase(game *Game, b *Base) error {
	if b == nil {
		return nil
	}
	if b.Inventory != "" {
		return fmt.Errorf("unexpected legacy inventory reference")
	}
	if err := checkTarget(game, b.Edition, b.Release, b.Disc, b.Variant); err != nil {
		return err
	}
	if b.Disc != "" {
		return g.own(game.Discs[b.Disc], "")
	}
	return nil
}

// Each variant has at most one parent. Mark complete paths to avoid quadratic
// traversals or recursive calls on an arbitrarily long ancestry chain.
func checkVariantCycles(game *Game, keys []string) error {
	done := map[string]bool{}
	for _, key := range keys {
		if done[key] {
			continue
		}
		path := map[string]bool{}
		for node := key; node != "" && !done[node]; {
			if path[node] {
				return fmt.Errorf("variant based_on cycle at %q", node)
			}
			path[node] = true
			b := game.Variants[node].BasedOn
			if b == nil {
				break
			}
			node = b.Variant
		}
		maps.Copy(done, path)
	}
	return nil
}
