package dat

import (
	"bytes"
	"fmt"
	"os"
	"slices"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/releasepolicy"
)

type v2Review struct {
	Platform string           `yaml:"platform,omitempty"`
	Editions []v2EditionInput `yaml:"editions,omitempty"`
	Variants []V2VariantInput `yaml:"variants,omitempty"`
}
type v2EditionInput = cm.EditionPlacement

func decodeReviewFile(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return decodeReviewBytes(data, dest)
}

func decodeReviewBytes(data []byte, dest any) error {
	if err := cm.DecodeReview(data, dest); err != nil {
		return err
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	return d.Decode(dest)
}

func loadV2Review(path, platform string) (v2Review, error) {
	var r v2Review
	if path == "" {
		return r, nil
	}
	if err := decodeReviewFile(path, &r); err != nil {
		return r, err
	}
	if r.Platform != "" && r.Platform != platform {
		return r, fmt.Errorf("review platform %q does not match %q", r.Platform, platform)
	}
	if len(r.Editions)+len(r.Variants) == 0 {
		return r, fmt.Errorf("empty v2 review")
	}
	return r, nil
}

// Resolve exact fresh card folders before refresh. Explicit splits can only
// select ordinary releases: the ownership of a shared disc needs separate
// review. A whole-bundle placement keeps all technical members together.
func placeV2Editions(cards []*cm.Card, rows []v2EditionInput, plan Plan, options ImportOptions) ([]*cm.Card, error) {
	byFolder := map[string]*cm.Card{}
	for _, c := range cards {
		byFolder[c.Folder] = c
	}
	priority := options.PlatformRegionPriority[plan.PlatformName]
	if len(priority) == 0 {
		priority = options.RegionPriority
	}
	for _, r := range rows {
		src, dst := byFolder[r.From], byFolder[r.Game]
		if src == nil || dst == nil || !variantComponent(r.Edition) || src.Game.Editions["base"] == nil || dst.Game.Editions[r.Edition] != nil {
			return nil, fmt.Errorf("invalid, stale or duplicate edition placement %q -> %q/%q", r.From, r.Game, r.Edition)
		}
		base := src.Game.Editions["base"]
		whole := r.Releases == nil
		ed := &cm.Edition{Title: r.Title, Releases: map[string]*cm.Release{}}
		if !whole {
			if len(r.Releases) == 0 || len(r.Releases) >= len(base.Releases) {
				return nil, fmt.Errorf("expected a nonempty proper subset of %q", r.From)
			}
			for _, key := range r.Releases {
				rel := base.Releases[key]
				if rel == nil || rel.DiscSet != nil {
					return nil, fmt.Errorf("unknown, repeated or composite release %q in edition split", key)
				}
				ed.Releases[key] = rel
				delete(base.Releases, key)
			}
			for _, e := range []*cm.Edition{base, ed} {
				var keys []string
				for k := range e.Releases {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				e.DefaultRelease = releasepolicy.Choose(keys, priority, options.RegionGroups)
			}
		} else {
			ed.Releases, ed.DefaultRelease = base.Releases, base.DefaultRelease
			delete(src.Game.Editions, "base")
			if src == dst {
				src.Game.DefaultEdition = r.Edition
			} else {
				if len(src.Game.Editions) != 0 {
					return nil, fmt.Errorf("cannot redirect a reviewed edition target %q", r.From)
				}
				for k, d := range src.Game.Discs {
					if dst.Game.Discs[k] != nil {
						return nil, fmt.Errorf("duplicate technical disc %q", k)
					}
					dst.Game.Discs[k] = d
				}
				delete(byFolder, r.From)
			}
		}
		dst.Game.Editions[r.Edition] = ed
		if dst.Game.DefaultEdition == "" {
			dst.Game.DefaultEdition = r.Edition
		}
		var kept []cm.Fingerprint
		for _, fp := range src.Fingerprints.Items {
			selected := fp.Edition == "base" && ed.Releases[fp.Release] != nil
			if selected {
				fp.Edition = r.Edition
			}
			if src != dst && (selected || whole && fp.Disc != "") {
				dst.Fingerprints.SchemaVersion = 2
				dst.Fingerprints.Items = append(dst.Fingerprints.Items, fp)
			} else {
				kept = append(kept, fp)
			}
		}
		src.Fingerprints.Items = kept
	}
	return slices.DeleteFunc(cards, func(c *cm.Card) bool { return byFolder[c.Folder] == nil }), nil
}
