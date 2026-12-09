package discreview

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

// Local drafts are separate from the strict decisions template. A successful
// simulation says nothing about optionality, playability or interchangeable
// pressings. Only explicit reviewed decisions can publish these rows.
type LocalDraft struct {
	Game         string          `yaml:"game" json:"game"`
	Source       string          `yaml:"source_sha256" json:"source_sha256"`
	Confirmed    bool            `yaml:"confirmed" json:"confirmed"`
	Reason       string          `yaml:"reason" json:"reason"`
	Sets         []DraftSet      `yaml:"sets,omitempty" json:"sets,omitempty"`
	Standalone   []string        `yaml:"standalone,omitempty" json:"standalone,omitempty"`
	Alternatives []DraftPressing `yaml:"add_alternatives,omitempty" json:"add_alternatives,omitempty"`
	Remaining    []string        `yaml:"remaining_discs,omitempty" json:"remaining_discs,omitempty"`
}
type DraftSet struct {
	Name  string      `yaml:"name" json:"name"`
	Count int         `yaml:"expected_discs" json:"expected_discs"`
	Discs []DraftDisc `yaml:"discs" json:"discs"`
}
type DraftDisc struct {
	Number   int    `yaml:"number" json:"number"`
	Disc     string `yaml:"disc" json:"disc"`
	Main     bool   `yaml:"main,omitempty" json:"main,omitempty"`
	Optional bool   `yaml:"optional,omitempty" json:"optional,omitempty"`
}
type DraftPressing struct {
	Set    string `yaml:"set" json:"set"`
	Number int    `yaml:"number" json:"number"`
	Disc   string `yaml:"disc" json:"disc"`
}
type localForm struct {
	Platform string        `yaml:"platform"`
	Rows     []*LocalDraft `yaml:"disc_sets"`
}

func DraftTemplate(report Report) ([]byte, error) {
	if len(report.Platforms) != 1 {
		return nil, fmt.Errorf("draft sets require one platform")
	}
	form := localForm{Platform: report.Platforms[0]}
	for _, r := range report.Cards {
		if d := r.LocalDraft; d != nil {
			if d.Confirmed || r.Platform != form.Platform || d.Game != r.Folder || d.Source != r.Source {
				return nil, fmt.Errorf("unexpected draft for %q", r.Folder)
			}
			form.Rows = append(form.Rows, d)
		}
	}
	return yaml.Marshal(form)
}

// Restrict each member to one unambiguous numbered group. Never turn
// placeholders, overlapping suggestions, dates or edition guesses into slots.
func localDraft(r *Proposal) *LocalDraft {
	if r.Draft != nil || len(r.Fragments) == 0 {
		return nil
	}
	d := &LocalDraft{Game: r.Folder, Source: r.Source, Reason: "Check release identity, completeness, roles and defaults before confirming."}
	used := map[string]bool{}
	for _, h := range r.Hypotheses {
		// The only allowed difference in this suggestion is a missing
		// language list. Keep the discrepancy visible and both original keys.
		language := h.Kind == "asymmetric_language" && slices.Equal(h.Differences, []string{"languages"}) && slices.Equal(h.Holds, []string{"group_metadata_mismatch"})
		if language {
			d.Reason = "Check the missing language list and installation requirements before confirming. Verify each member separately."
		}
		ordinary := len(h.Holds) == 0 && (h.Kind == "native_group" || h.Kind == "serial_pair")
		if len(h.Members) < 2 || (!ordinary && !language) {
			continue
		}
		g := DraftSet{Name: h.Name, Count: len(h.Members)}
		for _, m := range h.Members {
			if m.Position < 0 || used[m.Key] {
				return nil
			}
			g.Discs = append(g.Discs, DraftDisc{Number: m.Position, Disc: m.Key})
			used[m.Key] = true
		}
		d.Sets = append(d.Sets, g)
	}
	for _, m := range r.Fragments {
		if !used[m.Key] {
			d.Remaining = append(d.Remaining, m.Key)
		}
	}
	if len(d.Sets) > 0 {
		return d
	}
	d.Remaining = nil
	if len(r.Fragments) == 1 && len(r.Hypotheses) == 1 && r.Hypotheses[0].Kind == "volume" && len(r.Hypotheses[0].Holds) == 0 && r.Platform == "Philips - CD-i" && r.Default == r.Fragments[0].Key {
		d.Reason = "Check the printed volume and independent use of this module. A matching subtitle alone cannot establish independence."
		d.Standalone = []string{r.Default}
		return d
	}
	// Alternatives must pass all pressing checks. Never reinterpret a
	// conflicting series of a different length as alternate pressings.
	if len(r.Groups) > 0 {
		return nil
	}
	for _, f := range r.Findings {
		if f.Severity == "hold" && f.Code != "shared_payload" {
			return nil
		}
	}
	for _, m := range r.Fragments {
		var matches []InventoryHint
		for _, h := range r.Inventory {
			if h.Kind == "same_position" && h.Fragment == m.Key && h.Folder == r.Folder && h.Platform == r.Platform && h.Edition == "base" && !h.CheckLanguages {
				matches = append(matches, h)
			}
		}
		if len(matches) != 1 {
			d.Alternatives = nil
			break
		}
		d.Alternatives = append(d.Alternatives, DraftPressing{Set: matches[0].Release, Number: m.Position, Disc: m.Key})
	}
	if len(d.Alternatives) > 0 {
		d.Reason = "Check complete track inventories and interchangeability with the preferred pressing."
		return d
	}
	if len(r.Fragments) != 1 || r.classify() == "blocked" || r.Default != "" {
		return nil
	}
	m := r.Fragments[0]
	if m.Position >= 0 || m.Role != "bonus" {
		return nil
	}
	var main string
	for _, h := range r.Inventory {
		if h.Kind != "possible_owner" || h.Fragment != m.Key || h.CheckLanguages || h.Platform != r.Platform || h.Folder != r.Folder || h.Edition != "base" || !strings.EqualFold(m.Key, h.Release+" (Bonus Disc)") {
			continue
		}
		if main != "" {
			return nil
		}
		main = h.Release
	}
	if main == "" {
		return nil
	}
	d.Reason = "Verify that the bonus belongs to this exact main release and is optional. An independent bonus may need a separate release instead."
	d.Sets = []DraftSet{{Name: main + " (set 2)", Count: 2, Discs: []DraftDisc{{Number: 1, Disc: main, Main: true}, {Number: 2, Disc: m.Key, Optional: true}}}}
	return d
}

// Validate each proposed local edit off the original documents, then check
// the whole graph together. Preserve the regular report on any conflict.
func inspectDrafts(platform string, cards []*cm.Card, rows []*Proposal) error {
	byName := make(map[string]int, len(cards))
	for i, c := range cards {
		byName[c.Folder] = i
	}
	graph := slices.Clone(cards)
	changed := false
	for _, r := range rows {
		d := localDraft(r)
		if d == nil {
			continue
		}
		raw, err := yaml.Marshal(localForm{platform, []*LocalDraft{d}})
		if err != nil {
			return err
		}
		i := byName[r.Folder]
		next, err := dat.PreviewLocalDiscDraft(platform, cards[i], raw)
		if err != nil {
			r.DraftIssue = err.Error()
			continue
		}
		graph[i] = next
		r.LocalDraft = d
		changed = true
	}
	if changed {
		if err := cm.Validate(graph); err != nil {
			for _, r := range rows {
				if r.LocalDraft != nil {
					r.LocalDraft = nil
					r.DraftIssue = fmt.Sprintf("draft graph: %v", err)
				}
			}
		}
	}
	return nil
}
