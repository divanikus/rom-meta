package dat

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	cm "rommeta/internal/catalogmodel"
)

// The decisions use the same physical keys and slots as a migration review,
// but bind every participant to its current pair of native documents.
type nativeDiscInput struct {
	Platform     string            `yaml:"platform"`
	DiscSets     []discReview      `yaml:"disc_sets"`
	AddonSources map[string]string `yaml:"addon_sources,omitempty"`
}

// ProjectReviewedDiscs resolves a whole batch in memory. Keep the platform
// graph, including cards with incoming references, intact until validation.
func ProjectReviewedDiscs(platform string, cards []*cm.Card, raw []byte) ([]*cm.Card, []DiscSetDecision, error) {
	var form nativeDiscInput
	if err := decodeReviewBytes(raw, &form); err != nil {
		return nil, nil, err
	}
	if form.Platform != platform || len(form.DiscSets) == 0 {
		return nil, nil, fmt.Errorf("expected nonempty reviewed disc decisions for %q", platform)
	}
	byName := map[string]*cm.Card{}
	for _, c := range cards {
		if c == nil || c.Version != 2 || byName[c.Folder] != nil {
			return nil, nil, fmt.Errorf("expected distinct native cards")
		}
		byName[c.Folder] = c
	}
	selected := map[string]*cm.Card{}
	var decisions []DiscSetDecision
	refs := map[string]string{}
	for _, row := range form.DiscSets {
		if !row.Confirmed {
			return nil, nil, fmt.Errorf("disc review for %q requires confirmed: true", row.Game)
		}
		results, err := projectNativeRow(byName, row, refs)
		if err != nil {
			return nil, nil, fmt.Errorf("reviewed discs on %q: %w", row.Game, err)
		}
		for _, name := range slices.Sorted(maps.Keys(results)) {
			if selected[name] != nil {
				return nil, nil, fmt.Errorf("overlapping disc decisions on %q", name)
			}
			res := results[name]
			next, err := cm.FinishReview(res.card)
			if err != nil {
				return nil, nil, fmt.Errorf("reviewed card %q: %w", name, err)
			}
			if next.Folder != name || next.HasDeferredDiscs() != (row.RemainingDiscs != nil) || len(next.Fingerprints.Items) != len(byName[name].Fingerprints.Items) || reviewSource(next) == reviewSource(byName[name]) {
				return nil, nil, fmt.Errorf("incomplete disc review on %q", name)
			}
			selected[name] = next
			for _, d := range res.decisions {
				d.Platform = platform
				decisions = append(decisions, d)
			}
		}
	}
	if !maps.Equal(refs, form.AddonSources) {
		return nil, nil, fmt.Errorf("missing, stale or unused add-on parent source")
	}
	for name := range refs {
		if selected[name] != nil {
			return nil, nil, fmt.Errorf("add-on parent %q cannot also be edited", name)
		}
	}
	graph := slices.Clone(cards)
	for i, c := range graph {
		if n := selected[c.Folder]; n != nil {
			graph[i] = n
		}
	}
	if err := cm.Validate(graph); err != nil {
		return nil, nil, fmt.Errorf("reviewed disc graph: %w", err)
	}
	var changed []*cm.Card
	for _, name := range slices.Sorted(maps.Keys(selected)) {
		changed = append(changed, selected[name])
	}
	return changed, decisions, nil
}

// PreviewLocalDiscDraft only accepts one unconfirmed, same-card proposal.
// No confirmation is synthesized. The planner checks the platform graph
// after combining detached projections.
func PreviewLocalDiscDraft(platform string, c *cm.Card, raw []byte) (*cm.Card, error) {
	var form nativeDiscInput
	if err := decodeReviewBytes(raw, &form); err != nil {
		return nil, err
	}
	if c == nil || form.Platform != platform || len(form.DiscSets) != 1 || len(form.AddonSources) != 0 {
		return nil, fmt.Errorf("expected a single pending local draft")
	}
	row := form.DiscSets[0]
	if row.Confirmed || row.Game != c.Folder || row.AddonFor != nil {
		return nil, fmt.Errorf("expected a pending local review")
	}
	results, err := projectNativeRow(map[string]*cm.Card{c.Folder: c}, row, nil)
	if err != nil {
		return nil, err
	}
	next, err := cm.FinishReview(results[c.Folder].card)
	if err != nil {
		return nil, err
	}
	if next.HasDeferredDiscs() != (row.RemainingDiscs != nil) || len(next.Fingerprints.Items) != len(c.Fingerprints.Items) || reviewSource(next) == reviewSource(c) {
		return nil, fmt.Errorf("incomplete draft")
	}
	if row.RemainingDiscs != nil {
		if err := ValidatePartialReview(c, next); err != nil {
			return nil, err
		}
	}
	return next, nil
}

func projectNativeRow(cards map[string]*cm.Card, row discReview, refs map[string]string) (map[string]crossResult, error) {
	original := cards[row.Game]
	if original == nil || row.Source != reviewSource(original) {
		return nil, fmt.Errorf("unknown card or stale source_sha256")
	}
	parent, err := cm.ReviewInventory(original)
	if err != nil {
		return nil, err
	}
	if row.RemainingDiscs != nil {
		next, actions, err := projectPartialReview(parent, row)
		if err != nil {
			return nil, err
		}
		return map[string]crossResult{row.Game: {card: next, decisions: actions}}, nil
	}
	peers := map[string]*cm.Card{}
	for _, s := range row.Sets {
		if s.Boot != nil {
			return nil, fmt.Errorf("boot selection requires separate review")
		}
		for _, d := range s.Discs {
			if d.Card == "" && d.Source == "" {
				continue
			}
			other := cards[d.Card]
			if other == nil || other == original || !other.DeferredFragment(d.Disc) || d.Source != reviewSource(other) {
				return nil, fmt.Errorf("unknown or stale companion %q", d.Card)
			}
			if peers[d.Card] == nil {
				peers[d.Card], err = cm.ReviewInventory(other)
				if err != nil {
					return nil, err
				}
			}
		}
	}
	if len(peers) > 0 {
		if row.AddonFor != nil || row.DefaultRelease != "" || len(row.AddAlternatives)+len(row.Standalone) > 0 {
			return nil, fmt.Errorf("expected a dedicated companion decision")
		}
		return assembleCompanions(parent, row, peers, true)
	}
	if !original.HasDeferredDiscs() || !row.appliesTo(parent) {
		return nil, fmt.Errorf("expected a complete decision on deferred discs")
	}
	if ref := row.AddonFor; ref != nil {
		base := cards[ref.Card]
		if base == nil || base == original || base.Game.AddonFor != nil || len(ref.Releases) == 0 || row.hasDiscChanges() {
			return nil, fmt.Errorf("expected a distinct add-on parent and exclusive releases")
		}
		refs[ref.Card] = reviewSource(base)
	}
	next, actions, err := resolveDiscReview(parent, row)
	if err != nil {
		return nil, err
	}
	return map[string]crossResult{row.Game: {card: next, decisions: actions}}, nil
}

// A counterpart may already have a complete inferred set. Only extend that
// exact inventory with optional external slots. Never rebuild its release
// metadata, change an original slot, or replace a manual declaration.
func extendCompanionOwner(parent *cm.Card, sets map[string]*cm.Release) (*cm.Card, error) {
	if len(sets) != 1 {
		return nil, fmt.Errorf("expected one existing companion set")
	}
	for name, rel := range sets {
		prev := parent.Game.Editions["base"].Releases[name]
		if prev == nil || prev.DiscSet == nil || prev.DiscSet.Boot != nil || v2Field(prev.DiscSet.Extra, "inference", "rule") != migrationDiscRule || len(prev.DiscSet.Extra["inference"].Content) != 4 {
			return nil, fmt.Errorf("expected an inferred local set %q", name)
		}
		old := prev.DiscSet
		var local []cm.Disc
		for _, d := range rel.DiscSet.Discs {
			if d.Card == "" {
				local = append(local, d)
			} else if !d.Optional {
				return nil, fmt.Errorf("external addition to %q must be optional", name)
			}
		}
		if len(local) == len(rel.DiscSet.Discs) || !reflect.DeepEqual(old.Discs, local) {
			return nil, fmt.Errorf("changed original slots on %q", name)
		}
		old.Discs = rel.DiscSet.Discs
		old.Extra["inference"] = rel.DiscSet.Extra["inference"]
	}
	return parent, nil
}
