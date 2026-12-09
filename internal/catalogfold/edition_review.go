package catalogfold

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

type editionReview struct {
	Platform string                `yaml:"platform"`
	Editions []cm.EditionPlacement `yaml:"editions"`
}

// Decisions are exact same-folder moves. A template is just a suggested
// review. The operator may supply different verified placements instead.
func projectEditions(platform string, cards []*cm.Card, raw []byte) ([]*cm.Card, int, error) {
	var plan editionReview
	if err := cm.DecodeReview(raw, &plan); err != nil {
		return nil, 0, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&plan); err != nil {
		return nil, 0, err
	}
	if plan.Platform != platform || len(plan.Editions) == 0 {
		return nil, 0, fmt.Errorf("expected nonempty editions for exact platform %q", platform)
	}
	byGame := map[string][]cm.EditionPlacement{}
	for _, row := range plan.Editions {
		if row.From == "" || row.Game != row.From || len(row.Releases) == 0 || strings.TrimSpace(row.Title) == "" {
			return nil, 0, fmt.Errorf("expected same-card edition, display title and explicit releases for %q", row.Game)
		}
		byGame[row.Game] = append(byGame[row.Game], row)
	}
	projected := slices.Clone(cards)
	var changed []*cm.Card
	for i, c := range cards {
		rows := byGame[c.Folder]
		if len(rows) == 0 {
			continue
		}
		next, err := cm.PlaceNativeEditions(c, rows)
		if err != nil {
			return nil, 0, fmt.Errorf("%q: %w", c.Folder, err)
		}
		projected[i] = next
		changed = append(changed, next)
		delete(byGame, c.Folder)
	}
	for k := range byGame {
		return nil, 0, fmt.Errorf("missing edition owner %q", k)
	}
	if err := cm.Validate(projected); err != nil {
		return nil, 0, err
	}
	slices.SortFunc(changed, func(a, b *cm.Card) int { return strings.Compare(a.Folder, b.Folder) })
	return changed, len(plan.Editions), nil
}

// EditionTemplate only proposes complete two-way partitions anchored by a
// direct child/parent pair on this card. No inference from titles or regions.
func EditionTemplate(platform string, cards []*cm.Card) ([]byte, error) {
	plan := editionReview{Platform: platform}
	for _, c := range cards {
		if row, ok := suggestEdition(c); ok {
			plan.Editions = append(plan.Editions, row)
		}
	}
	slices.SortFunc(plan.Editions, func(a, b cm.EditionPlacement) int { return strings.Compare(a.Game, b.Game) })
	return yaml.Marshal(plan)
}

func suggestEdition(c *cm.Card) (cm.EditionPlacement, bool) {
	var none cm.EditionPlacement
	g := &c.Game
	base := g.Editions["base"]
	if c.Version != 2 || len(g.Editions) != 1 || base == nil || len(base.Releases) < 2 || c.HasDeferredDiscs() {
		return none, false
	}
	groups := map[string][]string{}
	owner := map[string]string{}
	for _, m := range g.Sources["launchbox"].Matches {
		id := m.Extra["database_id"].Value
		if id == "" || id == "0" || len(m.Targets) == 0 {
			return none, false
		}
		for _, t := range m.Targets {
			r := base.Releases[t.Release]
			if t.Edition != "base" || r == nil || auxiliaryEditionDisc(t.Release) || r.DiscSet != nil || r.MAME != nil || r.ScummVM != nil || r.Other != nil || owner[t.Release] != "" {
				return none, false
			}
			owner[t.Release] = id
			groups[id] = append(groups[id], t.Release)
		}
	}
	if len(groups) != 2 || len(owner) != len(base.Releases) {
		return none, false
	}
	matches := g.Sources["igdb"].Matches
	if len(matches) != 2 {
		return none, false
	}
	var ids, titles, anchors [2]string
	for i, m := range matches {
		ids[i] = m.Extra["igdb_id"].Value
		titles[i] = strings.TrimSpace(m.Extra["title"].Value)
		if ids[i] == "" || ids[i] == "0" || titles[i] == "" || len(m.Targets) == 0 {
			return none, false
		}
		for _, t := range m.Targets {
			group := owner[t.Release]
			if t.Edition != "base" || group == "" || (anchors[i] != "" && anchors[i] != group) {
				return none, false
			}
			anchors[i] = group
		}
	}
	if ids[0] == ids[1] || anchors[0] == anchors[1] || titles[0] == titles[1] {
		return none, false
	}
	child := -1
	for i, m := range matches {
		var links []struct {
			Type string `yaml:"type"`
			ID   string `yaml:"target_id"`
		}
		if node, ok := m.Extra["relationships"]; ok {
			if err := node.Decode(&links); err != nil {
				return none, false
			}
		}
		for _, l := range links {
			if l.Type != "edition_of" && l.Type != "expanded_edition_of" {
				continue
			}
			if child != -1 || l.ID != ids[1-i] {
				return none, false
			}
			child = i
		}
	}
	if child < 0 {
		return none, false
	}
	keys := groups[anchors[child]]
	slices.Sort(keys)
	row := cm.EditionPlacement{From: c.Folder, Game: c.Folder, Edition: "expanded", Title: titles[child], Releases: keys}
	if titles[1-child] != g.Title {
		row.BaseTitle = titles[1-child]
	}
	if _, err := cm.PlaceNativeEditions(c, []cm.EditionPlacement{row}); err != nil {
		return none, false
	}
	return row, true
}

// A bonus or installation disc alone does not establish a playable edition.
func auxiliaryEditionDisc(key string) bool {
	s := strings.ToLower(key)
	for _, mark := range []string{"add-on disc", "bonus disc", "bonus dvd", "install disc", "installation disc", "content disc", "contents disc", "preview disc"} {
		if strings.Contains(s, mark) {
			return true
		}
	}
	return false
}
