package catalogmodel

import (
	"fmt"
	"strings"
)

type locatedEntry struct {
	card *Card
	key  string
}

// resolveLegacyCompanions is only used when constructing a platform view.
// Complete all graph checks before clearing provisional fragment holds on
// v1 entries that another card explicitly includes in an accepted set.
func resolveLegacyCompanions(cards []*Card) error {
	companions := map[locatedEntry]bool{}
	if err := validateCards(cards, true, companions); err != nil {
		return err
	}
	for member := range companions {
		resolveLegacyCompanion(member.card, member.key)
	}
	return nil
}

func (g *graph) own(e *Entry, variant string) error {
	if old, exists := g.owners[e]; exists && old != variant {
		return fmt.Errorf("conflicting original or variant disc ownership")
	}
	g.owners[e] = variant
	return nil
}

func (g *graph) payload(c *Card, r *Release) error {
	var count int
	for _, s := range []*Special{r.MAME, r.ScummVM, r.Other} {
		if s != nil {
			count++
		}
	}
	if r.Other != nil && strings.TrimSpace(r.Other.Kind) == "" {
		return fmt.Errorf("other requires a kind")
	}
	if r.DiscSet != nil {
		count++
	}
	if count > 1 {
		return fmt.Errorf("expected at most one payload type")
	}
	if r.DiscSet == nil {
		return nil
	}
	return g.discs(c, r.DiscSet, "")
}

// Keep add-on media out of regular releases, including companion aliases.
func sameAddonScope(a, b *AddonFor) bool {
	return a == b || a != nil && b != nil && a.Card == b.Card
}

func (g *graph) discs(c *Card, set *DiscSet, variant string) error {
	if len(set.Discs) == 0 || len(set.Discs) > 32 {
		return fmt.Errorf("disc_set needs 1-32 slots")
	}
	if len(set.Discs) == 1 && (c.Version != 2 && !c.IsNativeReview() || variant != "") {
		return fmt.Errorf("variant and legacy disc sets need at least two slots")
	}
	start := set.Discs[0].Number
	if start != 0 && start != 1 {
		return fmt.Errorf("disc_set must start at 0 or 1")
	}
	if set.Boot != nil && (*set.Boot < start || *set.Boot >= start+len(set.Discs)) {
		return fmt.Errorf("disc_set boot does not select a slot")
	}
	// Local validation can catch repeated external references even without
	// the companion. Full validation also compares resolved aliases.
	type ref struct{ card, disc string }
	used := map[ref]bool{}
	required := 0
	for _, d := range set.Discs {
		if !d.Optional {
			required++
		} else if set.Boot != nil && *set.Boot == d.Number {
			return fmt.Errorf("disc_set boot selects optional slot %d", d.Number)
		}
	}
	if required == 0 {
		return fmt.Errorf("disc_set needs at least one required slot")
	}
	allowHeader := variant == "" && (len(set.Discs) == 1 || required < len(set.Discs))
	if allowHeader && g.headerMembers == nil {
		g.headerMembers = map[*Entry]bool{}
	}
	for i, d := range set.Discs {
		if d.Number != start+i {
			return fmt.Errorf("noncontiguous disc number %d", d.Number)
		}
		owner := c
		if d.Card != "" {
			// A separately stored optional tour may precede the local
			// game at 1. Keep all other sets anchored on the first disc.
			if i == 0 && !(variant == "" && d.Number == 0 && d.Optional && len(set.Discs) > 1 && set.Discs[1].Card == "" && !set.Discs[1].Optional) {
				return fmt.Errorf("first disc must be local")
			}
			owner = g.folders[d.Card]
			if owner != nil && !sameAddonScope(c.Game.AddonFor, owner.Game.AddonFor) {
				return fmt.Errorf("companion %q crosses an addon_for boundary", d.Card)
			}
			if !cardFolder(d.Card) || owner == c || g.full && owner == nil {
				return fmt.Errorf("missing or invalid companion card %q", d.Card)
			}
		}
		for _, name := range append([]string{d.Disc}, d.Alternatives...) {
			if !localKey(name) {
				return fmt.Errorf("invalid disc %q", name)
			}
			target := ref{d.Card, name}
			if owner != nil {
				key := name
				if owner != c && owner.Game.Discs[name] == nil && g.oldDiscs[owner][name] != "" {
					key = g.oldDiscs[owner][name]
				}
				target = ref{owner.Folder, key}
				e := owner.Game.Discs[key]
				companion := owner != c && owner.Version == 1
				if companion {
					if variant != "" {
						return fmt.Errorf("legacy original disc %q cannot be a variant output", name)
					}
					e = legacyCompanion(owner, key)
				}
				if e == nil || e.Hold != "" && !(companion && e.Hold == legacyDiscHold) {
					return fmt.Errorf("unknown or held disc %q on card %q", name, owner.Folder)
				}
				if err := g.own(e, variant); err != nil {
					return err
				}
				if allowHeader {
					g.headerMembers[e] = true
				}
				if companion && g.companions != nil {
					g.companions[locatedEntry{owner, key}] = true
				}
			}
			if used[target] {
				return fmt.Errorf("repeated disc %q", name)
			}
			used[target] = true
		}
	}
	return nil
}
