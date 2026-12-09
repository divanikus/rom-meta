package dat

import (
	"encoding/hex"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/contentidentity"
)

const (
	subtitlePS     = "Sony - PlayStation"
	subtitleSaturn = "Sega - Saturn"
)

var (
	subtitleRevision  = regexp.MustCompile(`^Rev [0-9]+$`)
	subtitleMarker    = regexp.MustCompile(`^(.+) \((Disc|Disk|CD) [0-9]+\)((?: \([^()]+\))+)$`)
	editionQualifier  = regexp.MustCompile(`(?i)^(?:(?:rev(?:ision)?|beta|alt|unl|edc|demo|proto(?:type)?|debug|sample|test|rerelease|version|build|preview|promo|bonus|soundtrack)(?:\b|$)|[0-9]{4}(?:-|$)|[0-9]+M|v[0-9])|\b(?:edition|package|genteiban|tokubetsuban)$`)
	playStationSerial = regexp.MustCompile(`^([A-Z]{4})[- ]?([0-9]{5})(?:#[A-Za-z0-9]*)?$`)
)

// Only the pending template may reinterpret one subtitle per member.
// Preserve candidates as-is. Any unresolved sibling or conflicting default
// restores the original draft for the entire card.
func subtitleDraft(platform string, c *cm.Card, groups []DiscSetDecision, original []reviewSet) []reviewSet {
	if platform != subtitlePS && platform != subtitleSaturn {
		return nil
	}
	var result []reviewSet
	type part struct {
		prefix, marker string
		slot           reviewSlot
		tags           []string
	}
	var parts []part
	type qualifier struct{ prefix, tag string }
	first := map[qualifier]int{}
	shared := map[qualifier]bool{}
	for i, g := range groups {
		if g.Status == "candidate" {
			result = append(result, original[i])
			continue
		}
		if g.Status != "held" || len(g.Members) != 1 {
			return nil
		}
		m := g.Members[0]
		match := subtitleMarker.FindStringSubmatch(m.Release)
		if match == nil || m.Slot < 1 || len(migrationMarker.FindAllStringIndex(m.Release, 2)) != 1 {
			return nil
		}
		p := part{match[1], match[2], reviewSlot{Number: m.Slot, Disc: m.Release}, trailingQualifiers(match[3])}
		for _, tag := range p.tags {
			q := qualifier{p.prefix, tag}
			// Repetition at the same slot across editions still identifies a subtitle.
			if n, ok := first[q]; ok && n != m.Slot {
				shared[q] = true
			}
			first[q] = m.Slot
		}
		parts = append(parts, p)
	}
	if len(parts) < 2 {
		return nil
	}
	byName := map[string][]reviewSlot{}
	markers := map[string]string{}
	for _, p := range parts {
		name := p.prefix
		subtitles := 0
		for _, tag := range p.tags {
			if shared[qualifier{p.prefix, tag}] || protectedQualifier(tag) {
				name += " (" + tag + ")"
			} else {
				subtitles++
			}
		}
		if subtitles != 1 || markers[name] != "" && markers[name] != p.marker {
			return nil
		}
		markers[name] = p.marker
		byName[name] = append(byName[name], p.slot)
	}
	unique := uniqueDiscPayloads(c)
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		slots := byName[name]
		if _, profile := contentidentity.Analyze(name); profile.Kind != "retail" {
			return nil
		}
		slices.SortFunc(slots, func(a, b reviewSlot) int { return a.Number - b.Number })
		if !subtitleEvidence(platform, c, slots, unique) {
			return nil
		}
		result = append(result, reviewSet{Name: name, Expected: len(slots), Discs: slots})
	}
	count := result[0].Expected
	for _, s := range result {
		if len(s.Discs) != count || s.Expected != count {
			return nil
		}
	}
	for _, r := range c.Game.Editions["base"].Releases {
		if r.DiscSet != nil && len(r.DiscSet.Discs) != count {
			return nil
		}
	}
	if _, _, err := resolveReviewed(c, result); err != nil {
		return nil
	}
	return result
}

func protectedQualifier(tag string) bool {
	if tag == "" || editionQualifier.MatchString(tag) {
		return true
	}
	for _, part := range splitQualifier(tag) {
		if isRegion(part) || isLanguage(part) {
			return true
		}
	}
	return false
}

// A unique cue sheet does not distinguish the payload. Count competing
// claims across the whole card, including playable releases and variants.
func discPayloadOwners(c *cm.Card) map[string]string {
	owners := map[string]string{}
	for _, f := range c.Fingerprints.Items {
		file := f.Extra["file"]
		name := catalogyaml.Scalar(catalogyaml.Value(&file, "name"))
		switch strings.ToLower(path.Ext(name)) {
		case ".bin", ".img", ".iso", ".raw", ".chd":
		default:
			continue
		}
		sum := strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(&file, "sha1")))
		if len(sum) != 40 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		if prev, seen := owners[sum]; seen && prev != f.Disc {
			owners[sum] = ""
		} else {
			owners[sum] = f.Disc
		}
	}
	return owners
}

func uniqueDiscPayloads(c *cm.Card) map[string]bool {
	unique := map[string]bool{}
	for _, disc := range discPayloadOwners(c) {
		if disc != "" {
			unique[disc] = true
		}
	}
	return unique
}

func subtitleEvidence(platform string, c *cm.Card, slots []reviewSlot, unique map[string]bool) bool {
	if len(slots) < 2 || len(slots) > 32 {
		return false
	}
	var first *cm.Release
	var version string
	var previousTags []string
	var serials []string
	for i, s := range slots {
		if s.Number != i+1 || !unique[s.Disc] {
			return false
		}
		d := c.Game.Discs[s.Disc]
		if d == nil || d.Authority["source"].Value != "redump" || d.Authority["entry_name"].Value != s.Disc {
			return false
		}
		tags := d.Extra["tags"]
		r, err := migrationDiscMetadata(d)
		values := catalogyaml.Strings(&tags)
		current := d.Authority["version"].Value
		if err != nil {
			return false
		}
		// A repeated revision is edition evidence only if the physical name
		// and DAT version independently spell out the same revision.
		if len(values) > 0 && (platform != subtitlePS || !slices.Equal(values, []string{"revision"}) ||
			!subtitleRevision.MatchString(current) || !strings.HasSuffix(s.Disc, " ("+current+")") ||
			r.Revision != "" && r.Revision != current) {
			return false
		}
		if i == 0 {
			first, version, previousTags = r, current, values
		} else if current != version || !slices.Equal(values, previousTags) || !sameDiscMetadata(first, r) {
			return false
		}
		serial := strings.TrimSpace(d.Authority["serial"].Value)
		if serial == "" {
			return false
		}
		serials = append(serials, serial)
	}
	if platform == subtitleSaturn {
		return !slices.ContainsFunc(serials, func(s string) bool { return s != serials[0] })
	}
	return consecutiveSerials(serials)
}

// A multi-serial release needs one series spanning every slot. Matching
// adjacent pairs independently could silently switch series midway.
func consecutiveSerials(serials []string) bool {
	type series struct {
		prefix      string
		start, step int
	}
	var common map[series]bool
	for i, list := range serials {
		next := map[series]bool{}
		for _, token := range strings.Split(list, ",") {
			m := playStationSerial.FindStringSubmatch(strings.TrimSpace(token))
			if m == nil {
				continue
			}
			n, _ := strconv.Atoi(m[2])
			for _, step := range []int{1, 10000} {
				key := series{m[1], n - i*step, step}
				if i == 0 || common[key] {
					next[key] = true
				}
			}
		}
		if len(next) == 0 {
			return false
		}
		common = next
	}
	return len(common) > 0
}
