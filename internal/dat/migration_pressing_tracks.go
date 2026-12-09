package dat

import (
	"encoding/hex"
	"maps"
	"path"
	"strings"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

// If every track also occurs elsewhere, the complete recorded combination
// can still distinguish a pressing. Never infer that a partial list is unique.
// Only this fallback requires complete evidence for all card-local owners.
func distinctPressingTracks(c *cm.Card, preferred, candidate string) bool {
	type track struct {
		sha1 string
		size int64
	}
	type inventory map[track]int
	owners := map[cm.Target]inventory{}
	for key := range c.Game.Discs {
		owners[cm.Target{Disc: key}] = inventory{}
	}
	for key := range c.Game.Variants {
		owners[cm.Target{Variant: key}] = inventory{}
	}
	for edition, e := range c.Game.Editions {
		for key, r := range e.Releases {
			if r.DiscSet == nil {
				owners[cm.Target{Edition: edition, Release: key}] = inventory{}
			}
		}
	}
	if len(c.Inventory) != 0 {
		return false
	}
	// Combined CHD hashes identify a whole derivative in a separate
	// namespace. Never treat one as a raw track or combine it with a
	// partial track listing for the same variant.
	combined := map[cm.Target]bool{}
	sizes := map[string]int64{}
	for _, f := range c.Fingerprints.Items {
		file := f.Extra["file"]
		owner := cm.Target{Disc: f.Disc, Edition: f.Edition, Release: f.Release, Variant: f.Variant}
		list := owners[owner]
		if c.IsNativeReview() && f.Variant != "" && catalogyaml.Scalar(catalogyaml.Value(&file, "kind")) == "chd-combined-sha1" {
			sum := catalogyaml.Scalar(catalogyaml.Value(&file, "sha1"))
			if list == nil || len(list) != 0 || combined[owner] || len(sum) != 40 || strings.Trim(sum, "0") == "" {
				return false
			}
			if _, err := hex.DecodeString(sum); err != nil {
				return false
			}
			combined[owner] = true
			continue
		}
		name := catalogyaml.Scalar(catalogyaml.Value(&file, "name"))
		switch strings.ToLower(path.Ext(name)) {
		case ".cue":
			continue
		case ".bin", ".img", ".iso", ".raw":
		default:
			return false
		}
		if list == nil || combined[owner] || catalogyaml.Value(&file, "kind") != nil {
			return false
		}
		sum := strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(&file, "sha1")))
		n := catalogyaml.Value(&file, "size")
		if n == nil || n.ShortTag() != "!!int" {
			return false
		}
		size := catalogyaml.Int64(n)
		if size <= 0 || len(sum) != 40 || strings.Trim(sum, "0") == "" {
			return false
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return false
		}
		if n, ok := sizes[sum]; ok && n != size {
			return false
		}
		sizes[sum] = size
		list[track{sum, size}]++
	}
	for _, key := range []string{preferred, candidate} {
		target := cm.Target{Disc: key}
		list := owners[target]
		count := 0
		for _, n := range list {
			count += n
		}
		if count < 2 {
			return false
		}
		for owner, other := range owners {
			if (len(other) == 0 && !combined[owner]) || owner != target && maps.Equal(list, other) {
				return false
			}
		}
	}
	return true
}
