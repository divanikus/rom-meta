package discreview

import (
	"bytes"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

// The form mirrors only fields that the native projection will publish.
// One confirmation covers the complete card, including its default.
type decisionForm struct {
	Platform  string         `yaml:"platform"`
	Decisions []cardDecision `yaml:"decisions"`
}

type cardDecision struct {
	Game       string        `yaml:"game"`
	Source     string        `yaml:"source_sha256"`
	Confirmed  bool          `yaml:"confirmed"`
	Edition    string        `yaml:"edition"`
	Default    string        `yaml:"default_release,omitempty"`
	Standalone string        `yaml:"standalone,omitempty"`
	Sets       []setDecision `yaml:"sets,omitempty"`
}

type setDecision struct {
	Name  string         `yaml:"name"`
	Discs []discDecision `yaml:"discs"`
}

type discDecision struct {
	Number int    `yaml:"number"`
	Disc   string `yaml:"disc"`
	Role   string `yaml:"role,omitempty"`
	Label  string `yaml:"label,omitempty"`
}

func confirmable(report Report) (map[string]*Proposal, error) {
	if len(report.Platforms) != 1 || report.Platforms[0] == "" {
		return nil, fmt.Errorf("disc decisions require exactly one platform")
	}
	out := map[string]*Proposal{}
	seen := map[string]bool{}
	for _, p := range report.Cards {
		if p == nil || p.Platform != report.Platforms[0] || p.Folder == "" || seen[p.Folder] {
			return nil, fmt.Errorf("unexpected platform or duplicate card in disc report")
		}
		seen[p.Folder] = true
		if p.Draft != nil || p.Status != p.classify() {
			continue
		}
		switch p.Status {
		case "candidate":
			if p.Edition == "" {
				continue
			}
		case "review":
			// Related volumes are navigation hints. Each owner must be authorized
			// independently, even if the series is otherwise complete.
			if p.Volume == "" || len(p.Groups) > 0 || (p.Default != "" && p.Default != p.Volume) ||
				(p.Edition != "" && p.Edition != "base") || (p.LogicalDefault != "" && p.LogicalDefault != p.Volume) {
				continue
			}
		default:
			continue
		}
		if p.Source == "" {
			return nil, fmt.Errorf("missing source for %q", p.Folder)
		}
		out[p.Folder] = p
	}
	return out, nil
}

func decisionFor(p *Proposal) cardDecision {
	row := cardDecision{Game: p.Folder, Source: p.Source, Edition: p.Edition, Default: p.LogicalDefault}
	if p.Volume != "" {
		row.Standalone = p.Volume
		row.Edition = "base"
		row.Default = p.Volume
		return row
	}
	for _, g := range p.Groups {
		set := setDecision{Name: g.Name}
		for _, m := range g.Members {
			set.Discs = append(set.Discs, discDecision{Number: m.Position, Disc: m.Key, Role: m.Role, Label: m.Subtitle})
		}
		row.Sets = append(row.Sets, set)
	}
	return row
}

// Template returns pending decisions for eligible native proposals only.
func Template(report Report) ([]byte, error) {
	eligible, err := confirmable(report)
	if err != nil {
		return nil, err
	}
	form := decisionForm{Platform: report.Platforms[0]}
	for _, game := range slices.Sorted(maps.Keys(eligible)) {
		form.Decisions = append(form.Decisions, decisionFor(eligible[game]))
	}
	return yaml.Marshal(form)
}

// Confirm accepts a nonempty subset of complete, explicitly approved rows.
// Return the freshly computed proposals, never the caller's YAML as actions.
func Confirm(report Report, raw []byte) ([]*Proposal, error) {
	eligible, err := confirmable(report)
	if err != nil {
		return nil, err
	}
	var form decisionForm
	if err := cm.DecodeReview(raw, &form); err != nil {
		return nil, fmt.Errorf("disc decisions: %w", err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&form); err != nil {
		return nil, fmt.Errorf("disc decisions: %w", err)
	}
	if form.Platform != report.Platforms[0] || len(form.Decisions) == 0 {
		return nil, fmt.Errorf("expected nonempty disc decisions for %q", report.Platforms[0])
	}
	var selected []*Proposal
	for _, row := range form.Decisions {
		p := eligible[row.Game]
		if p == nil {
			return nil, fmt.Errorf("unknown, ineligible or duplicate disc decision for %q", row.Game)
		}
		if !row.Confirmed {
			return nil, fmt.Errorf("disc decision for %q requires confirmed: true", row.Game)
		}
		expected := decisionFor(p)
		expected.Confirmed = true
		if !reflect.DeepEqual(row, expected) {
			return nil, fmt.Errorf("stale or modified disc decision for %q", row.Game)
		}
		selected = append(selected, p)
		delete(eligible, row.Game)
	}
	return selected, nil
}
