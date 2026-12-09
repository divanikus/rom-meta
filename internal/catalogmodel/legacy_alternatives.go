package catalogmodel

import (
	"fmt"
	"maps"
	"slices"
)

// LegacyAlternative identifies one reviewed pressing for an existing local
// set. Set is the projected release key, including any disambiguating suffix.
type LegacyAlternative struct {
	Set    string
	Number int
	Disc   string
}

// WithLegacyAlternatives appends physical discs without reordering or
// replacing existing members. The caller checks the authority evidence
// against the slot. Unresolved siblings still block PreviewV2.
func (c *Card) WithLegacyAlternatives(additions []LegacyAlternative) (*Card, error) {
	keys := make([]string, len(additions))
	for i, a := range additions {
		keys[i] = a.Disc
	}
	next, _, err := c.prepareNumberedFragments(keys)
	if err != nil {
		return nil, err
	}
	base := next.Game.Editions["base"]
	g := graph{owners: map[*Entry]string{}}
	for _, a := range additions {
		r := base.Releases[a.Set]
		if !localKey(a.Set) || r == nil || r.DiscSet == nil || !slices.Contains(r.LegacyKeys, a.Set) && r.Extra["legacy_disc_set_key"].Value == "" {
			return nil, fmt.Errorf("unknown existing set %q", a.Set)
		}
		if r == c.Game.Editions["base"].Releases[a.Set] {
			if err := g.payload(c, r); err != nil {
				return nil, fmt.Errorf("invalid existing set %q: %w", a.Set, err)
			}
			rel, set := *r, *r.DiscSet
			rel.Extra = maps.Clone(rel.Extra)
			set.Extra = maps.Clone(set.Extra)
			if _, held := set.Extra["hold"]; held {
				return nil, fmt.Errorf("set %q has an explicit hold", a.Set)
			}
			if set.Boot != nil {
				boot := *set.Boot
				set.Boot = &boot
			}
			set.Discs = slices.Clone(set.Discs)
			for i := range set.Discs {
				slot := &set.Discs[i]
				if slot.Card != "" {
					return nil, fmt.Errorf("set %q requires local slots", a.Set)
				}
				slot.Alternatives = slices.Clone(slot.Alternatives)
				slot.Extra = maps.Clone(slot.Extra)
			}
			rel.DiscSet = &set
			r = &rel
			base.Releases[a.Set] = r
		}
		slots := r.DiscSet.Discs
		i := slices.IndexFunc(slots, func(d Disc) bool { return d.Number == a.Number })
		if i < 0 {
			return nil, fmt.Errorf("unknown slot %d in set %q", a.Number, a.Set)
		}
		slot := &slots[i]
		if _, held := slot.Extra["hold"]; held {
			return nil, fmt.Errorf("slot %d in set %q has an explicit hold", a.Number, a.Set)
		}
		if _, held := c.Game.Discs[slot.Disc].Extra["hold"]; held {
			return nil, fmt.Errorf("preferred disc %q has an explicit hold", slot.Disc)
		}
		entry := *c.Game.Discs[a.Disc]
		entry.Hold = ""
		next.Game.Discs[a.Disc] = &entry
		slot.Alternatives = append(slot.Alternatives, a.Disc)
	}
	legacyDefault(next)
	return next, nil
}
