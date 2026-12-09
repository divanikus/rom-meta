package catalogmodel

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

const deferredDiscSource = "deferred-discs-v1"

// HasDeferredDiscs identifies a migration note independently of local history.
// A held disc stays in physical inventory, never in the playable release list.
func (c *Card) HasDeferredDiscs() bool {
	if c == nil {
		return false
	}
	note := c.Game.Extra["migration_review"]
	return catalogyaml.Scalar(catalogyaml.Value(&note, "source")) == deferredDiscSource
}

// DeferredFragment distinguishes a preserved migration fragment from an
// unrelated owner hold. Both the current marker and original reason must match.
func (c *Card) DeferredFragment(key string) bool {
	d := c.Game.Discs[key]
	return c.Version == 2 && d != nil && d.Hold == legacyDiscHold && slices.Contains(c.DeferredDiscReasons(), legacyEntryHold(key, d))
}

// DeferredDiscReasons returns the original holds for native inspection,
// including shared defaults without individually held discs.
func (c *Card) DeferredDiscReasons() []string {
	if !c.HasDeferredDiscs() {
		return nil
	}
	note := c.Game.Extra["migration_review"]
	return catalogyaml.Strings(catalogyaml.Value(&note, "reasons"))
}

// HasDeferredDefault reports that a physical default could not be mapped
// to one logical release. Readers must not select a replacement implicitly.
func (c *Card) HasDeferredDefault() bool {
	if !c.HasDeferredDiscs() {
		return false
	}
	note := c.Game.Extra["migration_review"]
	return catalogyaml.Value(&note, "default_release") != nil
}

// WithDeferredDiscs preserves an unresolved v1 inventory for PreviewV2. Only
// account for exact fragment and physical default holds from the source view.
// Leave all references, owners, declared sets and individual hold flags intact.
func (c *Card) WithDeferredDiscs() (*Card, error) {
	if c == nil || c.Version != 1 || c.Game.Editions["base"] == nil || len(c.Inventory) != 0 || len(c.Holds) == 0 {
		return nil, fmt.Errorf("expected a v1 card with unresolved disc evidence")
	}
	if _, exists := c.Game.Extra["migration_review"]; exists {
		return nil, fmt.Errorf("existing migration_review requires review")
	}
	pending := map[string]bool{}
	for key, d := range c.Game.Discs {
		if _, exists := d.Extra["hold"]; exists {
			return nil, fmt.Errorf("disc %q has an explicit hold", key)
		}
		if d.Hold == "" {
			continue
		}
		if !c.LegacyDiscFragment(key) || !localKey(key) {
			return nil, fmt.Errorf("unresolved disc %q: %s", key, d.Hold)
		}
		pending[legacyEntryHold(key, d)] = true
	}
	note := struct {
		Source  string     `yaml:"source"`
		Reasons []string   `yaml:"reasons"`
		Default *yaml.Node `yaml:"default_release,omitempty"`
	}{Source: deferredDiscSource, Reasons: slices.Clone(c.Holds)}
	def := c.Game.Extra["default_release"]
	if def.Kind == yaml.ScalarNode && def.Tag != "!!null" {
		if c.LegacyDiscFragment(def.Value) {
			pending[fmt.Sprintf("default_release: %q has no playable release", def.Value)] = true
			note.Default = &def
		} else if ambiguity := c.ambiguousDefault(); ambiguity != nil {
			pending[ambiguity.Error()] = true
			note.Default = &def
		}
	}
	for _, reason := range c.Holds {
		if !pending[reason] {
			return nil, fmt.Errorf("unresolved v1 record: %s", reason)
		}
		delete(pending, reason)
	}
	if len(pending) != 0 {
		return nil, fmt.Errorf("stale v1 disc holds")
	}
	slices.Sort(note.Reasons)
	var node yaml.Node
	if err := node.Encode(note); err != nil {
		return nil, err
	}
	next := *c
	next.Holds = nil
	next.Game.Extra = maps.Clone(c.Game.Extra)
	if next.Game.Extra == nil {
		next.Game.Extra = Extras{}
	}
	next.Game.Extra["migration_review"] = node
	return &next, nil
}
