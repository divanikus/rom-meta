package discreview

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
	"rommeta/internal/regions"
)

// Hypothesis is navigation evidence only. Group refers to a one-based native
// group. Zero means no native grouping passed and no slots may be inferred
// from this hint. Holds are scoped to this group and its members, plus any
// card-wide holds. The original findings and whole-card status still apply.
type Hypothesis struct {
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Members     []Member `json:"members"`
	Group       int      `json:"group,omitempty"`
	Holds       []string `json:"holds,omitempty"`
	Differences []string `json:"differences,omitempty"`
	Details     []string `json:"details,omitempty"`
}

var (
	releaseLanguages = regexp.MustCompile(` \(([A-Z][a-z](?:,[A-Z][a-z])+)\)$`)
	serialTag        = regexp.MustCompile(`^ \((SLPM|SLPS)-([0-9]{5})\)$`)
	pressingTag      = regexp.MustCompile(`(?i) \((Alt( \d+)?|\d+M[^()]*)\)$`)
	betaDate         = regexp.MustCompile(` \(Beta\) \(([0-9]{4}-[0-9]{2}-[0-9]{2})\)$`)
	// Restrict shared-first suggestions to explicit network service labels.
	// Unknown edition tags and alternate pressings must not become choices.
	providerTag = regexp.MustCompile(`(?i)^ \((@nifty|BIGLOBE|NTT-BB|OCN|So-net|Yahoo! BB|isao\.net|plala)\)$`)
)

func hypotheses(c *cm.Card, r *Proposal) []Hypothesis {
	var out []Hypothesis
	for i, g := range r.Groups {
		h := Hypothesis{Kind: "native_group", Name: g.Name, Members: slices.Clone(g.Members), Group: i + 1}
		if match := betaDate.FindStringSubmatch(g.Name); match != nil {
			if _, err := time.Parse(time.DateOnly, match[1]); err == nil {
				h.Kind = "dated_beta"
				h.Details = []string{"check_build_completeness"}
			}
		}
		out = append(out, h)
	}
	// Do not change the result of GroupKeys, even for an unambiguous hint.
	// Only compare ungrouped keys with each other, keeping edition boundaries.
	type bucket struct{ prefix, marker string }
	numbered := map[bucket][]keyPart{}
	roles := map[string][]Member{}
	for _, k := range r.Remaining {
		p := readKey(k)
		if p.marker != "" {
			prefix := strings.TrimSpace(p.prefix)
			b := bucket{withoutLanguages(prefix), p.marker}
			numbered[b] = append(numbered[b], p)
		} else if p.member.Role == "play" || p.member.Role == "install" {
			base, ok := strings.CutSuffix(k, " ("+p.member.Subtitle+")")
			if ok && strings.TrimSpace(base) != "" {
				roles[base] = append(roles[base], p.member)
			}
		}
	}
	var extra []Hypothesis
	for base, members := range roles {
		if len(members) == 2 && members[0].Role != members[1].Role {
			// Listing order conveys neither a printed number nor a boot choice.
			slices.SortFunc(members, func(a, b Member) int { return strings.Compare(a.Key, b.Key) })
			extra = append(extra, Hypothesis{Kind: "play_install", Name: base, Members: members, Details: []string{"check_install_requirement"}})
		}
	}
	for b, parts := range numbered {
		slices.SortFunc(parts, func(a, b keyPart) int {
			return cmp.Or(cmp.Compare(a.member.Position, b.member.Position), strings.Compare(a.member.Key, b.member.Key))
		})
		extra = append(extra, numberedHints(b.prefix, parts)...)
	}
	seen := map[string]bool{}
	for _, h := range extra {
		for _, m := range h.Members {
			seen[m.Key] = true
		}
	}
	same := len(r.Fragments) > 0 && r.Fragments[0].Position >= 0
	for _, m := range r.Fragments {
		same = same && m.Position == r.Fragments[0].Position
	}
	for _, k := range r.Remaining {
		if !seen[k] {
			extra = append(extra, orphanHint(r, k, same))
		}
	}
	slices.SortFunc(extra, func(a, b Hypothesis) int {
		return cmp.Or(strings.Compare(a.Members[0].Key, b.Members[0].Key), strings.Compare(a.Name, b.Name))
	})
	out = append(out, extra...)
	for i := range out {
		out[i].explain(c, r)
	}
	return out
}

func withoutLanguages(prefix string) string {
	loc := releaseLanguages.FindStringSubmatchIndex(prefix)
	if loc == nil {
		return prefix
	}
	for _, code := range strings.Split(prefix[loc[2]:loc[3]], ",") {
		if _, region := regions.NormalizeDATDisplay(code); region || !dat.ProtectedDiscQualifier(code) {
			return prefix
		}
	}
	return prefix[:loc[0]]
}

func numberedHints(name string, parts []keyPart) []Hypothesis {
	if len(parts) < 2 || parts[0].member.Position != 1 || parts[len(parts)-1].member.Position != 2 {
		return nil
	}
	a, b := parts[0], parts[1]
	for _, p := range parts {
		if p.slot.Total != a.slot.Total || p.slot.Total != "" && p.slot.Total != "2" {
			return nil
		}
	}
	if len(parts) == 2 && strings.TrimSpace(a.prefix) != strings.TrimSpace(b.prefix) && (strings.TrimSpace(a.prefix) == name || strings.TrimSpace(b.prefix) == name) {
		// Permit exactly one trailing language list to differ. Check the names
		// again with the same conservative subtitle and numbering rules.
		ka := name + " " + strings.TrimPrefix(a.member.Key, a.prefix)
		kb := name + " " + strings.TrimPrefix(b.member.Key, b.prefix)
		groups, _ := GroupKeys([]string{ka, kb})
		if len(groups) == 1 && len(groups[0].Members) == 2 {
			m := groups[0].Members
			m[0].Key, m[1].Key = a.member.Key, b.member.Key
			return []Hypothesis{{Kind: "asymmetric_language", Name: groups[0].Name, Members: m, Details: []string{"check_language_scope"}}}
		}
	}
	// Never compare two different language lists or combine an unmarked
	// first disc with several possible language-specific second discs.
	for _, p := range parts {
		if p.prefix != a.prefix {
			return nil
		}
	}
	name = strings.TrimSpace(a.prefix)
	var out []Hypothesis
	if len(parts) > 2 && a.suffix == "" && b.member.Position == 2 {
		labels := map[string]bool{}
		for _, p := range parts[1:] {
			tag := strings.ToLower(p.suffix)
			if !providerTag.MatchString(p.suffix) || labels[tag] {
				return nil
			}
			labels[tag] = true
			out = append(out, Hypothesis{Kind: "provider_choice", Name: name + p.suffix, Members: []Member{a.member, p.member}, Details: []string{"check_shared_first", "check_provider"}})
		}
		return out
	}
	// Partition explicitly printed serials by family. A neighboring serial
	// alone cannot establish compatibility across imprints or editions.
	series := map[string][]keyPart{}
	for _, p := range parts {
		if match := serialTag.FindStringSubmatch(p.suffix); match != nil {
			series[match[1]] = append(series[match[1]], p)
		}
	}
	for _, pair := range series {
		if len(pair) != 2 || pair[0].member.Position != 1 || pair[1].member.Position != 2 {
			continue
		}
		first, _ := strconv.Atoi(serialTag.FindStringSubmatch(pair[0].suffix)[2])
		second, _ := strconv.Atoi(serialTag.FindStringSubmatch(pair[1].suffix)[2])
		if second == first+1 {
			out = append(out, Hypothesis{Kind: "serial_pair", Name: name + pair[0].suffix + pair[1].suffix, Members: []Member{pair[0].member, pair[1].member}, Details: []string{"check_serial_family"}})
		}
	}
	return out
}

func orphanHint(r *Proposal, k string, same bool) Hypothesis {
	p := readKey(k)
	m := p.member
	h := Hypothesis{Kind: "unmatched", Name: k, Members: []Member{m}}
	if same {
		h.Details = append(h.Details, "only_one_position")
	}
	if same && m.Position == 2 {
		h.Details = append(h.Details, "only_position_2")
	}
	switch {
	case k == r.Volume || (len(r.Fragments) == 1 && m.Position > 0 && m.Role == "" && len(p.labels) == 1 && strings.HasSuffix(r.Folder, " "+p.labels[0]) && !dat.ProtectedDiscQualifier(strings.Trim(p.labels[0], "()[]"))):
		h.Kind = "volume"
		h.Details = append(h.Details, "check_independent_use")
	case m.Role == "bonus" || m.Role == "movie" || m.Role == "trailer":
		h.Kind = "bonus_owner"
		h.Details = append(h.Details, "check_main_release", "check_independent_use")
	case m.Position < 0 && m.Role != "":
		h.Kind = "role_only"
		h.Details = append(h.Details, "check_role")
	case same && m.Position == 2:
		h.Kind = "second_disc_only"
		h.Details = append(h.Details, "check_main_release", "check_content_or_installer")
	case same:
		h.Kind = "single_position"
		h.Details = append(h.Details, "check_other_positions")
	default:
		h.Details = append(h.Details, "check_qualifiers_and_positions")
	}
	if pressingTag.MatchString(k) {
		h.Details = append(h.Details, "check_alternative_pressing")
	}
	if betaDate.MatchString(k) {
		h.Details = append(h.Details, "check_build_completeness")
	}
	if m.Role == "install" || m.Role == "content" || m.Role == "data" {
		h.Details = append(h.Details, "check_main_release", "check_content_or_installer")
	}
	return h
}

func (h *Hypothesis) explain(c *cm.Card, r *Proposal) {
	keys := map[string]bool{}
	diff := map[string]bool{}
	var first discMetadata
	for i, m := range h.Members {
		keys[m.Key] = true
		if m.Key == r.Default {
			h.Details = append(h.Details, "physical_default")
		}
		if c == nil || c.Game.Discs[m.Key] == nil {
			continue
		}
		meta, _ := readDiscMetadata(c.Game.Discs[m.Key])
		if i == 0 {
			first = meta
			continue
		}
		if meta.regions != first.regions {
			diff["regions"] = true
		}
		if meta.languages != first.languages {
			diff["languages"] = true
		}
		if meta.tags != first.tags {
			diff["tags"] = true
		}
		if meta.status != first.status {
			diff["status"] = true
		}
		if meta.revision != first.revision {
			diff["revision"] = true
		}
		if meta.version != first.version {
			diff["version"] = true
		}
	}
	h.Differences = slices.Sorted(maps.Keys(diff))
	for _, f := range r.Findings {
		if f.Group != 0 && f.Group != h.Group || f.Key != "" && !keys[f.Key] {
			continue
		}
		switch {
		case f.Severity == "hold":
			h.Holds = append(h.Holds, f.Code)
		case f.Code == "serial_difference" || f.Code == "risky_default" || f.Code == "shared_track":
			h.Details = append(h.Details, f.Code)
		}
	}
	if h.Group == 0 && len(diff) > 0 {
		h.Holds = append(h.Holds, "group_metadata_mismatch")
	}
	slices.Sort(h.Details)
	h.Details = slices.Compact(h.Details)
	slices.Sort(h.Holds)
	h.Holds = slices.Compact(h.Holds)
}
