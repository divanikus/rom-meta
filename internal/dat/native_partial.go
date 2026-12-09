package dat

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	cm "rommeta/internal/catalogmodel"
)

// Only complete local sets may be selected in a partial review. All
// operations reorganizing other ownership stay on the complete path.
func projectPartialReview(parent *cm.Card, row discReview) (*cm.Card, []DiscSetDecision, error) {
	if len(row.RemainingDiscs) == 0 || len(row.Sets) == 0 || row.AddonFor != nil || len(row.AddAlternatives)+len(row.Standalone) != 0 {
		return nil, nil, fmt.Errorf("remaining_discs requires local sets and a nonempty remainder")
	}
	if row.DefaultRelease != "" && !slices.ContainsFunc(row.Sets, func(s reviewSet) bool { return s.Name == row.DefaultRelease }) {
		return nil, nil, fmt.Errorf("partial default_release must identify a proposed set")
	}
	for _, s := range row.Sets {
		if s.Boot != nil {
			return nil, nil, fmt.Errorf("partial review cannot select boot media")
		}
		for _, d := range s.Discs {
			if d.Card != "" || d.Source != "" || d.Main || len(d.Alternatives) != 0 || !parent.LegacyDiscFragment(d.Disc) {
				return nil, nil, fmt.Errorf("partial review requires deferred local members, got %q", d.Disc)
			}
		}
	}
	next, actions, err := resolveReviewedSubset(parent, row.Sets, row.DefaultRelease, row.RemainingDiscs)
	if err != nil {
		return nil, nil, err
	}
	if row.DefaultRelease != "" {
		d, err := markReviewedDefault(next, row.DefaultRelease)
		if err != nil {
			return nil, nil, err
		}
		actions = append(actions, d)
	}
	return next, actions, nil
}

// ValidatePartialReview replays newly declared local sets against the
// original inventory. Undo and redo never need the external review file.
// The caller validates both platform graphs, including incoming links.
func ValidatePartialReview(before, after *cm.Card) error {
	if before == nil || after == nil || before.Folder != after.Folder || !before.HasDeferredDiscs() || !after.HasDeferredDiscs() {
		return fmt.Errorf("expected a partial review on one deferred card")
	}
	parent, err := cm.ReviewInventory(before)
	if err != nil {
		return err
	}
	if _, err := cm.ReviewInventory(after); err != nil {
		return err
	}
	base := after.Game.Editions["base"]
	if base == nil {
		return fmt.Errorf("missing partial review edition")
	}
	choice, _, err := replayDefault(parent, after)
	if err != nil {
		return err
	}
	row := discReview{DefaultRelease: choice}
	for _, name := range slices.Sorted(maps.Keys(base.Releases)) {
		if parent.Game.Editions["base"].Releases[name] != nil {
			continue
		}
		r := base.Releases[name]
		if r == nil || r.DiscSet == nil {
			return fmt.Errorf("unexpected partial release %q", name)
		}
		ds := r.DiscSet
		s := reviewSet{Name: name, Expected: len(ds.Discs), Boot: ds.Boot}
		for _, d := range ds.Discs {
			s.Discs = append(s.Discs, reviewSlot{Card: d.Card, Disc: d.Disc, Number: d.Number, Optional: d.Optional, Alternatives: d.Alternatives})
		}
		row.Sets = append(row.Sets, s)
	}
	for name := range after.Game.Discs {
		if after.DeferredFragment(name) {
			row.RemainingDiscs = append(row.RemainingDiscs, name)
		}
	}
	next, _, err := projectPartialReview(parent, row)
	if err != nil {
		return err
	}
	rendered, err := cm.FinishReview(next)
	if err != nil {
		return err
	}
	want, wantFP := rendered.OriginalDocuments()
	got, gotFP := after.OriginalDocuments()
	if !bytes.Equal(want, got) || !bytes.Equal(wantFP, gotFP) {
		return fmt.Errorf("partial review does not reproduce the recorded documents")
	}
	return nil
}
