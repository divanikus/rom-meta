package catalogmodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// WithReviewedLegacyMain changes only the v1 projection of an explicitly
// selected ordinary release. The caller verifies its role and evidence.
// Leave a fragment hold until the proposed set actually consumes the disc.
func (c *Card) WithReviewedLegacyMain(key string) (*Card, error) {
	if c == nil || c.Version != 1 || c.Game.Editions["base"] == nil || !localKey(key) ||
		c.Game.AddonFor != nil || len(c.Inventory) != 0 {
		return nil, fmt.Errorf("expected a v1 card and ordinary main release")
	}
	r := c.Game.Editions["base"].Releases[key]
	entry := c.legacyCandidates[key]
	if r == nil || entry == nil || c.Game.Discs[key] != nil || r.DiscSet != nil || r.MAME != nil || r.ScummVM != nil || r.Other != nil || entry.Hold != "" {
		return nil, fmt.Errorf("expected an ordinary v1 main release for %q", key)
	}
	if _, held := entry.Extra["hold"]; held {
		return nil, fmt.Errorf("main release %q has an explicit hold", key)
	}
	next := *c
	next.Holds = slices.Clone(c.Holds)
	next.legacyCandidates = maps.Clone(c.legacyCandidates)
	next.Game.Discs = maps.Clone(c.Game.Discs)
	next.Game.Editions = maps.Clone(c.Game.Editions)
	base := *c.Game.Editions["base"]
	base.Releases = maps.Clone(base.Releases)
	next.Game.Editions["base"] = &base
	disc := *entry
	disc.Hold = legacyDiscHold
	next.Holds = append(next.Holds, legacyEntryHold(key, &disc))
	promoteLegacyDisc(&next, key, &disc)
	return &next, nil
}

// WithReviewedLegacyCompanion prepares one previously unassigned disc on
// its original card. The platform review must account for each designation
// with an exact external slot before either card may be published.
func (c *Card) WithReviewedLegacyCompanion(key string) (*Card, error) {
	if c == nil || !localKey(key) || !c.LegacyDiscFragment(key) || c.Game.Editions["base"] == nil ||
		c.Game.AddonFor != nil || len(c.Inventory) != 0 {
		return nil, fmt.Errorf("expected an unresolved v1 companion disc for %q", key)
	}
	entry := *c.Game.Discs[key]
	if _, held := entry.Extra["hold"]; held {
		return nil, fmt.Errorf("companion disc %q has an explicit hold", key)
	}
	reason := legacyEntryHold(key, &entry)
	i := slices.Index(c.Holds, reason)
	if i < 0 || slices.Contains(c.Holds[i+1:], reason) {
		return nil, fmt.Errorf("stale companion disc hold for %q", key)
	}
	next := *c
	next.Game.Extra = maps.Clone(c.Game.Extra)
	next.Game.Discs = maps.Clone(c.Game.Discs)
	next.Game.Discs[key] = &entry
	next.Holds = slices.Clone(c.Holds)
	next.reviewedCompanions = maps.Clone(c.reviewedCompanions)
	if next.reviewedCompanions == nil {
		next.reviewedCompanions = make(map[string]bool)
	}
	next.reviewedCompanions[key] = true
	resolveLegacyCompanion(&next, key)
	return &next, nil
}

// WithReviewedLegacyCompanionSets permits external positions only when
// the exact sibling and physical key were explicitly prepared for review.
// A full platform Validate is still required after all cards are projected.
func (c *Card) WithReviewedLegacyCompanionSets(sets map[string]*Release, defaultRelease string, companions map[string]*Card) (*Card, error) {
	return c.withLegacyDiscSets(sets, true, defaultRelease, companions, nil)
}

func (c *Card) checkReviewedCompanion(slot Disc, owners map[string]*Card) error {
	owner := owners[slot.Card]
	if owner == nil || owner.Version != 1 || !cardFolder(slot.Card) || owner.Folder != slot.Card || strings.EqualFold(slot.Card, c.Folder) ||
		len(slot.Alternatives) > 0 || !owner.reviewedCompanions[slot.Disc] || owner.Game.Discs[slot.Disc] == nil || owner.Game.Discs[slot.Disc].Hold != "" {
		return fmt.Errorf("expected an explicitly reviewed companion disc %q on %q", slot.Disc, slot.Card)
	}
	return nil
}
