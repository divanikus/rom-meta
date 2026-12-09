package catalogmodel

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"
)

// IsNativeReview distinguishes a detached v2 review from a v1 document.
// Both use the same normalized game schema during assembly.
func (c *Card) IsNativeReview() bool { return c != nil && c.Version == 1 && c.nativeReview }

// ReviewInventory adapts a detached base edition to the existing disc
// decision operators. Only the in-memory view uses the legacy conventions.
// Keep the original native bytes for review digests and fingerprint reuse.
func ReviewInventory(c *Card) (*Card, error) {
	if c == nil || c.Version != 2 || c.Game.SchemaVersion != 2 || len(c.Inventory)+len(c.Holds) != 0 {
		return nil, fmt.Errorf("expected a native disc review source")
	}
	next, err := Decode(c.Folder, c.gameBytes, c.fingerprintBytes)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(next.Game, c.Game) || !reflect.DeepEqual(next.Fingerprints, c.Fingerprints) {
		return nil, fmt.Errorf("native review source differs from its documents")
	}
	g := &next.Game
	if len(g.Editions) == 0 {
		g.Editions = map[string]*Edition{"base": {Releases: map[string]*Release{}}}
	}
	base := g.Editions["base"]
	if len(g.Editions) != 1 || base == nil {
		return nil, fmt.Errorf("disc review requires a single base edition")
	}
	if g.Extra == nil {
		g.Extra = Extras{}
	}
	note, marked := g.Extra["migration_review"]
	if marked {
		var review struct {
			Source  string   `yaml:"source"`
			Reasons []string `yaml:"reasons"`
			Default string   `yaml:"default_release,omitempty"`
			Extra   Extras   `yaml:",inline"`
		}
		if err := decodeTyped(&note, &review, "migration_review"); err != nil {
			return nil, err
		}
		if review.Source != deferredDiscSource || len(review.Extra) > 0 || len(review.Reasons) == 0 {
			return nil, fmt.Errorf("unexpected migration review fields")
		}
		next.Holds = review.Reasons
		if review.Default != "" {
			if base.DefaultRelease != "" {
				return nil, fmt.Errorf("conflicting physical and logical defaults")
			}
			g.Extra["default_release"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: review.Default}
		}
		delete(g.Extra, "migration_review")
	} else {
		for _, d := range g.Discs {
			if d.Hold != "" {
				return nil, fmt.Errorf("disc hold without migration review")
			}
		}
	}
	next.Version = 1
	next.nativeReview = true
	if marked {
		// Check exact agreement between the marker and all current physical holds
		// before making the inventory available to any decision operator.
		checked, err := next.WithDeferredDiscs()
		if err != nil {
			return nil, err
		}
		if checked.HasDeferredDefault() != c.HasDeferredDefault() {
			return nil, fmt.Errorf("stale physical default")
		}
	}
	if _, key, ok := c.Default(); ok {
		owner, err := reviewDefaultDisc(c, key)
		if err != nil {
			return nil, err
		}
		g.Extra["default_release"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: owner}
	}
	// Main-disc promotion needs the original release fields as an Entry.
	// Release-scoped sources cannot be silently promoted to game scope.
	next.legacyCandidates = map[string]*Entry{}
	for key, r := range base.Releases {
		if r.DiscSet != nil || r.MAME != nil || r.ScummVM != nil || r.Other != nil || len(r.Sources) > 0 {
			continue
		}
		if _, ok := r.Extra["hold"]; ok {
			continue
		}
		var n yaml.Node
		if err := n.Encode(r); err != nil {
			return nil, err
		}
		var d Entry
		if err := n.Decode(&d); err != nil {
			return nil, err
		}
		next.legacyCandidates[key] = &d
	}
	return next, nil
}

// The decision operators resolve physical keys. An existing set can only
// be represented by a local member identifying that same release uniquely.
func reviewDefaultDisc(c *Card, key string) (string, error) {
	r := c.Game.Editions["base"].Releases[key]
	if r.DiscSet == nil {
		return key, nil
	}
	for _, d := range r.DiscSet.Discs {
		if d.Card == "" && slices.Equal(c.LocalDiscOwners(d.Disc), []string{key}) {
			return d.Disc, nil
		}
	}
	return "", fmt.Errorf("cannot preserve default set %q through a unique member", key)
}

// FinishReview returns an independently decoded native card. The caller
// validates the complete platform, including all incoming references.
func FinishReview(c *Card) (*Card, error) {
	if c == nil || c.Version != 1 || len(c.Holds)+len(c.Inventory) != 0 || len(c.Game.Editions) != 1 || c.Game.Editions["base"] == nil {
		return nil, fmt.Errorf("expected a resolved native review inventory")
	}
	old, err := Decode(c.Folder, c.gameBytes, c.fingerprintBytes)
	if err != nil {
		return nil, err
	}
	if old.Version != 2 || old.Game.SchemaVersion != 2 {
		return nil, fmt.Errorf("expected original native documents")
	}
	next := *c
	next.Version = 2
	next.Game.Extra = maps.Clone(c.Game.Extra)
	delete(next.Game.Extra, "default_release")
	if len(c.Game.Editions["base"].Releases) == 0 {
		if old.Game.Editions["base"] != nil {
			return nil, fmt.Errorf("review would remove an existing edition")
		}
		next.Game.Editions = map[string]*Edition{}
	}
	if _, prior, ok := old.Default(); ok {
		_, now, selected := next.Default()
		// A promoted ordinary main can move its default to its unique set.
		main := old.Game.Editions["base"].Releases[prior].DiscSet == nil && next.Game.Editions["base"] != nil && next.Game.Editions["base"].Releases[prior] == nil && slices.Equal(next.LocalDiscOwners(prior), []string{now})
		if !selected || (prior != now && !main) {
			return nil, fmt.Errorf("review would change existing default %q", prior)
		}
	}
	for k, d := range old.Game.Discs {
		if next.Game.Discs[k] != nil {
			continue
		}
		// A new release must not consume an opaque payload or nested sources
		// from a field that had no typed meaning on the physical disc.
		for _, name := range []string{"disc_set", "mame", "scummvm", "other", "sources", "standalone_review", "addon_review"} {
			if _, exists := d.Extra[name]; exists {
				return nil, fmt.Errorf("disc %q has conflicting field %q", k, name)
			}
		}
	}
	game, fp, err := EncodePreview(&next)
	if err != nil {
		return nil, err
	}
	if reflect.DeepEqual(next.Fingerprints, old.Fingerprints) {
		fp = old.fingerprintBytes
	}
	return Decode(next.Folder, game, fp)
}
