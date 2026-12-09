package dat

import (
	"fmt"
	"maps"
	"slices"

	cm "rommeta/internal/catalogmodel"
)

// DraftProjection describes a hypothetical change, never a migration review.
// Only return proposed operations and fresh identities, not writable cards.
type DraftProjection struct {
	Parent         string            `json:"parent"`
	Sources        map[string]string `json:"v2_sources"`
	Actions        []DiscSetDecision `json:"actions"`
	DefaultRelease string            `json:"logical_default,omitempty"`
}

// PreviewDeferredDrafts checks pending v1 hints against their original document
// pairs and the exact native projection. Never elevate a pending confirmation.
// A stale or competing participant invalidates the combined input.
func PreviewDeferredDrafts(platform string, paths []string, original, native []*cm.Card) (map[string]*DraftProjection, error) {
	out := map[string]*DraftProjection{}
	if len(paths) == 0 {
		return out, nil
	}
	old, now := map[string]*cm.Card{}, map[string]*cm.Card{}
	for _, c := range original {
		old[c.Folder] = c
	}
	for _, c := range native {
		now[c.Folder] = c
	}
	projected := maps.Clone(now)
	for _, path := range paths {
		var input migrationInput
		if err := decodeReviewFile(path, &input); err != nil {
			return nil, err
		}
		if input.Platform != platform || len(input.Editions) != 0 || len(input.DiscSets) == 0 {
			return nil, fmt.Errorf("expected pending disc rows for %q only", platform)
		}
		for _, row := range input.DiscSets {
			c := old[row.Game]
			if bool(row.Confirmed) || c == nil || c.Version != 1 || row.Source != reviewSource(c) || !row.appliesTo(c) {
				return nil, fmt.Errorf("expected a pending draft and matching original for %q", row.Game)
			}
			peers := map[string]*cm.Card{}
			for _, set := range row.Sets {
				for _, d := range set.Discs {
					if d.Card == "" && d.Source == "" {
						continue
					}
					peer := old[d.Card]
					if peer == nil || peer.Version != 1 || peer == c || d.Source != reviewSource(peer) {
						return nil, fmt.Errorf("missing or stale companion for %q", row.Game)
					}
					peers[d.Card] = peer
				}
			}
			var results map[string]crossResult
			var err error
			if len(peers) > 0 {
				if row.AddonFor != nil || len(row.AddAlternatives)+len(row.Standalone) > 0 || row.DefaultRelease != "" {
					return nil, fmt.Errorf("mixed companion draft for %q", row.Game)
				}
				results, err = previewCompanionGroup(c, row, peers)
			} else {
				next, actions, e := resolveDiscReview(c, row)
				err = e
				results = map[string]crossResult{row.Game: {card: next, decisions: actions}}
			}
			if err != nil {
				return nil, fmt.Errorf("draft for %q: %w", row.Game, err)
			}
			plan := &DraftProjection{Parent: row.Game, Sources: map[string]string{}, Actions: results[row.Game].decisions}
			if ref := row.AddonFor; ref != nil {
				parent := now[ref.Card]
				if parent == nil || parent.Game.AddonFor != nil || ref.Card == row.Game {
					return nil, fmt.Errorf("invalid add-on parent for %q", row.Game)
				}
				plan.Sources[ref.Card] = reviewSource(parent)
			}
			anyPending := false
			for _, name := range slices.Sorted(maps.Keys(results)) {
				actual := now[name]
				if out[name] != nil || actual == nil || actual.Version != 2 {
					return nil, fmt.Errorf("duplicate or missing v2 participant %q", name)
				}
				// Reproduce the baseline independently of this suggestion. A matching
				// folder alone cannot bind a historical decision to edited v2 evidence.
				baseline, _, e := (&MigrationReview{}).ResolveMigrationDiscs(old[name], true, true)
				if e != nil {
					return nil, e
				}
				want, e := cm.PreviewV2(baseline, nil)
				if e != nil {
					return nil, e
				}
				if reviewSource(want) != reviewSource(actual) {
					return nil, fmt.Errorf("native documents changed for %q", name)
				}
				plan.Sources[name] = reviewSource(actual)
				proposed, e := cm.PreviewV2(results[name].card, nil)
				if e != nil {
					return nil, e
				}
				projected[name] = proposed
				if name == row.Game && actual.HasDeferredDefault() {
					_, plan.DefaultRelease, _ = proposed.Default()
				}
				anyPending = anyPending || actual.HasDeferredDiscs()
				out[name] = plan
			}
			if !anyPending {
				return nil, fmt.Errorf("draft for %q has no deferred participant", row.Game)
			}
			for i := range plan.Actions {
				a := &plan.Actions[i]
				a.Platform = platform
				a.Status = "proposed_" + a.Status
			}
		}
	}
	graph := slices.Clone(native)
	for i, c := range graph {
		graph[i] = projected[c.Folder]
	}
	if err := cm.Validate(graph); err != nil {
		return nil, fmt.Errorf("combined draft: %w", err)
	}
	return out, nil
}

// DeferredVolumes reuses the bounded CD-i series check on current v2 cards.
func DeferredVolumes(platform string, cards []*cm.Card) map[string]string {
	out := map[string]string{}
	for name, row := range volumeDrafts(platform, cards, 2) {
		out[name] = row.Standalone[0]
	}
	return out
}

// MarkReviewedVolume preserves the standalone marker used by DAT refresh.
// The caller has already checked the pending key and its new release owner.
func MarkReviewedVolume(c *cm.Card, key string) error {
	if c == nil || c.Version != 2 || c.Game.Editions["base"] == nil || c.Game.Editions["base"].Releases[key] == nil {
		return fmt.Errorf("missing native volume release %q", key)
	}
	return markStandalone(c, key)
}
