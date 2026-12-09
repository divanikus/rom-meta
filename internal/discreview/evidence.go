package discreview

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/contentidentity"
)

// Finding.Group is the one-based group number in Check's input. Zero denotes
// a card-level finding or a key not in a proposed group. No finding grants
// permission to change the catalog.
type Finding struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Key      string `json:"key,omitempty"`
	Group    int    `json:"group,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type payloadClaim struct {
	owner               *cm.Entry
	size                int64
	width               int
	shared, conflicting bool
}

type payloadEvidence struct {
	sums       []*payloadClaim
	incomplete bool
}

// EvidenceIndex covers one validated platform, including cards outside the
// deferred queue. Disc identities use the resolved entries, never bare keys.
type EvidenceIndex struct {
	occupied     map[*cm.Entry][]string
	payload      map[*cm.Entry]*payloadEvidence
	missingBases map[string]string
}

// DeferredDefault returns the original physical key, never a playable fallback.
func DeferredDefault(c *cm.Card) string {
	if !c.HasDeferredDefault() {
		return ""
	}
	note := c.Game.Extra["migration_review"]
	return catalogyaml.Scalar(catalogyaml.Value(&note, "default_release"))
}

// Index only hashes relevant to deferred entries, then check every physical
// owner for collisions. A direct release or variant is a competing owner too.
func NewEvidenceIndex(cards []*cm.Card) *EvidenceIndex {
	idx := &EvidenceIndex{map[*cm.Entry][]string{}, map[*cm.Entry]*payloadEvidence{}, cm.UnresolvedAddons(cards)}
	folders := map[string]*cm.Card{}
	claims := map[string]*payloadClaim{}
	for _, c := range cards {
		folders[c.Folder] = c
		for _, name := range c.Game.LegacyKeys {
			folders[name] = c
		}
		if !c.HasDeferredDiscs() {
			continue
		}
		for _, f := range c.Fingerprints.Items {
			d := c.Game.Discs[f.Disc]
			if d == nil || d.Hold == "" {
				continue
			}
			file := f.Extra["file"]
			name := catalogyaml.Scalar(catalogyaml.Value(&file, "name"))
			ext := strings.ToLower(path.Ext(name))
			if ext == ".cue" {
				continue
			}
			ev := idx.payload[d]
			if ev == nil {
				ev = &payloadEvidence{}
				idx.payload[d] = ev
			}
			size := catalogyaml.Int64(catalogyaml.Value(&file, "size"))
			switch ext {
			case ".bin", ".img", ".iso", ".raw", ".chd":
			default:
				ev.incomplete = true
				continue
			}
			if size <= 0 || catalogyaml.Value(&file, "kind") != nil {
				ev.incomplete = true
				continue
			}
			before := len(ev.sums)
			for _, alg := range []string{"sha1", "sha256"} {
				sum := strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(&file, alg)))
				if !validEvidenceDigest(alg, sum) {
					continue
				}
				claim := claims[sum]
				if claim == nil {
					claim = &payloadClaim{owner: d, size: size, width: len(sum)}
					claims[sum] = claim
				}
				ev.sums = append(ev.sums, claim)
			}
			if len(ev.sums) == before {
				ev.incomplete = true
			}
		}
	}
	for _, c := range cards {
		for _, f := range c.Fingerprints.Items {
			file := f.Extra["file"]
			if catalogyaml.Value(&file, "kind") != nil {
				continue
			}
			for _, alg := range []string{"sha1", "sha256"} {
				sum := strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(&file, alg)))
				claim := claims[sum]
				if claim == nil {
					continue
				}
				if claim.owner != c.Game.Discs[f.Disc] {
					claim.shared = true
				}
				if n := catalogyaml.Int64(catalogyaml.Value(&file, "size")); n > 0 && n != claim.size {
					claim.conflicting = true
				}
			}
		}
		occupy := func(set *cm.DiscSet, label string) {
			if set == nil {
				return
			}
			for _, slot := range set.Discs {
				owner := c
				if slot.Card != "" {
					owner = folders[slot.Card]
				}
				if owner == nil {
					continue
				}
				for _, key := range append([]string{slot.Disc}, slot.Alternatives...) {
					d := owner.Game.Discs[key]
					if d == nil && owner != c {
						for _, alt := range owner.Game.Discs {
							if slices.Contains(alt.LegacyKeys, key) {
								d = alt
								break
							}
						}
					}
					if d != nil {
						idx.occupied[d] = append(idx.occupied[d], fmt.Sprintf("%s / %s / %d", c.Folder, label, slot.Number))
					}
				}
			}
		}
		for ed, e := range c.Game.Editions {
			for k, r := range e.Releases {
				occupy(r.DiscSet, ed+" / "+k)
			}
		}
		for k, v := range c.Game.Variants {
			occupy(v.DiscSet, "variant / "+k)
		}
	}
	return idx
}

func validEvidenceDigest(alg, sum string) bool {
	if alg == "sha1" && len(sum) != 40 || alg == "sha256" && len(sum) != 64 || strings.Trim(sum, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(sum)
	return err == nil
}

// Check compares the proposed inventory with its current owners, explicit
// dependencies, authority metadata and fingerprints. It never rewrites a link.
func (idx *EvidenceIndex) Check(c *cm.Card, keys []string, groups []Group) []Finding {
	var out []Finding
	member := map[string]int{}
	requested := map[string]bool{}
	for _, k := range keys {
		requested[k] = true
	}
	add := func(severity, code, k, detail string) {
		out = append(out, Finding{severity, code, k, member[k], detail})
	}
	lengths := map[int]bool{}
	for i, g := range groups {
		lengths[len(g.Members)] = true
		bad := len(g.Members) < 2 || len(g.Members) > 32
		for j, m := range g.Members {
			if member[m.Key] != 0 {
				out = append(out, Finding{"hold", "repeated_member", m.Key, i + 1, ""})
			}
			member[m.Key] = i + 1
			if !requested[m.Key] || (g.Members[0].Position != 0 && g.Members[0].Position != 1) || m.Position != g.Members[0].Position+j {
				bad = true
			}
		}
		if bad {
			out = append(out, Finding{"hold", "invalid_group", "", i + 1, ""})
		}
	}
	sources := func(ss map[string]cm.Source) {
		for provider, s := range ss {
			for _, m := range s.Matches {
				for _, t := range m.Targets {
					if requested[t.Disc] {
						add("info", "source_reference", t.Disc, provider)
					}
				}
			}
		}
	}
	sources(c.Game.Sources)
	for ed, e := range c.Game.Editions {
		sources(e.Sources)
		for key, r := range e.Releases {
			sources(r.Sources)
			if r.DiscSet != nil {
				n := len(r.DiscSet.Discs)
				lengths[n] = true
				add("info", "existing_set", "", fmt.Sprintf("%s / %s (%d)", ed, key, n))
			}
		}
	}
	for k, v := range c.Game.Variants {
		if b := v.BasedOn; b != nil && requested[b.Disc] {
			add("info", "variant_base", b.Disc, k)
		}
	}
	if ref := c.Game.AddonFor; ref != nil {
		if idx.missingBases[c.Folder] != "" {
			add("hold", "missing_addon_base", "", ref.Card)
		} else {
			add("info", "addon_dependency", "", ref.Card)
		}
	}
	if c.HasDeferredDefault() {
		k := DeferredDefault(c)
		d := c.Game.Discs[k]
		switch {
		case k == "" || d == nil:
			add("hold", "stale_default", k, "")
		case len(idx.occupied[d]) > 1:
			add("hold", "ambiguous_default", k, "")
			for _, ref := range idx.occupied[d] {
				add("info", "default_owner", k, ref)
			}
		case !requested[k]:
			add("hold", "stale_default", k, "")
		default:
			add("info", "deferred_default", k, "")
			name := strings.ToLower(k)
			for _, token := range []string{"install", "bonus disc", "movie disc", "trailer disc"} {
				if strings.Contains(name, token) {
					add("info", "risky_default", k, "")
					break
				}
			}
		}
	}
	algorithms := map[string]int{}
	metadata := map[string]discMetadata{}
	for _, k := range keys {
		d := c.Game.Discs[k]
		if d == nil {
			add("hold", "missing_disc", k, "")
			continue
		}
		if !c.DeferredFragment(k) {
			add("hold", "not_deferred", k, "")
		}
		for _, ref := range idx.occupied[d] {
			add("hold", "occupied_disc", k, ref)
		}
		if d.Authority["entry_name"].Value != k || d.Authority["source"].Value != "redump" {
			add("hold", "authority_mismatch", k, "")
		}
		m, valid := readDiscMetadata(d)
		if !valid {
			add("hold", "malformed_metadata", k, "")
		}
		if m.regions == "" {
			add("hold", "missing_region", k, "")
		}
		if _, p := contentidentity.Analyze(k, strings.Split(m.tags, "\x00")...); p.Development() || m.status != "" && m.status != "retail" {
			add("hold", "non_retail", k, "")
		}
		metadata[k] = m
		ev := idx.payload[d]
		if ev == nil || len(ev.sums) == 0 {
			add("hold", "missing_payload", k, "")
			continue
		}
		if ev.incomplete {
			add("hold", "incomplete_evidence", k, "")
		}
		for _, s := range ev.sums {
			switch {
			case s.conflicting:
				add("hold", "fingerprint_size_conflict", k, "")
			case s.shared:
				add("info", "shared_track", k, "")
			case s.width == 40:
				algorithms[k] |= 1
			case s.width == 64:
				algorithms[k] |= 2
			}
		}
		if algorithms[k] == 0 {
			add("hold", "shared_payload", k, "")
		}
	}
	for i, g := range groups {
		groupFinding := func(severity, code string) { out = append(out, Finding{severity, code, "", i + 1, ""}) }
		if len(lengths) > 1 {
			groupFinding("hold", "disc_count_mismatch")
		}
		common := 3
		for _, m := range g.Members {
			common &= algorithms[m.Key]
			first, other := metadata[g.Members[0].Key], metadata[m.Key]
			if first != other {
				groupFinding("hold", "group_metadata_mismatch")
			}
			a, b := c.Game.Discs[g.Members[0].Key], c.Game.Discs[m.Key]
			if a != nil && b != nil && a.Authority["serial"].Value != b.Authority["serial"].Value {
				groupFinding("info", "serial_difference")
			}
		}
		if common == 0 {
			groupFinding("hold", "incomparable_payloads")
		}
	}
	slices.SortFunc(out, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Key, b.Key), cmp.Compare(a.Severity, b.Severity), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Detail, b.Detail))
	})
	return slices.Compact(out)
}

type discMetadata struct{ regions, languages, tags, status, revision, version string }

func readDiscMetadata(d *cm.Entry) (discMetadata, bool) {
	valid := true
	list := func(k string) string {
		n, ok := d.Extra[k]
		if !ok {
			return ""
		}
		nodes := []*yaml.Node{&n}
		if n.Kind == yaml.SequenceNode {
			nodes = n.Content
		}
		var values []string
		for _, v := range nodes {
			if v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" || strings.TrimSpace(v.Value) == "" || strings.ContainsRune(v.Value, 0) {
				valid = false
			}
			values = append(values, v.Value)
		}
		return strings.Join(values, "\x00")
	}
	for _, n := range []yaml.Node{d.Extra["status"], d.Extra["revision"], d.Authority["version"], d.Authority["serial"]} {
		if n.Kind != 0 && (n.Kind != yaml.ScalarNode || n.ShortTag() == "!!null") {
			valid = false
		}
	}
	m := discMetadata{list("regions"), list("languages"), list("tags"), d.Extra["status"].Value, d.Extra["revision"].Value, d.Authority["version"].Value}
	return m, valid
}
