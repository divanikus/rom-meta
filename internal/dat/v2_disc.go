package dat

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/contentidentity"
)

const discRuleV2 = "authority-disc-number-v2"

type v2DiscPart struct {
	title, version, label, role, issue, scope string
	member                                    DiscSetMember
}

// An explicit trailing qualifier is required. Never take sequel, year,
// mastering, track or arbitrary subtitle text as a slot or remove it.
var v2DiscQualifier = regexp.MustCompile(`\s*(?:\(([^()]+)\)|\[([^\[\]]+)\])\s*$`)
var v2DiscTrack = regexp.MustCompile(`(?i)[(\[]track\s+[0-9]+[)\]]`)
var v2DiscLike = regexp.MustCompile(`(?i)^(?:disc|disk|cd)\s+(?:[0-9]|[a-z](?:\s|$)|[ivx]+(?:\s|$))`)

func parseV2Disc(name string) (v2DiscPart, bool) {
	p := v2DiscPart{member: DiscSetMember{Release: name, Evidence: name, Slot: -1}}
	base := strings.TrimSpace(name)
	var tail string
	for {
		m := v2DiscQualifier.FindStringIndex(base)
		if m == nil {
			break
		}
		suffix := strings.TrimSpace(base[m[0]:])
		base = strings.TrimSpace(base[:m[0]])
		field := strings.Join(strings.Fields(suffix[1:len(suffix)-1]), " ")
		lower := strings.ToLower(field)
		if strings.HasPrefix(lower, "cd ") {
			field = "Disc " + field[3:]
		}
		if n, count, ok := catalogrules.DiscQualifier(field); ok {
			if p.label != "" {
				p.issue = "multiple disc markers"
			}
			p.label = strings.Fields(field)[1]
			p.member.Token = n
			p.member.Total = count
			continue
		}
		var role string
		switch lower {
		case "opening disc":
			role = "opening"
		case "install disc", "content install disc":
			role = "install"
		case "game disc":
			role = "game"
		case "play disc":
			role = "play"
		case "bonus disc", "movie disc", "trailer disc", "special disc", "append disc", "extra disc", "soundtrack disc":
			p.issue = "supplementary media require explicit membership"
		default:
			if v2DiscLike.MatchString(field) {
				p.issue = "unsupported disc marker"
			}
		}
		if role != "" {
			if p.role != "" {
				p.issue = "multiple disc roles"
			}
			p.role = role
		} else {
			tail = " " + suffix + tail
		}
	}
	if p.label == "" && p.role == "" && p.issue == "" {
		return v2DiscPart{}, false
	}
	if v2DiscTrack.MatchString(name) {
		p.issue = "track is not a standalone disc"
	}
	p.title = strings.TrimSpace(base + tail)
	if p.title == "" {
		p.issue = "missing disc set title"
		p.title = name
	}
	if p.label == "" && p.issue == "" {
		p.issue = "disc role without explicit numbering"
	}
	_, profile := contentidentity.Analyze(p.title)
	if p.issue == "" && profile.Kind != "retail" && profile.Kind != "prototype" && profile.Kind != "beta" && profile.Kind != "debug" {
		p.issue = "supplement or development role requires explicit membership"
	}
	return p, true
}

// Group within the caller's established card (or one observed directory).
// One release key cannot silently merge distinct mastering versions.
func v2DiscGroups(parts []v2DiscPart) []DiscSetDecision {
	groups := map[string][]v2DiscPart{}
	for _, p := range parts {
		groups[p.title] = append(groups[p.title], p)
	}
	counts := map[string]int{}
	for name := range groups {
		counts[strings.ToLower(name)]++
	}
	var decisions []DiscSetDecision
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		group := groups[key]
		slices.SortFunc(group, func(a, b v2DiscPart) int { return strings.Compare(a.member.Release, b.member.Release) })
		var members []DiscSetMember
		issue := ""
		for _, p := range group {
			if p.scope != group[0].scope {
				issue = "mixed disc authorities, revisions, regions or languages"
			}
			if p.version != group[0].version {
				issue = "mixed disc versions"
			}
			if p.issue != "" {
				issue = p.issue
			}
			members = append(members, p.member)
		}
		if issue == "" && counts[strings.ToLower(key)] > 1 {
			issue = "set names differ only by case"
		}
		if issue == "" {
			members, issue = proposedDiscSlots(members)
		}
		d := DiscSetDecision{Name: key, Members: members, Status: "added", Reason: "complete explicit disc numbering"}
		if issue != "" {
			holdV2Set(&d, issue)
		}
		decisions = append(decisions, d)
	}
	return decisions
}

func holdV2Set(d *DiscSetDecision, reason string) {
	d.Status = "held"
	d.Reason = reason
	d.Resolve = "Review disc numbering, edition and membership"
}

func assembleV2Discs(c *catalogmodel.Card, ed *catalogmodel.Edition, parts []v2DiscPart, plan Plan, report *DiscSetReport) error {
	if len(parts) == 0 {
		return nil
	}
	byName := map[string]v2DiscPart{}
	for _, p := range parts {
		byName[p.member.Release] = p
	}
	reserved := map[string]bool{"base": true}
	for name := range ed.Releases {
		reserved[strings.ToLower(name)] = true
	}
	for _, d := range v2DiscGroups(parts) {
		d.Platform = plan.PlatformName
		d.Card = c.Folder
		if d.Status == "added" && (reserved[strings.ToLower(d.Name)] || variantMediaTaken(&c.Game, d.Name)) {
			holdV2Set(&d, "set name collides with an existing key")
		}
		set := &catalogmodel.DiscSet{}
		for i, m := range d.Members {
			d.Members[i].Card = c.Folder
			disc := c.Game.Discs[m.Release]
			if d.Status == "held" {
				disc.Hold = d.Reason
				var meta yaml.Node
				if err := meta.Encode(map[string]string{"rule": discRuleV2, "hold": d.Reason}); err != nil {
					return err
				}
				disc.Extra["inference"] = meta
				continue
			}
			p := byName[m.Release]
			set.Discs = append(set.Discs, catalogmodel.Disc{Number: m.Slot, Label: p.label, Role: p.role, Disc: m.Release})
		}
		if d.Status == "added" {
			digest, err := discSetDigest(d.Name, map[string]any{"discs": set.Discs})
			if err != nil {
				return fmt.Errorf("disc membership digest: %w", err)
			}
			var meta yaml.Node
			if err := meta.Encode(map[string]string{"rule": discRuleV2, "source_revision": plan.Version, "declaration_sha256": digest}); err != nil {
				return err
			}
			set.Extra = catalogmodel.Extras{"inference": meta}
			r := v2Release(d.Name)
			r.DiscSet = set
			ed.Releases[d.Name] = r
		}
		report.add(d)
	}
	return nil
}

// InferV2DiscKeys reviews orphan v1 records after platform companion
// resolution. A candidate is evidence for review only. Never infer from an
// accepted slot, a broken declaration or the contents of another card.
func InferV2DiscKeys(c *catalogmodel.Card) DiscSetReport {
	var report DiscSetReport
	if c == nil || c.Version != 1 {
		return report
	}
	var parts []v2DiscPart
	for key, disc := range c.Game.Discs {
		if !c.LegacyDiscFragment(key) {
			continue
		}
		p, ok := parseV2Disc(key)
		if source, parsed := parseV2Disc(disc.Authority["entry_name"].Value); parsed {
			if ok && (p.title != source.title || p.member.Token != source.member.Token || p.member.Total != source.member.Total || p.role != source.role || p.issue != source.issue) {
				source.issue = "conflicting disc key and authority name"
			}
			p, ok = source, true
		}
		if !ok {
			p = v2DiscPart{title: key, issue: "no explicit disc numbering in key or authority", member: DiscSetMember{Evidence: key, Slot: -1}}
		}
		p.member.Card, p.member.Release = c.Folder, key
		// Structured corrections can distinguish otherwise identical titles.
		p.version = disc.Authority["version"].Value
		scope := []string{disc.Authority["source"].Value, disc.Extra["revision"].Value}
		for _, field := range []string{"regions", "languages"} {
			node := disc.Extra[field]
			values := catalogyaml.Strings(&node)
			slices.Sort(values)
			scope = append(scope, strings.Join(values, "\x1f"))
		}
		p.scope = strings.Join(scope, "\x00")
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return report
	}
	reserved := map[string]bool{}
	for name := range c.Inventory {
		reserved[strings.ToLower(name)] = true
	}
	for name := range c.Game.Editions {
		reserved[strings.ToLower(name)] = true
	}
	// Original names still identify v1 declarations, even where an invalid
	// declaration was held or a collision required a different release key.
	sets := c.Game.Extra["disc_sets"]
	for i := 0; i+1 < len(sets.Content); i += 2 {
		reserved[strings.ToLower(sets.Content[i].Value)] = true
	}
	for _, d := range v2DiscGroups(parts) {
		d.Card = c.Folder
		if d.Status == "added" {
			if reserved[strings.ToLower(d.Name)] || variantMediaTaken(&c.Game, d.Name) {
				holdV2Set(&d, "set name collides with an existing key")
			} else {
				d.Status = "candidate"
				d.Resolve = "Confirm edition and membership before creating a release"
			}
		}
		report.add(d)
	}
	return report
}

// InferV2DiscPaths applies the same whole-set rules to primary optical
// images and descriptors, without reading files or asserting a binding.
// Never combine folders or count their track files as additional media.
func InferV2DiscPaths(paths []string) DiscSetReport {
	var report DiscSetReport
	dirs := map[string][]v2DiscPart{}
	for _, name := range paths {
		normalized := strings.ReplaceAll(name, "\\", "/")
		dir, leaf := path.Dir(normalized), path.Base(normalized)
		ext := path.Ext(leaf)
		switch strings.ToLower(ext) {
		case ".chd", ".iso", ".cue", ".gdi", ".ccd", ".mds", ".cdi", ".pbp", ".rvz", ".cso":
		default:
			report.Skipped++
			continue
		}
		stem := strings.TrimSuffix(leaf, ext)
		if catalogrules.IsBIOSName(stem) || v2DiscTrack.MatchString(stem) {
			report.Skipped++
			continue
		}
		p, ok := parseV2Disc(stem)
		if !ok {
			report.Skipped++
			continue
		}
		p.member.Card = dir
		p.member.Release = name
		dirs[dir] = append(dirs[dir], p)
	}
	for _, dir := range slices.Sorted(maps.Keys(dirs)) {
		for _, d := range v2DiscGroups(dirs[dir]) {
			d.Card = dir
			report.add(d)
		}
	}
	return report
}
