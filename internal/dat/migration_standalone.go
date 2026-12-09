package dat

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

const standaloneRule = "reviewed-standalone-disc-v1"

// Retain the original release key. The review marker distinguishes an
// intentional standalone volume from an accidental change of ownership.
func markStandalone(c *cm.Card, key string) error {
	r := c.Game.Editions["base"].Releases[key]
	if _, exists := r.Extra["standalone_review"]; exists || v2Field(r.Extra, "addon_review", "rule") == addonRule {
		return fmt.Errorf("standalone review would overwrite evidence on %q", key)
	}
	if r.Extra == nil {
		r.Extra = cm.Extras{}
	}
	r.Extra["standalone_review"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: standaloneRule}
	return nil
}

func isReviewedStandalone(r *cm.Release, key string) bool {
	if r == nil || r.DiscSet != nil || r.MAME != nil || r.ScummVM != nil || r.Other != nil || !slices.Contains(r.LegacyKeys, key) {
		return false
	}
	n := r.Extra["standalone_review"]
	return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" && n.Value == standaloneRule
}

func resolveStandalone(c *cm.Card, row discReview) (*cm.Card, []DiscSetDecision, error) {
	promote := c.WithStandaloneDiscs
	if c.IsNativeReview() {
		promote = c.WithNativeStandaloneDiscs
	}
	next, err := promote(row.Standalone)
	if err != nil {
		return nil, nil, err
	}
	var decisions []DiscSetDecision
	for _, key := range row.Standalone {
		if base, role := cm.NativeStandaloneRole(key); c.IsNativeReview() && role != "" {
			if err := checkStandaloneRole(c, key, base, role); err != nil {
				return nil, nil, err
			}
		} else if err := checkIndependentDisc(c, key); err != nil {
			return nil, nil, err
		}
		if err := markStandalone(next, key); err != nil {
			return nil, nil, err
		}
		decisions = append(decisions, DiscSetDecision{Card: c.Folder, Name: key, Status: "standalone", Reason: standaloneRule})
	}
	return next, decisions, nil
}

func checkStandaloneRole(c *cm.Card, key, base, role string) error {
	if _, recognized := parseV2Disc(base); recognized || strings.TrimSpace(base) == "" || v2DiscTrack.MatchString(key) {
		return fmt.Errorf("conflicting standalone markers on %q", key)
	}
	tags := c.Game.Discs[key].Extra["tags"]
	for _, tag := range catalogyaml.Strings(&tags) {
		if strings.EqualFold(strings.TrimSpace(tag), role) {
			continue
		}
		name := tag
		if !strings.ContainsAny(tag, "([") {
			name = "Title (" + tag + ")"
		}
		if _, recognized := parseV2Disc(name); recognized || v2DiscTrack.MatchString(name) {
			return fmt.Errorf("conflicting standalone tags on %q", key)
		}
	}
	return nil
}

type volumeFamily struct {
	stem, region string
	before       bool
}
type volume struct {
	card       *cm.Card
	key, label string
	number     int
	reviewed   *cm.Release
}

var volumeKey = regexp.MustCompile(`^(.+) \(([^()]+)\) \(Disc ([0-9]+)\)(.*)$`)
var volumeLabel = regexp.MustCompile(`^ \(([^()]+)\)$`)

// Group only for presentation. Each proposal belongs to one folder and
// needs its own confirmation, even for an apparently consecutive series.
func standaloneDrafts(platform string, cards []*cm.Card) map[string]discReview {
	return volumeDrafts(platform, cards, 1)
}

func volumeDrafts(platform string, cards []*cm.Card, version int) map[string]discReview {
	if platform != "Philips - CD-i" {
		return nil
	}
	families := map[volumeFamily][]volume{}
	for _, c := range cards {
		if c.Version != version {
			continue
		}
		add := func(key string, reviewed *cm.Release) {
			m := volumeKey.FindStringSubmatch(key)
			if m == nil {
				return
			}
			f := volumeFamily{stem: m[1], region: m[2]}
			n, _ := strconv.Atoi(m[3])
			v := volume{card: c, key: key, number: n, reviewed: reviewed}
			if label := volumeLabel.FindStringSubmatch(m[4]); label != nil {
				v.label = label[1]
			} else if m[4] == "" {
				if i := strings.LastIndex(f.stem, " - "); i > 0 && c.Folder == f.stem {
					f.before = true
					v.label = f.stem[i+3:]
					f.stem = f.stem[:i]
				}
			}
			families[f] = append(families[f], v)
		}
		for key := range c.Game.Discs {
			add(key, nil)
		}
		if version == 2 {
			for _, ed := range c.Game.Editions {
				for key, r := range ed.Releases {
					if _, marked := r.Extra["standalone_review"]; marked {
						add(key, r)
					}
				}
			}
		}
	}
	drafts := map[string]discReview{}
	for family, group := range families {
		if version == 2 && slices.ContainsFunc(group, func(m volume) bool { return strings.Contains(strings.ToLower(m.label), "documentation") }) {
			continue
		}
		if !volumeSeries(family, group) {
			continue
		}
		for _, v := range group {
			if v.reviewed != nil {
				continue
			}
			reason := fmt.Sprintf("Possible standalone volume %d of %d observed for %q (%s). Verify independent launch before confirming.", v.number, len(group), family.stem, family.region)
			if family.before {
				reason += " Grouped by title stem only."
			}
			if slices.ContainsFunc(group, func(m volume) bool { return strings.Contains(strings.ToLower(m.label), "documentation") }) {
				reason += " Check game and documentation roles against companion sets."
			}
			drafts[v.card.Folder] = discReview{Game: v.card.Folder, Source: reviewSource(v.card), Reason: reason, Standalone: []string{v.key}}
		}
	}
	return drafts
}

func volumeCandidate(c *cm.Card, key string) bool {
	if len(c.Game.Discs) != 1 {
		return false
	}
	if c.Version == 1 {
		return c.LegacyDiscFragment(key) && len(c.Game.Editions["base"].Releases) == 0 && c.Game.Extra["default_release"].Value == key
	}
	n := c.Game.Extra["migration_review"]
	return c.HasDeferredDiscs() && len(c.Game.Editions) == 0 && c.DeferredFragment(key) && catalogyaml.Scalar(catalogyaml.Value(&n, "default_release")) == key
}

// A confirmed member contributes only evidence. Reuse the same metadata,
// numbering and full-card hash checks without restoring a hold or exposing
// the direct release as another pending decision.
func reviewedSeriesEvidence(c *cm.Card, key string, r *cm.Release) *cm.Card {
	e := c.Game.Editions["base"]
	if c.Version != 2 || c.Game.SchemaVersion != 2 || c.Game.AddonFor != nil || len(c.Game.Discs) != 0 ||
		len(c.Game.Editions) != 1 || e == nil || len(e.Releases) != 1 || e.Releases[key] != r ||
		c.Game.DefaultEdition != "base" || e.DefaultRelease != key || !isReviewedStandalone(r, key) ||
		len(r.Regions) != 1 || len(r.Languages) > 0 || r.Revision != "" || (r.Status != "" && r.Status != "retail") {
		return nil
	}
	if _, pending := c.Game.Extra["migration_review"]; pending {
		return nil
	}
	if _, held := r.Extra["hold"]; held {
		return nil
	}
	if _, addon := r.Extra["addon_review"]; addon {
		return nil
	}
	extra := v2Fields(map[string]string{"regions": r.Regions[0]})
	if tags, ok := r.Extra["tags"]; ok {
		extra["tags"] = tags
	}
	view := *c
	view.Game.Discs = map[string]*cm.Entry{key: {Title: r.Title, Authority: r.Authority, Extra: extra}}
	view.Fingerprints.Items = slices.Clone(c.Fingerprints.Items)
	for i := range view.Fingerprints.Items {
		f := &view.Fingerprints.Items[i]
		if f.Edition == "base" && f.Release == key {
			f.Edition, f.Release, f.Disc = "", "", key
		}
	}
	return &view
}

func volumeSeries(family volumeFamily, group []volume) bool {
	if len(group) < 2 || family.before && len(group) < 3 {
		return false
	}
	labels := map[string]bool{}
	numbers := map[int]bool{}
	hashes := map[string]bool{}
	var version string
	for i, v := range group {
		c, key := v.card, v.key
		label := strings.ToLower(strings.TrimSpace(v.label))
		if label == "" || protectedQualifier(v.label) || labels[label] || numbers[v.number] || v.number < 1 || v.number > len(group) {
			return false
		}
		labels[label], numbers[v.number] = true, true
		if v.reviewed != nil {
			c = reviewedSeriesEvidence(c, key, v.reviewed)
			if c == nil {
				return false
			}
		} else if !volumeCandidate(c, key) {
			return false
		}
		entry := c.Game.Discs[key]
		title, folder := family.stem, family.stem+" ("+v.label+")"
		if family.before {
			title = family.stem + " - " + v.label
			folder = title
		}
		if c.Folder != folder || entry.Title != title || entry.Authority["source"].Value != "redump" || entry.Authority["entry_name"].Value != key {
			return false
		}
		r, err := migrationDiscMetadata(entry)
		if err != nil || len(r.Regions) != 1 || r.Regions[0] != family.region || len(r.Languages) > 0 || r.Revision != "" {
			return false
		}
		tags := entry.Extra["tags"]
		for _, t := range catalogyaml.Strings(&tags) {
			if t != "revision" {
				return false
			}
		}
		if i == 0 {
			version = entry.Authority["version"].Value
		} else if entry.Authority["version"].Value != version {
			return false
		}
		found := false
		for sum, owner := range discPayloadOwners(c) {
			if owner != key {
				continue
			}
			if hashes[sum] {
				return false
			}
			hashes[sum] = true
			found = true
		}
		if !found {
			return false
		}
		if c.Version == 2 {
			if _, exists := entry.Extra["standalone_review"]; exists || v2Field(entry.Extra, "addon_review", "rule") == addonRule || checkIndependentDisc(c, key) != nil {
				return false
			}
		} else if _, _, err := resolveDiscReview(c, discReview{Standalone: []string{key}}); err != nil {
			return false
		}
	}
	return true
}

// Neither a standalone volume nor an inventory add-on can override
// explicit evidence that this fragment belongs to a numbered set.
func checkIndependentDisc(c *cm.Card, key string) error {
	entry := c.Game.Discs[key]
	tags := entry.Extra["tags"]
	var token string
	for _, name := range append([]string{key, entry.Authority["entry_name"].Value}, catalogyaml.Strings(&tags)...) {
		// A tag or the complete key may be a bare qualifier.
		if !strings.ContainsAny(name, "([") {
			name = "Volume (" + name + ")"
		}
		p, ok := parseV2Disc(name)
		n := strings.TrimLeft(p.member.Token, "0")
		if n == "" && p.member.Token != "" {
			n = "0"
		}
		ambiguous := p.issue == "multiple disc markers" || p.issue == "unsupported disc marker" || p.issue == "multiple disc roles"
		mismatch := n != "" && token != "" && n != token
		if v2DiscTrack.MatchString(name) || ok && (p.member.Total != "" || ambiguous || mismatch) {
			return fmt.Errorf("conflicting independent disc evidence for %q", key)
		}
		if n != "" {
			token = n
		}
	}
	if token == "" {
		return fmt.Errorf("missing independent disc number for %q", key)
	}
	return nil
}
