package discreview

import (
	"fmt"
	"slices"

	cm "rommeta/internal/catalogmodel"
)

// ProjectConfirmed rebuilds the native report on exactly the graph that will
// be edited. A historical draft or an untrusted report is never a write input.
func ProjectConfirmed(platform string, cards []*cm.Card, raw []byte) ([]*cm.Card, []*Proposal, error) {
	rows, err := analyze(platform, cards, nil)
	if err != nil {
		return nil, nil, err
	}
	relate(rows)
	for _, r := range rows {
		r.Status = r.classify()
	}
	selected, err := Confirm(Report{Platforms: []string{platform}, Cards: rows}, raw)
	if err != nil {
		return nil, nil, err
	}
	byName := map[string]*Proposal{}
	for _, r := range selected {
		byName[r.Folder] = r
	}
	graph := slices.Clone(cards)
	var changed []*cm.Card
	var ordered []*Proposal
	for i, c := range cards {
		r := byName[c.Folder]
		if r == nil {
			continue
		}
		var next *cm.Card
		switch {
		case r.Status == "candidate" && len(r.Groups) > 0 && len(r.Remaining) == 0:
			next, err = checkProjection(c, r)
		case r.Status == "review" && r.Volume != "":
			next, err = projectVolume(c, r.Volume)
		default:
			return nil, nil, fmt.Errorf("unavailable disc proposal for %q", c.Folder)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("disc proposal for %q: %w", c.Folder, err)
		}
		if next.HasDeferredDiscs() || len(next.Fingerprints.Items) != len(c.Fingerprints.Items) {
			return nil, nil, fmt.Errorf("incomplete projection for %q", c.Folder)
		}
		graph[i] = next
		changed = append(changed, next)
		ordered = append(ordered, r)
	}
	if len(changed) == 0 || len(changed) != len(selected) {
		return nil, nil, fmt.Errorf("empty or incomplete selection")
	}
	if err := cm.Validate(graph); err != nil {
		return nil, nil, fmt.Errorf("confirmed disc graph: %w", err)
	}
	return changed, ordered, nil
}
