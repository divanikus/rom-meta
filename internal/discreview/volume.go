package discreview

import (
	"fmt"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/dat"
)

// projectVolume projects one explicitly selected result of dat.DeferredVolumes.
// The caller checks the series and the complete platform. This function owns
// no approval state and never mutates its input or any file.
func projectVolume(c *cm.Card, key string) (*cm.Card, error) {
	if c == nil || c.Version != 2 || c.Game.SchemaVersion != 2 || c.Game.AddonFor != nil ||
		len(c.Game.Editions) != 0 || c.Game.DefaultEdition != "" || len(c.Game.Discs) != 1 ||
		len(c.Inventory) != 0 || len(c.Holds) != 0 || !c.DeferredFragment(key) || !volumeReviewMatches(c, key) {
		return nil, fmt.Errorf("expected a single deferred volume and matching physical default for %q", key)
	}
	part := readKey(key)
	number, err := strconv.Atoi(part.slot.Token)
	d := c.Game.Discs[key]
	target, ok := c.Game.ResolveTarget(key)
	if err != nil || number < 1 || part.slot.Total != "" || !ok || target.Disc != key ||
		d.Authority["source"].Value != "redump" || d.Authority["entry_name"].Value != key {
		return nil, fmt.Errorf("ambiguous or unnumbered volume %q", key)
	}
	// Detach the current typed view, including extensions on nested references.
	// OriginalDocuments alone would ignore edits made by an in-memory caller.
	game, fp, err := cm.EncodePreview(c)
	if err != nil {
		return nil, err
	}
	next, err := cm.Decode(c.Folder, game, fp)
	if err != nil {
		return nil, err
	}
	g := &next.Game
	release, err := volumeRelease(g.Discs[key], key)
	if err != nil {
		return nil, err
	}
	g.Editions = map[string]*cm.Edition{"base": {DefaultRelease: key, Releases: map[string]*cm.Release{key: release}}}
	g.DefaultEdition = "base"
	g.Discs = nil
	delete(g.Extra, "migration_review")
	if err := dat.MarkReviewedVolume(next, key); err != nil {
		return nil, err
	}
	// A shared provider match keeps its order, other targets and evidence.
	for _, source := range g.Sources {
		for _, match := range source.Matches {
			for i, t := range match.Targets {
				if t.Disc == key {
					match.Targets[i] = cm.Target{Edition: "base", Release: key}
				}
			}
		}
	}
	for _, v := range g.Variants {
		if b := v.BasedOn; b != nil && b.Disc == key {
			b.Disc, b.Edition, b.Release = "", "base", key
		}
	}
	moved := false
	for i := range next.Fingerprints.Items {
		f := &next.Fingerprints.Items[i]
		if f.Disc == key {
			f.Disc, f.Edition, f.Release = "", "base", key
			moved = true
		}
	}
	if !moved {
		return nil, fmt.Errorf("missing volume fingerprints for %q", key)
	}
	game, fp, err = cm.EncodePreview(next)
	if err != nil {
		return nil, err
	}
	return cm.Decode(c.Folder, game, fp)
}

// The review mapping is removed as a whole. Fail on extra owner fields or
// malformed reason lists rather than dropping evidence while clearing a hold.
func exactReviewFields(c *cm.Card) bool {
	n := c.Game.Extra["migration_review"]
	fields := []string{"source"}
	if c.HasDeferredDefault() {
		fields = append(fields, "default_release")
	}
	if n.Kind != yaml.MappingNode || len(n.Content) != 2*(len(fields)+1) {
		return false
	}
	for _, name := range fields {
		v := catalogyaml.Value(&n, name)
		if v == nil || v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" {
			return false
		}
	}
	reasons := catalogyaml.Value(&n, "reasons")
	return reasons != nil && reasons.Kind == yaml.SequenceNode && !slices.ContainsFunc(reasons.Content, func(v *yaml.Node) bool { return v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" })
}

func volumeReviewMatches(c *cm.Card, key string) bool {
	n := c.Game.Extra["migration_review"]
	if n.Kind != yaml.MappingNode || len(n.Content) != 6 || DeferredDefault(c) != key {
		return false
	}
	for _, field := range []string{"source", "default_release"} {
		v := catalogyaml.Value(&n, field)
		if v == nil || v.ShortTag() != "!!str" {
			return false
		}
	}
	reasons := catalogyaml.Value(&n, "reasons")
	if reasons == nil || reasons.Kind != yaml.SequenceNode || len(reasons.Content) != 2 {
		return false
	}
	want := []string{fmt.Sprintf("default_release: %q has no playable release", key), fmt.Sprintf("entry %q: %s", key, c.Game.Discs[key].Hold)}
	for _, r := range reasons.Content {
		if r.ShortTag() != "!!str" || !slices.Contains(want, r.Value) {
			return false
		}
	}
	return reasons.Content[0].Value != reasons.Content[1].Value
}

func volumeRelease(d *cm.Entry, key string) (*cm.Release, error) {
	// Re-interpret only fields whose meanings are shared by Entry and Release.
	// Payload types, nested sources and review markers must never be smuggled
	// from an opaque extension into a new typed owner.
	for _, name := range []string{"disc_set", "mame", "scummvm", "other", "sources", "standalone_review", "addon_review"} {
		if _, ok := d.Extra[name]; ok {
			return nil, fmt.Errorf("volume %q has conflicting field %q", key, name)
		}
	}
	for _, name := range []string{"regions", "languages"} {
		if n, ok := d.Extra[name]; ok && n.Kind == yaml.ScalarNode {
			d.Extra[name] = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{&n}}
		}
	}
	d.Hold = ""
	if !slices.Contains(d.LegacyKeys, key) {
		d.LegacyKeys = append(d.LegacyKeys, key)
	}
	raw, err := yaml.Marshal(d)
	if err != nil {
		return nil, err
	}
	var r cm.Release
	if err := cm.DecodeReview(raw, &r); err != nil {
		return nil, fmt.Errorf("volume %q: %w", key, err)
	}
	return &r, nil
}
