package dat

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

const reviewedDiscRule = "reviewed-local-disc-set-v1"

// Migration decisions are scoped to one resolved v1 platform. DAT imports
// deliberately use a different input type and cannot consume disc reviews.
type migrationInput struct {
	Platform string                `yaml:"platform,omitempty"`
	Editions []cm.EditionPlacement `yaml:"editions,omitempty"`
	DiscSets []discReview          `yaml:"disc_sets,omitempty"`
}

type discReview struct {
	AddonFor        *reviewAddon        `yaml:"addon_for,omitempty"`
	Game            string              `yaml:"game"`
	Source          string              `yaml:"source_sha256"`
	Reason          string              `yaml:"reason,omitempty"`
	Confirmed       confirmation        `yaml:"confirmed"`
	RemainingDiscs  []string            `yaml:"remaining_discs,omitempty"`
	DefaultRelease  string              `yaml:"default_release,omitempty"`
	Standalone      []string            `yaml:"standalone,omitempty"`
	AddAlternatives []reviewAlternative `yaml:"add_alternatives,omitempty"`
	Sets            []reviewSet         `yaml:"sets,omitempty"`
}

type confirmation bool

func (b *confirmation) UnmarshalYAML(n *yaml.Node) error {
	if n.ShortTag() != "!!bool" {
		return fmt.Errorf("confirmed requires true or false")
	}
	*b = confirmation(strings.EqualFold(n.Value, "true"))
	return nil
}

type reviewSet struct {
	Name     string       `yaml:"name"`
	Expected int          `yaml:"expected_discs"`
	Boot     *int         `yaml:"boot,omitempty"`
	Discs    []reviewSlot `yaml:"discs"`
}

type reviewSlot struct {
	Card         string   `yaml:"card,omitempty"`
	Source       string   `yaml:"source_sha256,omitempty"`
	Main         bool     `yaml:"main,omitempty"`
	Optional     bool     `yaml:"optional,omitempty"`
	Number       int      `yaml:"number"`
	Disc         string   `yaml:"disc"`
	Alternatives []string `yaml:"alternatives,omitempty"`
}

type MigrationReview struct {
	cross    map[string]crossResult
	Editions map[string][]cm.EditionPlacement
	discs    map[string]discReview
}

func reviewSource(c *cm.Card) string {
	g, f := c.OriginalDocuments()
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%x %x", sha256.Sum256(g), sha256.Sum256(f))))
}

func LoadMigrationReview(path, platform string, cards []*cm.Card) (*MigrationReview, error) {
	out := &MigrationReview{Editions: map[string][]cm.EditionPlacement{}, discs: map[string]discReview{}}
	if path == "" {
		return out, nil
	}
	var input migrationInput
	if err := decodeReviewFile(path, &input); err != nil {
		return nil, fmt.Errorf("migration review: %w", err)
	}
	if input.Platform != "" && input.Platform != platform || len(input.DiscSets) > 0 && input.Platform == "" {
		return nil, fmt.Errorf("review platform %q does not match %q", input.Platform, platform)
	}
	if len(input.Editions)+len(input.DiscSets) == 0 {
		return nil, fmt.Errorf("empty v2 review")
	}
	legacy := map[string]*cm.Card{}
	byFolder := map[string]*cm.Card{}
	for _, c := range cards {
		byFolder[c.Folder] = c
		if c.Version == 1 {
			legacy[c.Folder] = c
		}
	}
	for _, p := range input.Editions {
		if p.From != p.Game || legacy[p.From] == nil {
			return nil, fmt.Errorf("expected an existing v1 card and same-card placement for %q", p.From)
		}
		out.Editions[p.From] = append(out.Editions[p.From], p)
	}
	for _, row := range input.DiscSets {
		c := legacy[row.Game]
		if c == nil || out.discs[row.Game].Game != "" || !row.appliesTo(c) {
			return nil, fmt.Errorf("unknown, duplicate or empty disc review for %q", row.Game)
		}
		if row.Source != reviewSource(c) {
			return nil, fmt.Errorf("stale disc review for %q, regenerate the template", row.Game)
		}
		for _, s := range row.Sets {
			for _, d := range s.Discs {
				if (d.Card == "") != (d.Source == "") {
					return nil, fmt.Errorf("external disc %q requires both card and source_sha256", d.Disc)
				}
			}
		}
		out.discs[row.Game] = row
	}
	for _, row := range input.DiscSets {
		if ref := row.AddonFor; ref != nil {
			parent := byFolder[ref.Card]
			if row.hasDiscChanges() || len(ref.Releases) == 0 || parent == nil || ref.Card == row.Game || parent.Game.AddonFor != nil || out.discs[ref.Card].AddonFor != nil {
				return nil, fmt.Errorf("expected exclusive add-on review for %q with releases and an exact base card, got %q", row.Game, ref.Card)
			}
		}
	}
	if err := out.prepareCross(legacy); err != nil {
		return nil, err
	}
	return out, nil
}

func (row discReview) hasDiscChanges() bool {
	return row.DefaultRelease != "" || len(row.Sets)+len(row.Standalone)+len(row.AddAlternatives) > 0
}

func (row discReview) appliesTo(c *cm.Card) bool {
	// Only the explicit native path may leave a declared remainder.
	if row.RemainingDiscs != nil {
		return false
	}
	if len(InferV2DiscKeys(c).Entries) == 0 {
		// Existing sets may share a physical default even on a card with
		// no fragments. Its unconfirmed draft intentionally has no choice.
		return row.AddonFor == nil && len(row.Sets)+len(row.Standalone)+len(row.AddAlternatives) == 0 && len(c.LegacyDefaultOwners()) > 1
	}
	if row.DefaultRelease != "" && len(row.Sets) == 0 {
		return false
	}
	return row.AddonFor != nil || row.hasDiscChanges()
}

// ResolveMigrationDiscs optionally keeps unresolved physical discs in place.
// An explicit review always wins, including its errors. Never partially apply
// automatic suggestions or guess how to move a held card between editions.
func (r *MigrationReview) ResolveMigrationDiscs(c *cm.Card, assemble, deferReview bool) (*cm.Card, []DiscSetDecision, error) {
	next, rows, err := r.ResolveDiscs(c, assemble)
	if !deferReview || len(c.Holds) == 0 || (err == nil && len(next.Holds) == 0) {
		return next, rows, err
	}
	_, explicit := r.discs[c.Folder]
	_, companion := r.cross[c.Folder]
	if explicit || companion || len(r.Editions[c.Folder]) != 0 {
		return next, rows, err
	}
	preserved, cause := c.WithDeferredDiscs()
	if cause != nil {
		return c, rows, cause
	}
	return preserved, nil, nil
}

// ResolveDiscs gives explicit decisions precedence over the optional automatic
// pass. Never fall back to a guess when a review is pending or inconsistent.
func (r *MigrationReview) ResolveDiscs(c *cm.Card, assemble bool) (*cm.Card, []DiscSetDecision, error) {
	if x, ok := r.cross[c.Folder]; ok {
		return x.card, x.decisions, x.err
	}
	if row, ok := r.discs[c.Folder]; ok {
		if !row.Confirmed {
			suggestions := InferV2DiscKeys(c).Entries
			if d, ok := existingDefaultSuggestion(c); ok {
				suggestions = append(suggestions, d)
			}
			return c, suggestions, fmt.Errorf("disc review pending confirmation")
		}
		next, decisions, err := resolveDiscReview(c, row)
		if err != nil {
			suggestions := InferV2DiscKeys(c).Entries
			var ambiguous *cm.AmbiguousDefaultError
			if errors.As(err, &ambiguous) {
				suggestions = append(suggestions, defaultSuggestion(c, ambiguous.Disc, ambiguous.Owners))
			}
			return c, suggestions, err
		}
		return next, decisions, nil
	}
	if d, ok := existingDefaultSuggestion(c); ok {
		return c, []DiscSetDecision{d}, errors.New(d.Reason)
	}
	if assemble {
		return AssembleMigrationDiscs(c)
	}
	return c, InferV2DiscKeys(c).Entries, nil
}

// MigrationReviewTemplate is a draft. Keep complete sibling groups with the
// exception because a card's default and membership must resolve together.
func MigrationReviewTemplate(platform string, cards []*cm.Card, assemble bool) ([]byte, error) {
	input := migrationInput{Platform: platform}
	volumes := standaloneDrafts(platform, cards)
	for _, c := range cards {
		if c.Version != 1 {
			continue
		}
		if d, ok := existingDefaultSuggestion(c); ok {
			input.DiscSets = append(input.DiscSets, discReview{Game: c.Folder, Source: reviewSource(c), Reason: d.Reason})
			continue
		}
		if row, ok := volumes[c.Folder]; ok {
			input.DiscSets = append(input.DiscSets, row)
			continue
		}
		reason := "explicit disc membership required"
		var groups []DiscSetDecision
		if assemble {
			_, rows, err := AssembleMigrationDiscs(c)
			if err == nil {
				continue
			}
			groups, reason = rows, err.Error()
		} else {
			groups = InferV2DiscKeys(c).Entries
		}
		if len(groups) == 0 {
			continue
		}
		row := discReview{Game: c.Folder, Source: reviewSource(c), Reason: reason}
		expected := 2
		for _, rel := range c.Game.Editions["base"].Releases {
			if rel.DiscSet != nil {
				expected = max(expected, len(rel.DiscSet.Discs))
			}
		}
		for _, g := range groups {
			if g.Status == "candidate" {
				expected = max(expected, len(g.Members))
			}
		}
		for _, g := range groups {
			s := reviewSet{Name: g.Name, Expected: expected}
			for _, m := range g.Members {
				n := m.Slot
				if n < 0 {
					n = discSlot(m.Token, 0)
				}
				s.Expected = max(s.Expected, discSlot(m.Total, 0), n)
				s.Discs = append(s.Discs, reviewSlot{Number: n, Disc: m.Release})
			}
			if len(s.Discs) > 0 && s.Discs[0].Number == 0 {
				s.Expected = max(s.Expected, s.Discs[len(s.Discs)-1].Number+1)
			}
			row.Sets = append(row.Sets, s)
		}
		if extended, ok := pressingDraft(platform, c, groups, row); ok {
			row = extended
		} else if companion, ok := companionDraft(platform, c, groups, row); ok {
			row = companion
		} else if proposed := subtitleDraft(platform, c, groups, row.Sets); proposed != nil {
			row.Sets = proposed
			row.Reason = "Disc subtitles suggest a shared release. Verify each subtitle, edition and disc count before confirming."
		} else {
			row.Reason += sharedHints(c, row.Sets)
		}
		input.DiscSets = append(input.DiscSets, row)
	}
	slices.SortFunc(input.DiscSets, func(a, b discReview) int { return strings.Compare(a.Game, b.Game) })
	if len(input.DiscSets) == 0 {
		return []byte("# No unresolved local disc groups. Omit --review.\n"), nil
	}
	return yaml.Marshal(input)
}

// Include exact existing keys as hints for missing positions only. Never
// turn a possible shared slot into an accepted member on confirmation.
func sharedHints(c *cm.Card, sets []reviewSet) string {
	missing := map[int]bool{}
	for _, s := range sets {
		first := 1
		present := map[int]bool{}
		for _, slot := range s.Discs {
			if slot.Number == 0 {
				first = 0
			}
			present[slot.Number] = true
		}
		for n := first; n < first+s.Expected; n++ {
			if !present[n] {
				missing[n] = true
			}
		}
	}
	var hints []string
	for _, r := range c.Game.Editions["base"].Releases {
		if r.DiscSet == nil {
			continue
		}
		for _, d := range r.DiscSet.Discs {
			if d.Card == "" && missing[d.Number] {
				for _, key := range append([]string{d.Disc}, d.Alternatives...) {
					hints = append(hints, fmt.Sprintf("\nExisting local slot %d (verify before sharing): %q", d.Number, key))
					if key == c.Game.Extra["default_release"].Value {
						hints = append(hints, fmt.Sprintf("\nIf you share the physical default %q, set default_release to the exact logical release key. Current owners: %q.", key, c.LegacyDefaultOwners()))
					}
				}
			}
		}
	}
	slices.Sort(hints)
	return strings.Join(slices.Compact(hints), "")
}

func resolveReviewed(c *cm.Card, rows []reviewSet) (*cm.Card, []DiscSetDecision, error) {
	return resolveReviewedDefault(c, rows, "")
}

func resolveReviewedDefault(c *cm.Card, rows []reviewSet, choice string) (*cm.Card, []DiscSetDecision, error) {
	return resolveReviewedSubset(c, rows, choice, nil)
}

func resolveReviewedSubset(c *cm.Card, rows []reviewSet, choice string, remaining []string) (*cm.Card, []DiscSetDecision, error) {
	original := c
	c, err := prepareReviewedMains(c, rows)
	if err != nil {
		return nil, nil, err
	}
	sets := map[string]*cm.Release{}
	var decisions []DiscSetDecision
	for _, row := range rows {
		if sets[row.Name] != nil || len(row.Discs) != row.Expected || row.Expected < 1 || row.Expected > 32 || row.Expected == 1 && !c.IsNativeReview() {
			return nil, nil, fmt.Errorf("duplicate set or unexpected disc count for %q (expected %d, got %d)", row.Name, row.Expected, len(row.Discs))
		}
		set := &cm.DiscSet{Boot: row.Boot}
		decision := DiscSetDecision{Card: c.Folder, Name: row.Name, Boot: row.Boot, Status: "assembled", Reason: reviewedDiscRule}
		if row.Discs[0].Main {
			decision.Reason = reviewedMainRule
		}
		for _, slot := range row.Discs {
			d := cm.Disc{Number: slot.Number, Disc: slot.Disc, Optional: slot.Optional, Alternatives: slices.Clone(slot.Alternatives)}
			for i, key := range append([]string{slot.Disc}, slot.Alternatives...) {
				entry := c.Game.Discs[key]
				if entry == nil {
					return nil, nil, fmt.Errorf("unknown local disc %q", key)
				}
				part, err := reviewPart(entry, key, slot.Number, row.Expected)
				if err != nil {
					return nil, nil, err
				}
				if i == 0 {
					d.Label, d.Role = part.label, part.role
				} else if d.Role != part.role {
					return nil, nil, fmt.Errorf("incompatible role for alternative %q", key)
				}
			}
			if original.IsNativeReview() && original.Game.Editions["base"].Releases[d.Disc] != nil && !slot.Main && strings.HasSuffix(d.Disc, " (Data Install Senyou Disc)") {
				d.Role = "install"
			}
			if decision.Reason == reviewedMainRule {
				d.Role = "game"
				if !slot.Main {
					d.Role = supplementRole(c, row.Discs[0].Disc, d.Disc)
				}
			}
			set.Discs = append(set.Discs, d)
			decision.Members = append(decision.Members, DiscSetMember{Card: c.Folder, Release: d.Disc, Main: slot.Main, Slot: d.Number, Optional: d.Optional, Alternatives: d.Alternatives})
		}
		var digest string
		if decision.Reason == reviewedMainRule {
			digest, err = mainDigest(c, row.Name, set)
		} else {
			digest, err = discSetDigest(row.Name, set)
		}
		if err != nil {
			return nil, nil, err
		}
		var meta yaml.Node
		if err := meta.Encode(map[string]string{"rule": decision.Reason, "declaration_sha256": digest}); err != nil {
			return nil, nil, err
		}
		set.Extra = cm.Extras{"inference": meta}
		rel := v2Release(row.Name)
		rel.DiscSet = set
		sets[row.Name] = rel
		decisions = append(decisions, decision)
	}
	if remaining != nil {
		next, err := c.WithPartialReview(sets, choice, remaining)
		return next, decisions, err
	}
	next, err := c.WithReviewedLegacyDiscSetsDefault(sets, choice)
	return next, decisions, err
}

// Explicit decisions may join different pressing names or label a role-only
// slot. They cannot contradict a printed number or an advertised total.
func reviewPart(entry *cm.Entry, key string, number, count int) (v2DiscPart, error) {
	var selected v2DiscPart
	for _, name := range []string{key, entry.Authority["entry_name"].Value} {
		p, ok := parseV2Disc(name)
		if !ok {
			continue
		}
		if v2DiscTrack.MatchString(name) || p.issue == "multiple disc markers" || p.issue == "multiple disc roles" || p.issue == "unsupported disc marker" {
			return p, fmt.Errorf("ambiguous disc evidence for %q", key)
		}
		if p.member.Token != "" {
			match := false
			for scheme := 0; scheme < 3; scheme++ {
				total := p.member.Total
				if discSlot(p.member.Token, scheme) == number && (total == "" || discSlot(total, scheme) == count || discSlot(total, 0) == count) {
					match = true
				}
			}
			if !match {
				return p, fmt.Errorf("disc number or total conflicts with %q", name)
			}
			selected.label = p.label
		}
		if p.role != "" {
			if selected.role != "" && selected.role != p.role {
				return p, fmt.Errorf("conflicting disc roles for %q", key)
			}
			selected.role = p.role
		}
	}
	return selected, nil
}

// Apply explicit changes to the existing inventory before building any
// additional sets. Every step works on a copy and the card succeeds as a unit.
func resolveDiscReview(c *cm.Card, row discReview) (*cm.Card, []DiscSetDecision, error) {
	if row.AddonFor != nil {
		if row.hasDiscChanges() {
			return nil, nil, fmt.Errorf("add-on review must cover the whole card")
		}
		return resolveAddon(c, *row.AddonFor)
	}
	next := c
	var decisions []DiscSetDecision
	if len(row.AddAlternatives) > 0 {
		updated, extended, err := extendReviewedSets(next, row)
		if err != nil {
			return nil, nil, err
		}
		next, decisions = updated, extended
	}
	if len(row.Standalone) > 0 {
		updated, volumes, err := resolveStandalone(next, row)
		if err != nil {
			return nil, nil, err
		}
		next = updated
		decisions = append(decisions, volumes...)
	}
	if len(row.Sets) > 0 {
		updated, sets, err := resolveReviewedDefault(next, row.Sets, row.DefaultRelease)
		if err != nil {
			return nil, nil, err
		}
		next = updated
		decisions = append(decisions, sets...)
	} else if row.DefaultRelease != "" || len(decisions) == 0 && len(next.LegacyDefaultOwners()) > 1 {
		if len(decisions) > 0 {
			return nil, nil, fmt.Errorf("default_release requires reviewed sets or an existing shared default")
		}
		updated, err := next.WithReviewedLegacyDefault(row.DefaultRelease)
		if err != nil {
			return nil, nil, err
		}
		next = updated
	}
	if row.DefaultRelease != "" {
		d, err := markReviewedDefault(next, row.DefaultRelease)
		if err != nil {
			return nil, nil, err
		}
		decisions = append(decisions, d)
	}
	if len(decisions) == 0 || len(next.Holds) > 0 || len(next.Inventory) > 0 {
		return nil, nil, fmt.Errorf("disc review leaves unresolved records on %q: %v", c.Folder, next.Holds)
	}
	return next, decisions, nil
}

// ReplayReviewedDiscs reconstructs a decision from native declarations so a
// journal inverse never needs the external review file. The caller compares
// the reconstructed payload and provenance with the journaled v2 document.
func ReplayReviewedDiscs(old, native *cm.Card) (*cm.Card, []DiscSetDecision, error) {
	choice, digest, err := replayDefault(old, native)
	if err != nil {
		return nil, nil, err
	}
	if native.Game.AddonFor != nil {
		return replayAddon(old, native)
	}
	var rows []reviewSet
	var standalone []string
	var added []reviewAlternative
	for _, ed := range native.Game.Editions {
		for _, name := range slices.Sorted(maps.Keys(ed.Releases)) {
			rel := ed.Releases[name]
			if old.LegacyDiscFragment(name) && v2Field(rel.Extra, "addon_review", "rule") == addonRule {
				return nil, nil, fmt.Errorf("missing add-on target for %q", name)
			}
			if old.LegacyDiscFragment(name) && isReviewedStandalone(rel, name) {
				standalone = append(standalone, name)
				continue
			}
			ds := rel.DiscSet
			if ds != nil && old.Game.Editions["base"].Releases[name] != nil && v2Field(ds.Extra, "reviewed_alternatives", "rule") == pressingRule {
				for _, slot := range ds.Discs {
					for _, key := range slot.Alternatives {
						if old.LegacyDiscFragment(key) {
							added = append(added, reviewAlternative{Set: name, Number: slot.Number, Disc: key})
						}
					}
				}
			}
			if ds == nil || old.Game.Editions["base"].Releases[name] != nil {
				continue
			}
			rule := v2Field(ds.Extra, "inference", "rule")
			if rule != reviewedMainRule && rule != reviewedDiscRule {
				continue
			}
			row := reviewSet{Name: name, Expected: len(ds.Discs), Boot: ds.Boot}
			for i, d := range ds.Discs {
				if d.Card != "" {
					return nil, nil, fmt.Errorf("reviewed disc %q is not local", d.Disc)
				}
				row.Discs = append(row.Discs, reviewSlot{Number: d.Number, Disc: d.Disc, Main: rule == reviewedMainRule && i == 0, Optional: d.Optional, Alternatives: d.Alternatives})
			}
			rows = append(rows, row)
		}
	}
	if len(rows)+len(standalone)+len(added) == 0 && choice == "" && len(old.LegacyDefaultOwners()) < 2 {
		return AssembleMigrationDiscs(old)
	}
	next, decisions, err := resolveDiscReview(old, discReview{Standalone: standalone, Sets: rows, AddAlternatives: added, DefaultRelease: choice})
	if err != nil {
		return nil, nil, err
	}
	if choice != "" && v2Field(next.Game.Extra, "default_review", "declaration_sha256") != digest {
		return nil, nil, fmt.Errorf("default_review digest mismatch on %q", old.Folder)
	}
	for _, d := range decisions {
		if d.Reason == reviewedMainRule {
			if err := verifyMainProjection(next, native, d.Name); err != nil {
				return nil, nil, err
			}
			break
		}
	}
	return next, decisions, nil
}
