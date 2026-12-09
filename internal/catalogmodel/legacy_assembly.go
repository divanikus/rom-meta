package catalogmodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// WithLegacyDiscSets prepares a v1 view for PreviewV2 after companion
// resolution. The caller establishes the numbering and membership evidence.
// Each proposed release must consume only unresolved local discs, and together
// they must account for every fragment. Keep the parsed documents immutable.
func (c *Card) WithLegacyDiscSets(sets map[string]*Release) (*Card, error) {
	return c.withLegacyDiscSets(sets, false, "", nil, nil)
}

// WithReviewedLegacyDiscSets also permits boot choices, optional slots, alternatives
// and sharing local original discs. Every new set must still resolve at
// least one original fragment. Never reinterpret an ordinary release or
// a disc known only through a companion card as a local set member.
func (c *Card) WithReviewedLegacyDiscSets(sets map[string]*Release) (*Card, error) {
	return c.WithReviewedLegacyDiscSetsDefault(sets, "")
}

// WithReviewedLegacyDiscSetsDefault resolves a shared physical default only
// after validating the complete set proposal. An empty choice keeps inference.
func (c *Card) WithReviewedLegacyDiscSetsDefault(sets map[string]*Release, defaultRelease string) (*Card, error) {
	return c.withLegacyDiscSets(sets, true, defaultRelease, nil, nil)
}

// WithReviewedLegacyDefault resolves only the current ambiguous default hold.
// Keep the original physical reference and all set boot choices intact.
func (c *Card) WithReviewedLegacyDefault(defaultRelease string) (*Card, error) {
	ambiguity := c.ambiguousDefault()
	if ambiguity == nil {
		return nil, fmt.Errorf("default_release choice requires a shared v1 default disc")
	}
	if len(c.Inventory) > 0 || len(c.Holds) != 1 || c.Holds[0] != ambiguity.Error() {
		return nil, fmt.Errorf("unresolved or stale v1 records prevent default_release selection")
	}
	if defaultRelease == "" {
		return nil, ambiguity
	}
	if !slices.Contains(ambiguity.Owners, defaultRelease) {
		return nil, fmt.Errorf("invalid choice %q for %w", defaultRelease, ambiguity)
	}
	next := *c
	next.Holds = nil
	next.Game.DefaultEdition = "base"
	next.Game.Editions = maps.Clone(c.Game.Editions)
	base := *c.Game.Editions["base"]
	base.DefaultRelease = defaultRelease
	next.Game.Editions["base"] = &base
	return &next, nil
}

func (c *Card) withLegacyDiscSets(sets map[string]*Release, reviewed bool, defaultRelease string, companions map[string]*Card, remaining []string) (*Card, error) {
	if c == nil || c.Version != 1 || c.Game.Editions["base"] == nil || len(sets) == 0 {
		return nil, fmt.Errorf("expected a v1 card and proposed disc sets")
	}
	if len(c.Inventory) != 0 {
		return nil, fmt.Errorf("unresolved v1 inventory requires review")
	}

	// Copy only the projection state changed by assembly and default selection.
	// Unaffected source, variant and fingerprint links still name physical discs.
	next := *c
	next.Game.Discs = maps.Clone(c.Game.Discs)
	base := *c.Game.Editions["base"]
	base.Releases = maps.Clone(base.Releases)
	next.Game.Editions = maps.Clone(c.Game.Editions)
	next.Game.Editions["base"] = &base

	reserved := map[string]bool{}
	reserve := func(key string, legacy []string) {
		reserved[strings.ToLower(key)] = true
		for _, name := range legacy {
			reserved[strings.ToLower(name)] = true
		}
	}
	for key, e := range c.Game.Editions {
		reserve(key, nil)
		for name, r := range e.Releases {
			reserve(name, r.LegacyKeys)
		}
	}
	for key, v := range c.Game.Variants {
		reserve(key, v.LegacyKeys)
	}
	fragments := 0
	for key, d := range c.Game.Discs {
		reserve(key, d.LegacyKeys)
		if c.LegacyDiscFragment(key) {
			fragments++
		}
	}

	shared := map[string]bool{}
	if reviewed {
		for _, r := range base.Releases {
			if r.DiscSet == nil {
				continue
			}
			for _, slot := range r.DiscSet.Discs {
				if slot.Card == "" {
					shared[slot.Disc] = true
					for _, alt := range slot.Alternatives {
						shared[alt] = true
					}
				}
			}
		}
	}

	inventories := map[string]string{}
	g := graph{owners: map[*Entry]string{}, folders: companions}
	cleared := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(sets)) {
		r := sets[name]
		if !localKey(name) || reserved[strings.ToLower(name)] || r == nil || r.DiscSet == nil || (!reviewed && r.DiscSet.Boot != nil) || len(r.LegacyKeys) != 0 {
			return nil, fmt.Errorf("invalid or conflicting proposed set %q", name)
		}
		reserve(name, nil)
		var members []string
		hasFragment := false
		external, localRequired := false, false
		for _, slot := range r.DiscSet.Discs {
			if slot.Optional && !reviewed {
				return nil, fmt.Errorf("set %q requires review for optional slots", name)
			}
			if slot.Card != "" {
				if err := c.checkReviewedCompanion(slot, companions); err != nil {
					return nil, fmt.Errorf("set %q: %w", name, err)
				}
				external = true
				members = append(members, slot.Card+"\x01"+slot.Disc)
				continue
			}
			localRequired = localRequired || !slot.Optional
			if !reviewed && len(slot.Alternatives) > 0 {
				return nil, fmt.Errorf("set %q requires local members with approved alternatives", name)
			}
			for _, key := range append([]string{slot.Disc}, slot.Alternatives...) {
				members = append(members, key)
				if shared[key] {
					continue
				}
				if !c.LegacyDiscFragment(key) || (!reviewed && !next.LegacyDiscFragment(key)) {
					return nil, fmt.Errorf("set %q cannot use disc %q", name, key)
				}
				hasFragment = true
				entry := *c.Game.Discs[key]
				cleared[legacyEntryHold(key, &entry)] = true
				entry.Hold = ""
				next.Game.Discs[key] = &entry
			}
		}
		if external && !localRequired {
			return nil, fmt.Errorf("set %q needs a required local disc", name)
		}
		if !hasFragment {
			return nil, fmt.Errorf("set %q resolves no disc fragments", name)
		}
		if err := g.payload(&next, r); err != nil {
			return nil, fmt.Errorf("set %q: %w", name, err)
		}
		if reviewed {
			// A second name, slot order or preferred pressing cannot
			// distinguish two sets with the same physical inventory.
			slices.Sort(members)
			id := strings.Join(members, "\x00") // localKey rejects control characters
			if other, ok := inventories[id]; ok {
				return nil, fmt.Errorf("sets %q and %q use the same discs", name, other)
			}
			inventories[id] = name
		}
		rel, set := *r, *r.DiscSet
		set.Discs = slices.Clone(set.Discs)
		for i := range set.Discs {
			set.Discs[i].Alternatives = slices.Clone(set.Discs[i].Alternatives)
		}
		if set.Boot != nil {
			boot := *set.Boot
			set.Boot = &boot
		}
		rel.DiscSet = &set
		base.Releases[name] = &rel
	}

	// An explicit native remainder accounts for exactly the fragments
	// that still have their original hold after assembly. Validate their
	// original reasons together with the resolved ones below.
	var retained []string
	for _, key := range remaining {
		if !next.LegacyDiscFragment(key) {
			return nil, fmt.Errorf("unknown or consumed remaining disc %q", key)
		}
		reason := legacyEntryHold(key, next.Game.Discs[key])
		if cleared[reason] {
			return nil, fmt.Errorf("duplicate remaining disc %q", key)
		}
		cleared[reason] = true
		retained = append(retained, reason)
	}
	if len(cleared) != fragments {
		return nil, fmt.Errorf("proposed sets must cover every unresolved disc fragment")
	}

	// Recheck only a consumed fragment or a known ambiguity against the
	// complete proposal. Assembly cannot repair an unrelated stale default.
	if reviewed {
		if ambiguity := c.ambiguousDefault(); ambiguity != nil {
			cleared[ambiguity.Error()] = true
		}
	}
	if def, ok := c.Game.Extra["default_release"]; ok && c.LegacyDiscFragment(def.Value) {
		cleared[fmt.Sprintf("default_release: %q has no playable release", def.Value)] = true
	}
	for _, reason := range c.Holds {
		if !cleared[reason] {
			return nil, fmt.Errorf("unresolved v1 record: %s", reason)
		}
		delete(cleared, reason)
	}
	if len(cleared) > 0 {
		return nil, fmt.Errorf("stale v1 fragment holds")
	}
	next.Holds = nil
	legacyDefault(&next)
	if remaining != nil {
		return next.keepPendingReview(defaultRelease, retained)
	}
	if defaultRelease != "" {
		return next.WithReviewedLegacyDefault(defaultRelease)
	}
	if len(next.Holds) > 0 {
		if ambiguity := next.ambiguousDefault(); ambiguity != nil {
			return nil, fmt.Errorf("disc assembly: %w", ambiguity)
		}
		return nil, fmt.Errorf("disc assembly: %s", strings.Join(next.Holds, ", "))
	}
	return &next, nil
}
