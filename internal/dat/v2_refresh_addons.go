package dat

import (
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
)

// An independently published add-on may still arrive as a group of numbered
// Redump fragments. A confirmed release keeps ownership only while the whole
// source inventory and each exact authority name still agree.
func (old *v2Asset) addonOrphan(fresh *v2Asset) bool {
	if old.card.Game.AddonFor == nil || old.target.Release == "" || fresh.target.Disc == "" ||
		old.source != "redump" || fresh.source != old.source || old.name != fresh.name {
		return false
	}
	prev := old.card.Game.Editions[old.target.Edition].Releases[old.target.Release]
	next := fresh.card.Game.Discs[fresh.target.Disc]
	return prev.Authority["entry_name"].Value == old.name && next.Authority["entry_name"].Value == old.name &&
		next.Hold != "" && v2Field(next.Extra, "inference", "rule") == discRuleV2 && v2Field(next.Extra, "inference", "hold") == next.Hold
}

// New DAT groupings may give each numbered volume its own temporary
// folder. Never turn that inference into an ownership change, or inherit
// a reviewed placement for a newly published volume.
func checkAddonGrouping(fresh *v2Index, matches map[*v2Asset]*v2Asset) []string {
	type family struct{ source, stem, region string }
	series := func(a *v2Asset) (family, bool) {
		m := volumeKey.FindStringSubmatch(a.name)
		if m == nil {
			return family{}, false
		}
		return family{a.source, strings.ToLower(m[1]), strings.ToLower(m[2])}, true
	}
	incoming := map[*cm.Card]*cm.Card{}
	volumes := map[family]bool{}
	for _, a := range fresh.assets {
		b := matches[a]
		if b == nil || b.card.Game.AddonFor == nil {
			continue
		}
		incoming[a.card] = b.card
		if key, ok := series(a); ok && b.target.Release != "" {
			volumes[key] = true
		}
	}
	if len(incoming) == 0 {
		return nil
	}
	var conflicts []string
	for _, a := range fresh.assets {
		dst := incoming[a.card]
		b := matches[a]
		if dst != nil && (b == nil || b.card != dst) {
			conflicts = append(conflicts, a.describe()+": add-on source membership changed, review placement")
		} else if key, ok := series(a); ok && volumes[key] && b == nil {
			conflicts = append(conflicts, a.describe()+": new numbered add-on volume requires review")
		}
	}
	slices.Sort(conflicts)
	return conflicts
}
