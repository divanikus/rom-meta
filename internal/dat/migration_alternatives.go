package dat

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

const (
	pressingRule          = "reviewed-local-alternatives-v1"
	pressingTrackEvidence = "full-track-sha1-size"
	pressingCD            = "Sega - Mega CD & Sega CD"
)

type reviewAlternative struct {
	Set    string `yaml:"set"`
	Number int    `yaml:"number"`
	Disc   string `yaml:"disc"`
}

// Only the final pressing annotation can vary. In particular a rerelease,
// a subtitle and an edition name remain part of the exact slot identity.
var pressingSuffix = regexp.MustCompile(` \((Alt(?: [0-9]+)?|[0-9]+M(?:, [0-9]+M)*)\)$`)

func pressingTarget(c *cm.Card, key string, unique map[string]bool, requested *reviewAlternative) (reviewAlternative, error) {
	var target reviewAlternative
	alt := c.Game.Discs[key]
	suffix := pressingSuffix.FindStringSubmatch(key)
	if !c.LegacyDiscFragment(key) || len(suffix) == 0 {
		return target, fmt.Errorf("expected an unresolved pressing for %q", key)
	}
	stem := strings.TrimSuffix(key, suffix[0])
	if pressingSuffix.MatchString(stem) || len(migrationMarker.FindAllStringIndex(stem, 2)) != 1 {
		return target, fmt.Errorf("ambiguous pressing name %q", key)
	}
	// A named matrix family can coexist with a plain issue. In an
	// explicit native review only, a matrix can target the sole marked
	// family. Two marked owners still require separate evidence.
	var preferred string
	skippedPlain := false
	for name, r := range c.Game.Editions["base"].Releases {
		if r.DiscSet == nil {
			continue
		}
		for _, slot := range r.DiscSet.Discs {
			if slot.Card != "" {
				continue
			}
			if pressingSuffix.ReplaceAllString(slot.Disc, "") != stem {
				for _, other := range slot.Alternatives {
					if pressingSuffix.ReplaceAllString(other, "") == stem {
						return target, fmt.Errorf("conflicting alternative owner for %q", key)
					}
				}
				continue
			}
			if requested != nil && c.IsNativeReview() && !strings.HasPrefix(suffix[1], "Alt") && slot.Disc == stem && name != requested.Set && slot.Number == requested.Number && !skippedPlain && len(slot.Alternatives) == 0 {
				skippedPlain = true
				continue
			}
			if preferred != "" {
				return target, fmt.Errorf("multiple existing slots match %q", key)
			}
			target = reviewAlternative{Set: name, Number: slot.Number, Disc: key}
			preferred = slot.Disc
		}
	}
	if skippedPlain {
		marked := pressingSuffix.FindStringSubmatch(preferred)
		if marked == nil || strings.HasPrefix(marked[1], "Alt") {
			return target, fmt.Errorf("no distinct matrix family for %q", key)
		}
	}
	if preferred == "" {
		return target, fmt.Errorf("no local preferred pressing for %q", key)
	}
	original := c.Game.Discs[preferred]
	set := c.Game.Editions["base"].Releases[target.Set].DiscSet
	var first *cm.Release
	var tags []string
	for _, name := range []string{preferred, key} {
		d := c.Game.Discs[name]
		if d == nil || d.Authority["source"].Value != "redump" || d.Authority["entry_name"].Value != name || strings.TrimSpace(d.Title) == "" {
			return target, fmt.Errorf("missing exact Redump evidence for %q", name)
		}
		part, err := reviewPart(d, name, target.Number, len(set.Discs))
		if err != nil || part.label == "" {
			return target, fmt.Errorf("conflicting pressing number for %q", name)
		}
		r, err := migrationDiscMetadata(d)
		if err != nil {
			return target, fmt.Errorf("%q: %w", name, err)
		}
		n := d.Extra["tags"]
		if first == nil {
			first, tags = r, catalogyaml.Strings(&n)
		} else if !sameDiscMetadata(first, r) || !slices.Equal(tags, catalogyaml.Strings(&n)) {
			return target, fmt.Errorf("pressing metadata differs for %q", key)
		}
	}
	for _, field := range []string{"serial", "version"} {
		a, b := original.Authority[field], alt.Authority[field]
		required := field == "serial" || !strings.HasPrefix(suffix[1], "Alt")
		invalidSerial := field == "serial" && (a.Kind != yaml.ScalarNode || b.Kind != yaml.ScalarNode || a.ShortTag() == "!!null" || b.ShortTag() == "!!null")
		if invalidSerial || a.Value != b.Value || required && strings.TrimSpace(a.Value) == "" {
			return target, fmt.Errorf("incompatible Redump %s for %q", field, key)
		}
	}
	if (!unique[key] || !unique[preferred]) && !distinctPressingTracks(c, preferred, key) {
		return target, fmt.Errorf("indistinct or incomplete pressing evidence for %q and %q", preferred, key)
	}
	return target, nil
}

// Preserve complete sibling candidates. If any orphan lacks an unambiguous
// home or the combined review fails, leave the entire original draft intact.
func pressingDraft(platform string, c *cm.Card, groups []DiscSetDecision, row discReview) (discReview, bool) {
	if platform != pressingCD && platform != subtitleSaturn {
		return row, false
	}
	out := discReview{Game: row.Game, Source: row.Source, Reason: "Possible alternate pressings. Verify each existing set, slot and preferred disc before confirming."}
	unique := uniqueDiscPayloads(c)
	for i, g := range groups {
		if g.Status == "candidate" {
			out.Sets = append(out.Sets, row.Sets[i])
			continue
		}
		if g.Status != "held" || len(g.Members) == 0 {
			return row, false
		}
		for _, m := range g.Members {
			suffix := pressingSuffix.FindStringSubmatch(m.Release)
			// The audited CD pressings use Alt, Saturn uses mastering codes.
			if suffix == nil || strings.HasPrefix(suffix[1], "Alt") != (platform == pressingCD) {
				return row, false
			}
			target, err := pressingTarget(c, m.Release, unique, nil)
			if err != nil || target.Number != m.Slot {
				return row, false
			}
			out.AddAlternatives = append(out.AddAlternatives, target)
		}
	}
	if len(out.AddAlternatives) == 0 {
		return row, false
	}
	slices.SortStableFunc(out.AddAlternatives, func(a, b reviewAlternative) int {
		if a.Set != b.Set {
			return strings.Compare(a.Set, b.Set)
		}
		if a.Number != b.Number {
			return a.Number - b.Number
		}
		return strings.Compare(a.Disc, b.Disc)
	})
	_, decisions, err := resolveDiscReview(c, out)
	if err != nil {
		return row, false
	}
	for _, d := range decisions {
		if d.Status == "extended" && slices.ContainsFunc(d.Members, func(m DiscSetMember) bool { return m.Evidence == pressingTrackEvidence }) {
			out.Reason += " At least one slot relies on a complete track list (SHA-1 and size)."
			break
		}
	}
	return out, true
}

func extendReviewedSets(c *cm.Card, row discReview) (*cm.Card, []DiscSetDecision, error) {
	unique := uniqueDiscPayloads(c)
	var adds []cm.LegacyAlternative
	affected := map[string]bool{}
	selected := map[string]bool{}
	for _, a := range row.AddAlternatives {
		target, err := pressingTarget(c, a.Disc, unique, &a)
		if err != nil {
			return nil, nil, err
		}
		if target != a || selected[a.Disc] {
			return nil, nil, fmt.Errorf("duplicate or mismatched pressing %q for %q slot %d", a.Disc, a.Set, a.Number)
		}
		adds = append(adds, cm.LegacyAlternative{Set: a.Set, Number: a.Number, Disc: a.Disc})
		affected[a.Set], selected[a.Disc] = true, true
	}
	for _, s := range row.Sets {
		for _, d := range s.Discs {
			if selected[d.Disc] || slices.ContainsFunc(d.Alternatives, func(key string) bool { return selected[key] }) {
				return nil, nil, fmt.Errorf("new set %q reuses a newly assigned pressing", s.Name)
			}
		}
	}
	next, err := c.WithLegacyAlternatives(adds)
	if err != nil {
		return nil, nil, err
	}
	var decisions []DiscSetDecision
	for _, name := range slices.Sorted(maps.Keys(affected)) {
		set := next.Game.Editions["base"].Releases[name].DiscSet
		if _, ok := set.Extra["reviewed_alternatives"]; ok {
			return nil, nil, fmt.Errorf("existing alternative evidence for %q", name)
		}
		d := DiscSetDecision{Card: c.Folder, Name: name, Status: "extended", Reason: pressingRule}
		for _, slot := range set.Discs {
			m := DiscSetMember{Card: c.Folder, Slot: slot.Number, Release: slot.Disc}
			for _, key := range slot.Alternatives {
				if selected[key] {
					m.Alternatives = append(m.Alternatives, key)
					if !unique[key] || !unique[slot.Disc] {
						m.Evidence = pressingTrackEvidence
					}
				}
			}
			if len(m.Alternatives) > 0 {
				d.Members = append(d.Members, m)
			}
		}
		digest, err := discSetDigest(name, d.Members)
		if err != nil {
			return nil, nil, err
		}
		var evidence yaml.Node
		if err := evidence.Encode(map[string]string{"rule": pressingRule, "declaration_sha256": digest}); err != nil {
			return nil, nil, err
		}
		if set.Extra == nil {
			set.Extra = cm.Extras{}
		}
		set.Extra["reviewed_alternatives"] = evidence
		decisions = append(decisions, d)
	}
	return next, decisions, nil
}
