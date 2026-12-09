package dat

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

const companionRule = "reviewed-companion-set-v1"

type crossResult struct {
	card      *cm.Card
	decisions []DiscSetDecision
	err       error
}

// MigrationSource is the review binding for the two original v1 documents.
// An automatically eligible parent may have no row in the exception template.
func MigrationSource(c *cm.Card) string { return reviewSource(c) }

// Resolve the complete group before projecting any participant, independent
// of platform or YAML order. The parent's signed-off row is the only decision
// for all affected cards. No implicit donor selection or transitive changes.
func (r *MigrationReview) prepareCross(legacy map[string]*cm.Card) error {
	r.cross = map[string]crossResult{}
	for _, folder := range slices.Sorted(maps.Keys(r.discs)) {
		row := r.discs[folder]
		sources := map[string]*cm.Card{}
		for _, s := range row.Sets {
			for _, d := range s.Discs {
				if d.Card == "" {
					continue
				}
				peer := legacy[d.Card]
				if peer == nil || d.Card == folder || r.discs[d.Card].Game != "" || r.cross[d.Card].card != nil || len(r.Editions[d.Card]) != 0 {
					return fmt.Errorf("unknown or conflicting companion %q for %q", d.Card, folder)
				}
				if d.Source != reviewSource(peer) {
					return fmt.Errorf("stale companion source_sha256 for %q", d.Card)
				}
				sources[d.Card] = peer
			}
		}
		if len(sources) == 0 {
			continue
		}
		if legacy[folder] == nil || len(r.Editions[folder]) != 0 || row.AddonFor != nil || len(row.Standalone)+len(row.AddAlternatives) > 0 || row.DefaultRelease != "" {
			return fmt.Errorf("expected a dedicated companion set review for %q", folder)
		}
		results, err := resolveCross(legacy[folder], row, sources)
		if err != nil {
			// A bad or pending group blocks all its participants, including donors
			// which could otherwise assemble automatically.
			for name, c := range sources {
				r.cross[name] = crossResult{card: c, err: err}
			}
			r.cross[folder] = crossResult{card: legacy[folder], err: err}
			continue
		}
		maps.Copy(r.cross, results)
	}
	return nil
}

func resolveCross(parent *cm.Card, row discReview, sources map[string]*cm.Card) (map[string]crossResult, error) {
	if !row.Confirmed {
		return nil, fmt.Errorf("companion review for %q pending confirmation", row.Game)
	}
	return previewCompanionGroup(parent, row, sources)
}

// Model a hypothetical group without publishing or approving its members.
func previewCompanionGroup(parent *cm.Card, row discReview, sources map[string]*cm.Card) (map[string]crossResult, error) {
	return assembleCompanions(parent, row, sources, false)
}
func assembleCompanions(parent *cm.Card, row discReview, sources map[string]*cm.Card, native bool) (map[string]crossResult, error) {
	prepared := maps.Clone(sources)
	sets := map[string]*cm.Release{}
	var decisions []DiscSetDecision
	for _, s := range row.Sets {
		if sets[s.Name] != nil || s.Expected != len(s.Discs) || s.Expected < 2 || s.Expected > 32 {
			return nil, fmt.Errorf("duplicate or incomplete companion set %q", s.Name)
		}
		ds := &cm.DiscSet{Boot: s.Boot}
		decision := DiscSetDecision{Card: row.Game, Name: s.Name, Status: "assembled", Boot: s.Boot, Reason: companionRule}
		for _, d := range s.Discs {
			if d.Main || len(d.Alternatives) > 0 {
				return nil, fmt.Errorf("companion set %q requires exact disc keys without main or alternatives", s.Name)
			}
			owner := parent
			if d.Card != "" {
				owner = sources[d.Card]
				if owner == nil || !owner.LegacyDiscFragment(d.Disc) {
					return nil, fmt.Errorf("expected unresolved companion disc %q on %q", d.Disc, d.Card)
				}
				if prepared[d.Card].LegacyDiscFragment(d.Disc) {
					updated, err := prepared[d.Card].WithReviewedLegacyCompanion(d.Disc)
					if err != nil {
						return nil, err
					}
					prepared[d.Card] = updated
				}
			}
			entry := owner.Game.Discs[d.Disc]
			if entry == nil {
				return nil, fmt.Errorf("unknown disc %q on %q", d.Disc, owner.Folder)
			}
			part, err := reviewPart(entry, d.Disc, d.Number, s.Expected)
			if err != nil {
				return nil, err
			}
			ds.Discs = append(ds.Discs, cm.Disc{Number: d.Number, Disc: d.Disc, Card: d.Card, Optional: d.Optional, Label: part.label, Role: part.role})
			decision.Members = append(decision.Members, DiscSetMember{Card: owner.Folder, Release: d.Disc, Slot: d.Number, Optional: d.Optional})
		}
		// Bind membership and every source document, including the peer's
		// fingerprints. Migration replay uses the original v1 source hashes.
		digest, err := discSetDigest(s.Name, []any{row.Game, row.Source, s, ds})
		if err != nil {
			return nil, err
		}
		var marker yaml.Node
		if err = marker.Encode(map[string]string{"rule": companionRule, "declaration_sha256": digest}); err != nil {
			return nil, err
		}
		ds.Extra = cm.Extras{"inference": marker}
		rel := v2Release(s.Name)
		rel.DiscSet = ds
		sets[s.Name] = rel
		decisions = append(decisions, decision)
	}
	var next *cm.Card
	var err error
	if native && len(parent.Holds) == 0 {
		next, err = extendCompanionOwner(parent, sets)
	} else {
		next, err = parent.WithReviewedLegacyCompanionSets(sets, "", prepared)
	}
	if err != nil {
		return nil, err
	}
	result := map[string]crossResult{row.Game: {card: next, decisions: decisions}}
	for name, peer := range prepared {
		if len(peer.Holds) > 0 || len(peer.Inventory) > 0 {
			return nil, fmt.Errorf("unresolved companion records on %q", name)
		}
		result[name] = crossResult{card: peer}
	}
	// Native callers finish the detached cards and check the full graph together.
	if native {
		return result, nil
	}
	for _, name := range slices.Sorted(maps.Keys(result)) {
		if _, err := cm.PreviewV2(result[name].card, nil); err != nil {
			return nil, fmt.Errorf("companion review %q: %w", name, err)
		}
	}
	return result, nil
}

// VerifyCrossReviews replays all reviewed groups from both journal sides.
// Every participant must have had unresolved fragments. Compare complete
// documents so a change to an independent release, a physical owner or a
// provider target cannot slip through a set-only comparison.
func VerifyCrossReviews(legacy map[string]*cm.Card, native []*cm.Card) (map[string]bool, error) {
	r := MigrationReview{discs: map[string]discReview{}}
	for _, c := range native {
		for _, ed := range c.Game.Editions {
			for name, rel := range ed.Releases {
				ds := rel.DiscSet
				if ds == nil || v2Field(ds.Extra, "inference", "rule") != companionRule {
					continue
				}
				old := legacy[c.Folder]
				if old == nil {
					return nil, fmt.Errorf("missing legacy parent %q", c.Folder)
				}
				row := r.discs[c.Folder]
				if row.Game == "" {
					row = discReview{Game: c.Folder, Confirmed: true, Source: reviewSource(old)}
				}
				set := reviewSet{Name: name, Boot: ds.Boot, Expected: len(ds.Discs)}
				for _, d := range ds.Discs {
					slot := reviewSlot{Number: d.Number, Card: d.Card, Disc: d.Disc, Optional: d.Optional, Alternatives: d.Alternatives}
					if d.Card != "" {
						peer := legacy[d.Card]
						if peer == nil {
							return nil, fmt.Errorf("missing legacy companion %q", d.Card)
						}
						slot.Source = reviewSource(peer)
					}
					set.Discs = append(set.Discs, slot)
				}
				row.Sets = append(row.Sets, set)
				r.discs[c.Folder] = row
			}
		}
	}
	if err := r.prepareCross(legacy); err != nil {
		return nil, err
	}
	verified := map[string]bool{}
	for _, c := range native {
		res, ok := r.cross[c.Folder]
		if !ok {
			continue
		}
		if res.err != nil {
			return nil, res.err
		}
		next, err := cm.PreviewV2(res.card, nil)
		if err != nil {
			return nil, err
		}
		g, f, err := cm.EncodePreview(next)
		if err != nil {
			return nil, err
		}
		actualG, actualF, err := cm.EncodePreview(c)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(g, actualG) || !bytes.Equal(f, actualF) {
			return nil, fmt.Errorf("companion assembly differs on %q", c.Folder)
		}
		verified[c.Folder] = true
	}
	if len(verified) != len(r.cross) {
		return nil, fmt.Errorf("incomplete reviewed companion group")
	}
	for f := range r.discs {
		if !verified[f] {
			return nil, fmt.Errorf("missing companion reference on %q", f)
		}
	}
	return verified, nil
}
