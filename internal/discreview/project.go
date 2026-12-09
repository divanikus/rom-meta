package discreview

import (
	"fmt"
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
)

// checkProjection exercises names, metadata defaults and native references on
// detached documents. It deliberately omits boot and optionality decisions.
func checkProjection(c *cm.Card, r *Proposal) (*cm.Card, error) {
	game, fp := c.OriginalDocuments()
	next, err := cm.Decode(c.Folder, game, fp)
	if err != nil {
		return nil, err
	}
	g := &next.Game
	if len(g.Editions) > 1 {
		return nil, fmt.Errorf("choose an edition")
	}
	ed := "base"
	for name := range g.Editions {
		ed = name
	}
	if g.Editions == nil {
		g.Editions = map[string]*cm.Edition{}
	}
	if g.Editions[ed] == nil {
		g.Editions[ed] = &cm.Edition{}
	}
	e := g.Editions[ed]
	if e.Releases == nil {
		e.Releases = map[string]*cm.Release{}
	}
	_, oldDefault, hadDefault := c.Default()
	logical := ""
	for _, group := range r.Groups {
		if _, ok := g.ResolveTarget(group.Name); ok || group.Name == "" {
			return nil, fmt.Errorf("occupied set key %q", group.Name)
		}
		for key := range e.Releases {
			if strings.EqualFold(key, group.Name) {
				return nil, fmt.Errorf("occupied release %q", key)
			}
		}
		set := &cm.DiscSet{}
		for _, m := range group.Members {
			if !next.DeferredFragment(m.Key) {
				return nil, fmt.Errorf("unexpected member %q", m.Key)
			}
			g.Discs[m.Key].Hold = ""
			set.Discs = append(set.Discs, cm.Disc{Number: m.Position, Disc: m.Key, Label: m.Subtitle, Role: m.Role})
			if m.Key == r.Default {
				logical = group.Name
			}
		}
		e.Releases[group.Name] = &cm.Release{DiscSet: set}
	}
	if r.Default != "" {
		if logical == "" || e.DefaultRelease != "" {
			return nil, fmt.Errorf("physical default requires a unique destination")
		}
		e.DefaultRelease = logical
	} else if hadDefault {
		// Preserve the formerly implicit singleton when adding more releases.
		e.DefaultRelease = oldDefault
	}
	delete(g.Extra, "migration_review")
	if _, got, ok := next.Default(); (logical != "" && (!ok || got != logical)) || (logical == "" && hadDefault && (!ok || got != oldDefault)) {
		return nil, fmt.Errorf("default would change")
	}
	data, reg, err := cm.EncodeV2(next)
	if err != nil {
		return nil, err
	}
	projected, err := cm.Decode(c.Folder, data, reg)
	if err != nil {
		return nil, err
	}
	r.Edition = ed
	r.LogicalDefault = e.DefaultRelease
	return projected, nil
}

func validateGroups(cards []*cm.Card, rows []*Proposal) error {
	graph := slices.Clone(cards)
	byName := map[string]*Proposal{}
	for _, r := range rows {
		byName[r.Folder] = r
	}
	changed := false
	for i, c := range cards {
		r := byName[c.Folder]
		if r == nil || r.classify() != "candidate" {
			continue
		}
		next, err := checkProjection(c, r)
		if err != nil {
			r.Findings = append(r.Findings, Finding{Severity: "hold", Code: "projection_conflict", Detail: err.Error()})
			continue
		}
		graph[i] = next
		changed = true
	}
	if changed {
		if err := cm.Validate(graph); err != nil {
			return fmt.Errorf("proposed platform graph: %w", err)
		}
	}
	return nil
}
