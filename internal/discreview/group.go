package discreview

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rommeta/internal/catalogrules"
	"rommeta/internal/dat"
)

// Group is a candidate sequence for one card. A contiguous sequence is not
// evidence of completeness, independent use or a preferred boot member.
type Group struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Members []Member `json:"members"`
}

// Member retains the original physical key. Position -1 means that an
// individual key has no unambiguous numeric position. Zero is a real slot.
type Member struct {
	Key      string `json:"key"`
	Position int    `json:"position"`
	Role     string `json:"role,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
}

var (
	keyTag         = regexp.MustCompile(`\([^()]+\)|\[[^\[\]]+\]`)
	keyTrack       = regexp.MustCompile(`(?i)^(?:track|disc|disk|cd)\s+\d`)
	modeLabel      = regexp.MustCompile(`(?i)\b(?:single[- ]?play(?:er)?|multiplay(?:er)?|campaign|co-op)\b`)
	subtitleNumber = regexp.MustCompile(`(?i)^(?:volume|part|episode|(?:campaign part|single player disc)) (\d+)\b`)
	nameLabel      = regexp.MustCompile(`^[\pL]{3,}$`)
	editionLabel   = regexp.MustCompile(`(?i)\b(?:rev(?:ision)?|edition|release|build|ver(?:sion)?|beta|debug|trial|prototype|genteiban|seisanban|standard|deluxe|limited|original|retail|promo|preview|[0-9]{4})\b`)
)

// These are descriptive hints, never declarations of optionality or launch
// order. Keep the original label even for mixed roles.
func discRole(text string) string {
	label := strings.ToLower(text)
	switch label {
	case "play", "game", "play disc", "play disk", "game disc", "game disk", "disque de jeu", "spieldisc", "igrovoj":
		return "play"
	case "install", "install disc", "installation disc", "content install disc", "dlc installer", "additional content packs install disc":
		return "install"
	case "opening disc", "introduction":
		return "opening"
	case "bonus disc", "movie disc", "trailer disc", "special disc", "append disc", "extra disc", "soundtrack disc", "data disc":
		return strings.TrimSuffix(label, " disc")
	case "runtime environment":
		return "runtime"
	case "software packages", "tsuika contents disc", "voice over pack":
		return "content"
	}
	switch {
	case strings.HasSuffix(label, " voice over"):
		return "voice"
	case modeLabel.MatchString(label):
		return "mode"
	case strings.Contains(label, "interviews") && strings.HasSuffix(label, " demo"):
		return "extras"
	}
	return ""
}

type keyPart struct {
	member                 Member
	slot                   dat.DiscSetMember
	prefix, marker, suffix string
	labels                 []string
}

// Only well-formed trailing tag sequences can contribute a position.
// A second marker, track, bare number or embedded title is never a disc.
func readKey(key string) keyPart {
	invalid := keyPart{member: Member{Key: key, Position: -1}}
	p := invalid
	end := 0
	for _, loc := range keyTag.FindAllStringIndex(key, -1) {
		raw := key[loc[0]:loc[1]]
		tag := strings.Join(strings.Fields(raw[1:len(raw)-1]), " ")
		if end > 0 && strings.TrimSpace(key[end:loc[0]]) != "" {
			return invalid
		}
		marker := tag
		if len(tag) > 3 && strings.EqualFold(tag[:3], "CD ") {
			marker = "Disc " + tag[3:]
		}
		if token, total, ok := catalogrules.DiscQualifier(marker); ok {
			if p.marker != "" || strings.TrimSpace(key[:loc[0]]) == "" {
				return invalid
			}
			p.prefix = key[:loc[0]]
			p.marker = raw[:1] + strings.Fields(tag)[0]
			p.slot = dat.DiscSetMember{Release: key, Token: token, Total: total}
			p.suffix = key[loc[1]:]
			if n, err := strconv.Atoi(token); err == nil && n <= 32 {
				p.member.Position = n
			}
		} else {
			if keyTrack.MatchString(tag) {
				return invalid
			}
			if role := discRole(tag); role != "" {
				if p.member.Role != "" {
					return invalid
				}
				p.member.Role = role
				p.member.Subtitle = tag
			}
			if p.marker != "" {
				p.labels = append(p.labels, raw)
			}
		}
		if p.marker != "" {
			end = loc[1]
		}
	}
	if end > 0 && strings.TrimSpace(key[end:]) != "" {
		return invalid
	}
	return p
}

// DescribeKey reports explicit roles even for a standalone unnumbered image.
func DescribeKey(key string) Member {
	return readKey(key).member
}

// Labels repeated at the same slot across editions can corroborate names
// such as character subtitles. Never erase a language, region or build tag.
func repeatedNames(parts []keyPart) map[string]string {
	names := map[string]string{}
	first := map[string]string{}
	scope := map[string]string{}
	for _, p := range parts {
		for _, raw := range p.labels {
			tag := strings.TrimSuffix(raw[1:len(raw)-1], " Side")
			if !nameLabel.MatchString(tag) || dat.ProtectedDiscQualifier(tag) {
				continue
			}
			if token, ok := first[tag]; !ok {
				first[tag] = p.slot.Token
				scope[tag] = p.prefix
			} else if token != p.slot.Token {
				first[tag] = ""
				delete(names, tag)
			} else if scope[tag] != p.prefix {
				names[tag] = token
			}
		}
	}
	return names
}

func (p keyPart) isSubtitle(tag string, names map[string]string) bool {
	if editionLabel.MatchString(tag) {
		return false
	}
	if n := subtitleNumber.FindStringSubmatch(tag); n != nil {
		number, err := strconv.Atoi(n[1])
		return err == nil && p.member.Position == number
	}
	if p.member.Role != "" && p.member.Subtitle == tag {
		return true
	}
	if dat.ProtectedDiscQualifier(tag) {
		return false
	}
	if names[strings.TrimSuffix(tag, " Side")] == p.slot.Token {
		return true
	}
	// A compilation often embeds each part in its title. Also accept
	// descriptive subtitles that repeat a distinctive title stem.
	title, _, _ := strings.Cut(p.prefix, " (")
	stem, _, _ := strings.Cut(strings.TrimSuffix(tag, " Disc"), " - ")
	if len(stem) >= 4 && strings.Contains(" "+title+" ", " "+stem+" ") {
		return true
	}
	if before, _, ok := strings.Cut(tag, " - "); ok {
		first, _, _ := strings.Cut(before, " ")
		return len(first) >= 4 && strings.HasPrefix(title, first+" ")
	}
	return false
}

// GroupKeys partitions the deferred keys of a single card. Unknown tags
// stay in the edition signature. Inputs are never rewritten, and both
// the candidate list and the remainder are deterministic.
func GroupKeys(keys []string) (groups []Group, remaining []string) {
	var parts []keyPart
	for _, key := range keys {
		p := readKey(key)
		if p.marker == "" {
			remaining = append(remaining, key)
			continue
		}
		parts = append(parts, p)
	}
	names := repeatedNames(parts)
	type signature struct{ prefix, marker, flags string }
	buckets := map[signature][]dat.DiscSetMember{}
	members := map[string]keyPart{}
	for _, p := range parts {
		sig := signature{prefix: p.prefix, marker: p.marker}
		stripped := false
		for _, raw := range p.labels {
			tag := raw[1 : len(raw)-1]
			if p.isSubtitle(tag, names) && !stripped && (p.member.Role == "" || p.member.Subtitle == tag) {
				stripped = true
				p.member.Subtitle = tag
			} else {
				sig.flags += " " + raw
			}
		}
		members[p.member.Key] = p
		buckets[sig] = append(buckets[sig], p.slot)
	}
	for sig, bucket := range buckets {
		slots, reason := dat.ProposeDiscSlots(bucket)
		if reason != "" {
			for _, slot := range bucket {
				remaining = append(remaining, slot.Release)
			}
			continue
		}
		g := Group{Kind: "exact", Name: strings.TrimSpace(sig.prefix) + sig.flags}
		for _, slot := range slots {
			p := members[slot.Release]
			if p.suffix != members[slots[0].Release].suffix {
				g.Kind = "roles"
			}
			p.member.Position = slot.Slot
			g.Members = append(g.Members, p.member)
		}
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b Group) int { return strings.Compare(a.Members[0].Key, b.Members[0].Key) })
	slices.Sort(remaining)
	return groups, remaining
}
