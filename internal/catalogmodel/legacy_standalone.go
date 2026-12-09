package catalogmodel

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"rommeta/internal/catalogyaml"
)

// WithStandaloneDiscs promotes only reviewed numbered fragments in a resolved
// v1 view. A companion or accepted set member is no longer a fragment. Leave
// unrelated holds in place for subsequent assembly and PreviewV2.
func (c *Card) WithStandaloneDiscs(keys []string) (*Card, error) {
	return c.standaloneDiscs(keys, false)
}

var standaloneRole = regexp.MustCompile(`^(.+) \((Bonus Disc|Trailer Disc|Movie Disc|Install Disc)\)( \(Rev [0-9]+\))?$`)

// NativeStandaloneRole recognizes exact unnumbered Redump suffixes only.
// This is an eligibility check for explicit decisions, never a proposal.
func NativeStandaloneRole(key string) (base, role string) {
	m := standaloneRole.FindStringSubmatch(key)
	if m == nil || m[3] != "" && m[2] != "Install Disc" {
		return "", ""
	}
	return m[1], m[2]
}

// WithNativeStandaloneDiscs additionally allows an explicitly reviewed
// unnumbered release. Add-ons, alternate pressings and v1 remain numbered only.
func (c *Card) WithNativeStandaloneDiscs(keys []string) (*Card, error) {
	if !c.IsNativeReview() {
		return nil, fmt.Errorf("expected a native review inventory")
	}
	return c.standaloneDiscs(keys, true)
}

func (c *Card) standaloneDiscs(keys []string, allowRole bool) (*Card, error) {
	next, selected, err := c.prepareFragments(keys, allowRole)
	if err != nil {
		return nil, err
	}
	for key := range selected {
		delete(next.Game.Discs, key)
		next.Game.Editions["base"].Releases[key] = legacyRelease(c.Game.Discs[key])
	}
	legacyDefault(next)
	next.remapLegacyLinks(selected, false)
	return next, nil
}

// Prepare an independent projection for an explicit list of numbered
// fragments. Callers must replace or remove each selected entry and then
// recompute the legacy default after all membership changes.
func (c *Card) prepareNumberedFragments(keys []string) (*Card, map[string]bool, error) {
	return c.prepareFragments(keys, false)
}

func (c *Card) prepareFragments(keys []string, allowRole bool) (*Card, map[string]bool, error) {
	if c == nil || c.Version != 1 || c.Game.Editions["base"] == nil || c.Game.Editions["base"].Releases == nil || len(keys) == 0 {
		return nil, nil, fmt.Errorf("expected a v1 card and numbered disc keys")
	}
	next := *c
	next.Game.Discs = maps.Clone(c.Game.Discs)
	base := *c.Game.Editions["base"]
	base.Releases = maps.Clone(base.Releases)
	next.Game.Editions = maps.Clone(c.Game.Editions)
	next.Game.Editions["base"] = &base

	selected := map[string]bool{}
	cleared := map[string]bool{}
	for _, key := range keys {
		if selected[key] || !localKey(key) || !c.LegacyDiscFragment(key) || base.Releases[key] != nil {
			return nil, nil, fmt.Errorf("expected a distinct unresolved disc fragment for %q", key)
		}
		entry := next.Game.Discs[key]
		tags := entry.Extra["tags"]
		if stem, role := NativeStandaloneRole(key); allowRole && role != "" {
			if entry.Authority["source"].Value != "redump" || entry.Authority["entry_name"].Value != key || legacyDiscFragment(stem) {
				return nil, nil, fmt.Errorf("conflicting standalone identity for %q", key)
			}
		} else if !numberedLegacyDisc(key) && !numberedLegacyDisc(entry.Authority["entry_name"].Value) && !slices.ContainsFunc(catalogyaml.Strings(&tags), numberedLegacyDisc) {
			return nil, nil, fmt.Errorf("numbered disc %q lacks an explicit number", key)
		}
		if _, ok := entry.Extra["hold"]; ok {
			return nil, nil, fmt.Errorf("numbered disc %q has an explicit hold", key)
		}
		selected[key] = true
		cleared[legacyEntryHold(key, entry)] = true
	}
	// Only the selected physical default can gain a new playable owner.
	if def, ok := c.Game.Extra["default_release"]; ok && selected[def.Value] {
		cleared[fmt.Sprintf("default_release: %q has no playable release", def.Value)] = true
	}
	next.Holds = nil
	for _, reason := range c.Holds {
		if cleared[reason] {
			delete(cleared, reason)
			continue
		}
		next.Holds = append(next.Holds, reason)
	}
	if len(cleared) != 0 {
		return nil, nil, fmt.Errorf("stale numbered disc holds")
	}
	return &next, selected, nil
}

// Preserve raw provider evidence so MigrateSources can revalidate each scope.
// Clone every reference that changes, including targets in shared matches.
func (c *Card) remapLegacyLinks(selected map[string]bool, toDisc bool) {
	nextMap := func(edition, release, disc string) (string, string, string) {
		if toDisc && edition == "base" && selected[release] {
			return "", "", release
		}
		if !toDisc && selected[disc] {
			return "base", disc, ""
		}
		return edition, release, disc
	}
	c.Fingerprints.Items = slices.Clone(c.Fingerprints.Items)
	for i := range c.Fingerprints.Items {
		f := &c.Fingerprints.Items[i]
		f.Edition, f.Release, f.Disc = nextMap(f.Edition, f.Release, f.Disc)
	}
	c.Game.Variants = maps.Clone(c.Game.Variants)
	for key, v := range c.Game.Variants {
		if b := v.BasedOn; b != nil {
			variant, base := *v, *b
			base.Edition, base.Release, base.Disc = nextMap(b.Edition, b.Release, b.Disc)
			variant.BasedOn = &base
			c.Game.Variants[key] = &variant
		}
	}
	c.Game.Sources = maps.Clone(c.Game.Sources)
	for key, src := range c.Game.Sources {
		src.Matches = slices.Clone(src.Matches)
		for i := range src.Matches {
			m := &src.Matches[i]
			m.Targets = slices.Clone(m.Targets)
			for j := range m.Targets {
				t := &m.Targets[j]
				t.Edition, t.Release, t.Disc = nextMap(t.Edition, t.Release, t.Disc)
			}
		}
		c.Game.Sources[key] = src
	}
}
