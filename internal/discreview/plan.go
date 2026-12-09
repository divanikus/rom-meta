// Package discreview prepares read-only proposals for deferred v2 inventory.
package discreview

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogedit"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

type Report struct {
	Platforms []string       `json:"platforms"`
	Cards     []*Proposal    `json:"cards"`
	Fragments int            `json:"fragments"`
	Defaults  int            `json:"unresolved_defaults"`
	Counts    map[string]int `json:"counts"`
}

type Proposal struct {
	Edition        string               `json:"proposed_edition,omitempty"`
	LogicalDefault string               `json:"proposed_default,omitempty"`
	Platform       string               `json:"platform"`
	Folder         string               `json:"folder"`
	Source         string               `json:"source_sha256"`
	Status         string               `json:"status"`
	Reasons        []string             `json:"original_reasons"`
	Default        string               `json:"physical_default,omitempty"`
	Fragments      []Member             `json:"fragments"`
	Groups         []Group              `json:"groups,omitempty"`
	Remaining      []string             `json:"ungrouped,omitempty"`
	Volume         string               `json:"possible_standalone,omitempty"`
	Draft          *dat.DraftProjection `json:"historical_proposal,omitempty"`
	Findings       []Finding            `json:"findings,omitempty"`
	Extensions     []ExtensionHint      `json:"possible_extensions,omitempty"`
	LocalDraft     *LocalDraft          `json:"local_draft,omitempty"`
	DraftIssue     string               `json:"draft_issue,omitempty"`
	Inventory      []InventoryHint      `json:"inventory_hints,omitempty"`
	Hypotheses     []Hypothesis         `json:"hypotheses,omitempty"`
	Related        []Related            `json:"related,omitempty"`
}

type Related struct {
	Platform string `json:"platform"`
	Folder   string `json:"folder"`
	Kind     string `json:"kind"`
	Key      string `json:"key,omitempty"`
}

func directory(root, platform string) (string, error) {
	dir := filepath.Join(root, "platforms")
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || !catalogedit.Component(platform) {
		return "", fmt.Errorf("expected an exact platform directory")
	}
	members, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, d := range members {
		if d.Name() == platform && d.IsDir() && d.Type()&os.ModeSymlink == 0 {
			return filepath.Join(dir, platform), nil
		}
	}
	return "", fmt.Errorf("missing exact platform folder %q", platform)
}

// Plan reads and validates a whole platform at a time. Only reported cards
// survive the platform scan. Cross-platform matches are navigation hints.
func Plan(root string, platforms []string, originalRoot string, drafts map[string][]string) (Report, error) {
	out := Report{Platforms: slices.Sorted(slices.Values(platforms)), Cards: []*Proposal{}, Counts: map[string]int{}}
	if len(platforms) == 0 || (len(drafts) > 0) != (originalRoot != "") {
		return Report{}, fmt.Errorf("select platforms and supply --original-root only with --review")
	}
	for name := range drafts {
		if !slices.Contains(platforms, name) {
			return Report{}, fmt.Errorf("unselected review platform %q", name)
		}
	}
	registry := newInventoryIndex()
	for i, name := range out.Platforms {
		if i > 0 && name == out.Platforms[i-1] {
			return Report{}, fmt.Errorf("duplicate platform %q", name)
		}
		rows, err := scan(root, name, originalRoot, drafts[name], registry)
		if err != nil {
			return Report{}, fmt.Errorf("%s: %w", name, err)
		}
		out.Cards = append(out.Cards, rows...)
	}
	relate(out.Cards)
	correlateExtensions(out.Cards)
	registry.annotate(out.Cards)
	for _, r := range out.Cards {
		r.Status = r.classify()
		out.Counts[r.Status]++
		out.Fragments += len(r.Fragments)
		if r.Default != "" {
			out.Defaults++
		}
	}
	return out, nil
}

func scan(root, name, originalRoot string, paths []string, registry *inventoryIndex) ([]*Proposal, error) {
	dir, err := directory(root, name)
	if err != nil {
		return nil, err
	}
	cards, err := cm.ReadNativePlatform(dir)
	if err != nil {
		return nil, err
	}
	registry.add(name, cards)
	var old []*cm.Card
	if len(paths) > 0 {
		legacy, err := directory(originalRoot, name)
		if err != nil {
			return nil, err
		}
		old, err = cm.ReadPlatform(legacy)
		if err != nil {
			return nil, err
		}
	}
	history, err := dat.PreviewDeferredDrafts(name, paths, old, cards)
	if err != nil {
		return nil, err
	}
	rows, err := analyze(name, cards, history)
	if err != nil {
		return nil, err
	}
	// Only exact local inventory is needed to check drafts. Cross-platform
	// hints are attached once all selected inventories have been read.
	for _, r := range rows {
		r.Inventory = registry.local[inventoryOwner{name, r.Folder}]
	}
	if err := inspectDrafts(name, cards, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func analyze(name string, cards []*cm.Card, history map[string]*dat.DraftProjection) ([]*Proposal, error) {
	idx := NewEvidenceIndex(cards)
	volumes := dat.DeferredVolumes(name, cards)
	var rows []*Proposal
	for _, c := range cards {
		if !c.HasDeferredDiscs() {
			continue
		}
		r := &Proposal{
			Platform: name, Folder: c.Folder, Source: dat.MigrationSource(c),
			Default: DeferredDefault(c), Reasons: c.DeferredDiscReasons(),
			Draft: history[c.Folder], Volume: volumes[c.Folder],
		}
		var keys []string
		for _, key := range slices.Sorted(maps.Keys(c.Game.Discs)) {
			if c.Game.Discs[key].Hold != "" {
				keys = append(keys, key)
				r.Fragments = append(r.Fragments, DescribeKey(key))
			}
		}
		r.Groups, r.Remaining = GroupKeys(keys)
		r.Findings = idx.Check(c, keys, r.Groups)
		if len(r.Remaining) > 0 {
			r.Findings = append(r.Findings, Finding{Severity: "info", Code: unassignedReason(r.Remaining)})
		}
		if !consistent(c, keys, r) {
			r.Findings = append(r.Findings, Finding{Severity: "hold", Code: "stale_review"})
		}
		rows = append(rows, r)
	}
	if err := validateGroups(cards, rows); err != nil {
		return nil, err
	}
	byName := make(map[string]*cm.Card, len(cards))
	for _, c := range cards {
		byName[c.Folder] = c
	}
	for _, r := range rows {
		r.Hypotheses = hypotheses(byName[r.Folder], r)
	}
	return rows, nil
}

// Classify only the residue. A main release or related set may already
// exist elsewhere on this card or on another card in the platform.
func unassignedReason(keys []string) string {
	positions := map[int]bool{}
	bonus, roles := true, true
	for _, key := range keys {
		m := DescribeKey(key)
		bonus = bonus && m.Role == "bonus"
		roles = roles && m.Position < 0 && m.Role != ""
		positions[m.Position] = true
	}
	switch {
	case bonus:
		return "check_bonus_owner"
	case roles:
		return "roles_without_positions"
	case len(positions) == 1 && !positions[-1]:
		return "single_position"
	default:
		return "unmatched_qualifiers_or_positions"
	}
}

func consistent(c *cm.Card, keys []string, r *Proposal) bool {
	if !exactReviewFields(c) {
		return false
	}
	expected := len(keys)
	if c.HasDeferredDefault() {
		expected++
	}
	if len(r.Reasons) == 0 || len(r.Reasons) != expected {
		return false
	}
	for _, k := range keys {
		if !c.DeferredFragment(k) {
			return false
		}
	}
	if !c.HasDeferredDefault() {
		return true
	}
	if r.Default == "" {
		return false
	}
	prefix := fmt.Sprintf("default_release: %q ", r.Default)
	return slices.ContainsFunc(r.Reasons, func(s string) bool {
		return s == prefix+"has no playable release" || strings.HasPrefix(s, prefix+"matches multiple logical releases ")
	})
}

// A candidate is a fully grouped, structurally consistent suggestion.
// No status implies historical completeness, optionality or a boot choice.
func (r *Proposal) classify() string {
	if slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.Severity == "hold" }) {
		return "blocked"
	}
	if r.Draft != nil || r.Volume != "" || len(r.Related) > 0 {
		return "review"
	}
	if len(r.Groups) == 0 {
		return "unresolved"
	}
	if len(r.Remaining) > 0 {
		return "partial"
	}
	return "candidate"
}

// Never join positions across cards. An extra position on another card can
// invalidate an apparently complete prefix, even with no shared folder name.
func relate(rows []*Proposal) {
	type owner struct {
		row    *Proposal
		member Member
	}
	byFolder := map[string][]*Proposal{}
	type identity struct{ platform, prefix string }
	byPrefix := map[identity][]owner{}
	for _, r := range rows {
		byFolder[r.Folder] = append(byFolder[r.Folder], r)
		for _, m := range r.Fragments {
			p := readKey(m.Key)
			if p.marker != "" && m.Position >= 0 {
				id := identity{r.Platform, p.prefix}
				byPrefix[id] = append(byPrefix[id], owner{r, m})
			}
		}
	}
	for _, r := range rows {
		seen := map[Related]bool{}
		add := func(ref Related) {
			if !seen[ref] {
				r.Related = append(r.Related, ref)
				seen[ref] = true
			}
		}
		for _, s := range byFolder[r.Folder] {
			if s.Platform == r.Platform {
				continue
			}
			if len(r.Fragments) == 1 && len(s.Fragments) == 1 && complementary(r.Fragments[0], s.Fragments[0]) {
				add(Related{s.Platform, s.Folder, "possible_companion", s.Fragments[0].Key})
			} else {
				add(Related{s.Platform, s.Folder, "same_folder", ""})
			}
		}
		for _, a := range r.Fragments {
			p := readKey(a.Key)
			for _, b := range byPrefix[identity{r.Platform, p.prefix}] {
				if r != b.row && a.Position != b.member.Position {
					add(Related{b.row.Platform, b.row.Folder, "check_other_positions", b.member.Key})
				}
			}
		}
	}
}

func complementary(a, b Member) bool {
	if a.Position < 1 || b.Position < 1 || a.Position+b.Position != 3 {
		return false
	}
	x, y := readKey(a.Key), readKey(b.Key)
	protected := func(p keyPart) []string {
		var tags []string
		for _, raw := range p.labels {
			tag := raw[1 : len(raw)-1]
			if dat.ProtectedDiscQualifier(tag) || editionLabel.MatchString(tag) {
				tags = append(tags, raw)
			}
		}
		return tags
	}
	return x.prefix == y.prefix && x.marker == y.marker && x.slot.Total == y.slot.Total && slices.Equal(protected(x), protected(y))
}
