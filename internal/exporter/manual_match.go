package exporter

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
)

// ManualMatch is a user's selection for one retained input, not hash evidence.
type ManualMatch struct {
	Edition      string `json:"edition,omitempty"`
	Variant      string `json:"variant,omitempty"`
	Game         string `json:"game"`
	Release      string `json:"release,omitempty"`
	GameRevision string `json:"game_revision"`
}
type ManualTarget struct {
	Editions     map[string][]string `json:"editions,omitempty"`
	Variants     []string            `json:"variants,omitempty"`
	Game         string              `json:"game"`
	Title        string              `json:"title"`
	GameRevision string              `json:"game_revision"`
	Releases     []string            `json:"releases"`
}

func CanManuallyMatch(r Record) bool {
	return r.InputGuard != nil && !r.Hidden && !r.SourceOnly &&
		(r.Status == "unmatched" || r.Status == "ambiguous" || r.MatchedBy == "game-name" || r.MatchedBy == "manual")
}
func ManualMatchPlatforms(p *Plan) ([]string, error) {
	if p.SourceAPI != "" {
		return nil, fmt.Errorf("manual selection requires a local catalog")
	}
	selector, err := LoadPlatformSelector(p.DataRoot)
	if err != nil {
		return nil, err
	}
	return selector.Scope(p.Platform), nil
}
func manualGame(p *Plan, name string) (*game, error) {
	parts := strings.Split(name, "/")
	if !ValidInputPath(name) || len(parts) != 3 || parts[0] != "platforms" || strings.HasPrefix(parts[2], ".") {
		return nil, fmt.Errorf("select a catalog game from this platform")
	}
	platforms, err := ManualMatchPlatforms(p)
	if err != nil {
		return nil, err
	}
	allowed := false
	for _, platform := range platforms {
		if platform == parts[1] {
			allowed = true
		}
	}
	if !allowed {
		return nil, fmt.Errorf("selected game belongs to another platform")
	}
	root, err := realPath(p.DataRoot)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	actual, err := realPath(path)
	if err != nil {
		return nil, err
	}
	// A catalog alias cannot redirect a manual selection into another platform.
	if !within(filepath.Join(root, "platforms", parts[1]), actual) {
		return nil, fmt.Errorf("selected game escapes its platform")
	}
	doc, digest, err := lookupDocument(root, filepath.Join(path, "game.yaml"))
	if err != nil {
		return nil, err
	}
	v, err := catalogschema.ExplicitNodeVersion(doc)
	if err != nil {
		return nil, err
	}
	if catalogyaml.Value(doc, "addon_for") != nil {
		return nil, fmt.Errorf("add-on cards are inventory only")
	}
	g := &game{native: v == 2, path: path, name: field(doc, "title"), root: doc, documentDigest: digest, context: p.Context}
	if g.name == "" {
		g.name = parts[2]
	}
	return g, nil
}
func ReadManualTarget(p *Plan, name string) (ManualTarget, error) {
	g, err := manualGame(p, name)
	if err != nil {
		return ManualTarget{}, err
	}
	result := ManualTarget{Game: name, Title: g.name, GameRevision: g.documentDigest, Releases: []string{}}
	if g.native {
		c, err := manualNative(g)
		if err != nil {
			return result, err
		}
		result.Editions = map[string][]string{}
		seen := map[string]int{}
		for ed, e := range c.Game.Editions {
			for k := range e.Releases {
				result.Editions[ed] = append(result.Editions[ed], k)
				seen[k]++
			}
			sort.Strings(result.Editions[ed])
		}
		for k, n := range seen {
			if n == 1 {
				result.Releases = append(result.Releases, k)
			}
		}
		for k := range c.Game.Variants {
			result.Variants = append(result.Variants, k)
		}
		sort.Strings(result.Releases)
		sort.Strings(result.Variants)
		return result, nil
	}
	releases := catalogyaml.Value(g.root, "releases")
	if releases != nil {
		for i := 0; i+1 < len(releases.Content); i += 2 {
			result.Releases = append(result.Releases, releases.Content[i].Value)
		}
	}
	sort.Strings(result.Releases)
	return result, nil
}
func ValidateManualMatch(p *Plan, r Record, choice ManualMatch) error {
	if !CanManuallyMatch(r) {
		return fmt.Errorf("this input cannot be manually assigned")
	}
	if err := r.InputGuard.Check(p.Context); err != nil {
		return err
	}
	g, err := manualGame(p, choice.Game)
	if err != nil {
		return err
	}
	return validateManualGame(g, choice)
}
func validateManualGame(g *game, choice ManualMatch) error {
	if choice.GameRevision == "" || choice.GameRevision != g.documentDigest {
		return fmt.Errorf("selected card changed; choose it again")
	}
	if g.native {
		c, err := manualNative(g)
		if err != nil {
			return err
		}
		ed, err := selectionEdition(c, choice.Edition, choice.Release, choice.Variant)
		if err != nil {
			return err
		}
		g.edition = ed
		return nil
	}
	if choice.Edition != "" || choice.Variant != "" {
		return fmt.Errorf("qualified selection requires a native card")
	}
	if choice.Release != "" && catalogyaml.Value(catalogyaml.Value(g.root, "releases"), choice.Release) == nil {
		return fmt.Errorf("selected release does not belong to this card")
	}
	return nil
}

// BindManual preserves ROM observations and guards. It changes only the metadata
// association in this export and never writes fingerprints or library documents.
func BindManual(p *Plan, r Record, choice ManualMatch) (Record, error) {
	if !CanManuallyMatch(r) {
		return Record{}, fmt.Errorf("this input cannot be manually assigned")
	}
	if err := r.InputGuard.Check(p.Context); err != nil {
		return Record{}, err
	}
	g, err := manualGame(p, choice.Game)
	if err != nil {
		return Record{}, err
	}
	if err = validateManualGame(g, choice); err != nil {
		return Record{}, err
	}
	r.Variant, r.VariantInfo, r.TitleContext, r.SelectedTitle = "", nil, nil, nil
	r.DiscVariants, r.Candidates, r.Suggestions = nil, nil, nil
	r.Warnings = append([]string(nil), r.Warnings...)
	r.DiscCoverage = nil // The manual target need not own the original candidate slots.
	r.Status, r.MatchedBy, r.Reason = "matched", "manual", "Selected by you for this export; not verified by fingerprint"
	if err = attachFingerprintRecord(p.DataRoot, fingerprint{game: g, edition: g.edition, release: choice.Release, variant: choice.Variant}, &r, p.Profile, p.System); err != nil {
		return Record{}, err
	}
	return r, nil
}

func manualNative(g *game) (*cm.Card, error) {
	b, err := yaml.Marshal(g.root)
	if err != nil {
		return nil, err
	}
	return cm.Decode(filepath.Base(g.path), b, nil)
}

func selectionEdition(c *cm.Card, ed, key, variant string) (string, error) {
	if variant != "" {
		b, err := c.Game.VariantBase(variant)
		if err != nil {
			return "", err
		}
		if key != "" || ed != "" && ed != b.Edition {
			return "", fmt.Errorf("variant conflicts with requested scope")
		}
		return b.Edition, nil
	}
	if ed == "" && key != "" {
		for name, e := range c.Game.Editions {
			if e.Releases[key] != nil {
				if ed != "" {
					return "", fmt.Errorf("ambiguous release %q, choose an edition", key)
				}
				ed = name
			}
		}
		if ed == "" {
			return "", fmt.Errorf("unknown release %q", key)
		}
	}
	if ed == "" {
		ed = c.Game.DefaultEdition
		if ed == "" && len(c.Game.Editions) == 1 {
			for name := range c.Game.Editions {
				ed = name
			}
		}
	}
	if ed != "" {
		e := c.Game.Editions[ed]
		if e == nil || key != "" && e.Releases[key] == nil {
			return "", fmt.Errorf("unknown native edition or release")
		}
	}
	return ed, nil
}
