package catalogmodel

import (
	"fmt"
	"maps"
)

// WithPartialReview assembles local sets in a detached native review
// inventory. The caller must name every fragment left for a later review.
func (c *Card) WithPartialReview(sets map[string]*Release, choice string, remaining []string) (*Card, error) {
	if !c.IsNativeReview() || len(remaining) == 0 {
		return nil, fmt.Errorf("partial review requires native inventory and nonempty remaining_discs")
	}
	return c.withLegacyDiscSets(sets, true, choice, nil, remaining)
}

// Rebuild the migration note only after accounting for the original holds.
// An unconsumed physical default must keep blocking singleton selection.
func (c *Card) keepPendingReview(choice string, retained []string) (*Card, error) {
	def := c.Game.Extra["default_release"]
	pending := c.LegacyDiscFragment(def.Value)
	switch {
	case pending:
		if choice != "" || len(c.Holds) != 1 || c.Holds[0] != fmt.Sprintf("default_release: %q has no playable release", def.Value) {
			return nil, fmt.Errorf("expected preserved default on remaining disc %q", def.Value)
		}
	case c.ambiguousDefault() != nil:
		resolved, err := c.WithReviewedLegacyDefault(choice)
		if err != nil {
			return nil, err
		}
		c = resolved
	case len(c.Holds) != 0:
		return nil, fmt.Errorf("partial review leaves an invalid default: %v", c.Holds)
	case choice != "" && c.Game.Editions["base"].DefaultRelease != choice:
		return nil, fmt.Errorf("default_release %q does not own the original default", choice)
	}
	next := *c
	next.Holds = append(next.Holds, retained...)
	if !pending {
		// The default is now logical. Keep its physical key available only
		// to the declaration digest, never in the new migration marker.
		next.Game.Extra = maps.Clone(next.Game.Extra)
		delete(next.Game.Extra, "default_release")
	}
	out, err := next.WithDeferredDiscs()
	if err != nil {
		return nil, err
	}
	if !pending && def.Kind != 0 {
		out.Game.Extra["default_release"] = def
	}
	return out, nil
}
