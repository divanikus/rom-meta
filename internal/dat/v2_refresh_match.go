package dat

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

// All comparisons are confined to one platform. A name is never a fallback
// when a declared source identifier or complete content inventory disagrees.
type v2Asset struct {
	card             *cm.Card
	target           cm.Target
	source, name, id string
	rows             []int
	followsAuthority bool
}

func (a *v2Asset) key() string { return firstNonEmpty(a.target.Disc, a.target.Release) }
func (a *v2Asset) describe() string {
	return fmt.Sprintf("%s / %s (%s %s)", a.card.Folder, a.key(), a.source, a.id)
}
func (a *v2Asset) file(i int) cm.Extras { return a.card.Fingerprints.Items[i].Extra }

func v2Field(e cm.Extras, group, key string) string {
	n := e[group]
	return catalogyaml.Scalar(catalogyaml.Value(&n, key))
}

type v2Anchor struct{ source, field, value string }
type v2Index struct {
	assets  []*v2Asset
	by      map[v2Anchor][]*v2Asset
	sources map[string]bool
}

func v2Assets(cards []*cm.Card) (*v2Index, error) {
	idx := &v2Index{by: make(map[v2Anchor][]*v2Asset), sources: map[string]bool{}}
	for _, c := range cards {
		if c.Version != 2 {
			return nil, fmt.Errorf("refresh needs a native schema 2 platform, found schema %d on %q", c.Version, c.Folder)
		}
		files := map[cm.Target][]int{}
		unattributed := map[cm.Target][]int{}
		for i, f := range c.Fingerprints.Items {
			if f.Variant != "" {
				continue
			}
			t := cm.Target{Edition: f.Edition, Release: f.Release, Disc: f.Disc}
			switch v2Field(f.Extra, "source", "kind") {
			case "dat":
				files[t] = append(files[t], i)
			case "":
				unattributed[t] = append(unattributed[t], i)
			}
		}
		add := func(t, owner cm.Target, auth cm.Extras) {
			source := auth["source"].Value
			if source == "" {
				return
			}
			a := &v2Asset{card: c, target: t, source: source, id: auth["entry_id"].Value, name: auth["entry_name"].Value, rows: files[owner]}
			// An owner's extra filename hints are not DAT components.
			// Older cards may have no per-file provenance at all.
			if len(a.rows) == 0 {
				a.rows = unattributed[owner]
			}
			a.followsAuthority = a.name != "" && (a.key() == a.name || a.key() == safePathName(a.name))
			if a.name == "" {
				a.name = a.key()
			}
			idx.assets = append(idx.assets, a)
			idx.sources[source] = true
			for _, k := range a.anchors() {
				idx.by[k] = append(idx.by[k], a)
			}
		}
		for _, ed := range slices.Sorted(maps.Keys(c.Game.Editions)) {
			e := c.Game.Editions[ed]
			for _, key := range slices.Sorted(maps.Keys(e.Releases)) {
				r := e.Releases[key]
				t := cm.Target{Edition: ed, Release: key}
				if r.DiscSet == nil {
					add(t, t, r.Authority)
					continue
				}
				// Fold can leave authority on the standalone release while
				// its fingerprints live on a disc shared with another set.
				disc := c.Game.Discs[key]
				if !r.WrapsDisc(key) || disc == nil || disc.Hold != "" || disc.Authority["source"].Value != "" {
					continue
				}
				owner := cm.Target{Disc: key}
				if len(files[owner]) > 0 || len(unattributed[owner]) > 0 {
					add(t, owner, r.Authority)
				}
			}
		}
		for _, d := range slices.Sorted(maps.Keys(c.Game.Discs)) {
			t := cm.Target{Disc: d}
			add(t, t, c.Game.Discs[d].Authority)
		}
	}
	return idx, nil
}

// Include every component, its representation and multiplicity. A common
// component (or one missing hash) is insufficient to claim an entire set.
func (a *v2Asset) anchors() []v2Anchor {
	out := []v2Anchor{{a.source, "name", a.name}}
	if a.id != "" {
		out = append(out, v2Anchor{a.source, "id", a.id})
	}
	if len(a.rows) == 0 {
		return out
	}
	for _, alg := range []string{"sha1", "sha256"} {
		parts := make([]string, 0, len(a.rows))
		for _, i := range a.rows {
			row := a.file(i)
			hash := v2Field(row, "file", alg)
			n := row["file"]
			size := catalogyaml.Int64(catalogyaml.Value(&n, "size"))
			if hash == "" || size <= 0 {
				break
			}
			parts = append(parts, fmt.Sprintf("%q:%d:%s", v2Field(row, "file", "kind"), size, strings.ToLower(hash)))
		}
		if len(parts) == len(a.rows) {
			slices.Sort(parts)
			out = append(out, v2Anchor{a.source, alg, strings.Join(parts, "|")})
		}
	}
	return out
}

// A DAT name can be recycled, including pairwise swaps. Resolve the full
// snapshot before any key is changed. New ownership must be one-to-one.
func (old *v2Index) match(fresh *v2Index) (map[*v2Asset]*v2Asset, []string) {
	matches := map[*v2Asset]*v2Asset{}
	used := map[*v2Asset]bool{}
	var conflicts []string
	for _, a := range fresh.assets {
		var id, content *v2Asset
		var names []*v2Asset
		ambiguous := false
		for _, k := range a.anchors() {
			hits := old.by[k]
			switch k.field {
			case "name":
				names = hits
			case "id":
				if len(fresh.by[k]) > 1 || len(hits) > 1 {
					ambiguous = true
				} else if len(hits) == 1 {
					id = hits[0]
				}
			default:
				if len(hits) == 1 {
					if content != nil && content != hits[0] {
						ambiguous = true
					}
					content = hits[0]
				}
			}
		}
		if ambiguous || id != nil && content != nil && id != content {
			conflicts = append(conflicts, a.describe()+": duplicate ID or conflicting source and fingerprint ownership")
			continue
		}
		b := id
		if b == nil {
			b = content
		}
		if b == nil && len(names) > 0 {
			if len(names) != 1 || a.id != "" && names[0].id != "" && a.id != names[0].id {
				conflicts = append(conflicts, a.describe()+": ambiguous or reassigned authority name")
				continue
			}
			b = names[0]
		}
		if b == nil {
			for _, k := range a.anchors() {
				if k.field != "name" && k.field != "id" && len(old.by[k]) > 1 {
					conflicts = append(conflicts, a.describe()+": multiple owners of the complete fingerprint inventory")
					break
				}
			}
			continue
		}
		if b.card.Game.AddonFor != nil && (content != b || len(names) != 1 || names[0] != b || b.name != a.name) {
			conflicts = append(conflicts, a.describe()+": add-on needs matching authority name and unique full inventory")
			continue
		}
		changedKind := (a.target.Disc == "") != (b.target.Disc == "")
		if used[b] || changedKind && (content != b || len(names) != 1 || !b.reviewedOrphan(a) && !b.addonOrphan(a)) {
			conflicts = append(conflicts, a.describe()+": competing ownership or change between disc and standalone release")
			continue
		}
		used[b] = true
		matches[a] = b
	}
	for _, a := range old.assets {
		if fresh.sources[a.source] && !used[a] {
			conflicts = append(conflicts, a.describe()+": disappeared from source snapshot, retained for review")
		}
	}
	slices.Sort(conflicts)
	return matches, conflicts
}

// A reviewed volume remains a direct release when Redump still describes
// the same numbered orphan. The caller requires a unique whole-inventory
// hash match. A real set, a manual hold or a renamed entry needs review.
func (old *v2Asset) reviewedOrphan(fresh *v2Asset) bool {
	key := old.target.Release
	if key == "" || fresh.target.Disc != key || old.source != "redump" || fresh.source != "redump" {
		return false
	}
	prev := old.card.Game.Editions[old.target.Edition].Releases[key]
	next := fresh.card.Game.Discs[key]
	if !isReviewedStandalone(prev, key) || prev.Authority["entry_name"].Value != key || next.Authority["entry_name"].Value != key ||
		next.Hold == "" || v2Field(next.Extra, "inference", "rule") != discRuleV2 || v2Field(next.Extra, "inference", "hold") != next.Hold {
		return false
	}
	part, ok := parseV2Disc(key)
	if !ok || part.member.Token == "" || part.member.Total != "" {
		return false
	}
	for other := range fresh.card.Game.Discs {
		if other != key {
			if p, ok := parseV2Disc(other); ok && strings.EqualFold(p.title, part.title) {
				return false
			}
		}
	}
	return true
}

// A strong shared checksum can bridge a filename change. Reconcile all
// available constraints, even when another checksum already matched.
func v2FileMatch(before, after cm.Extras) bool {
	field := func(e cm.Extras, k string) string { return v2Field(e, "file", k) }
	if field(before, "kind") != field(after, "kind") {
		return false
	}
	strong, prior := false, false
	for _, key := range []string{"size", "sha1", "sha256", "md5", "crc32"} {
		x, y := field(before, key), field(after, key)
		if x != "" && y != "" && !strings.EqualFold(x, y) {
			return false
		}
		if key == "sha1" || key == "sha256" {
			prior = prior || x != ""
			strong = strong || x != "" && y != ""
		}
	}
	if strong {
		return field(before, "size") != "" && field(after, "size") != "" || field(before, "name") == field(after, "name")
	}
	return !prior && field(before, "name") != "" && field(before, "name") == field(after, "name")
}

// Keep per-file evidence attached to the right track even if the authority
// changes order. When previously missing, evidence may be supplied in full.
func v2PairFiles(before, after *v2Asset) (map[int]int, bool) {
	if len(before.rows) == 0 {
		return nil, before.name == after.name
	}
	if len(before.rows) != len(after.rows) {
		return nil, false
	}
	paired := map[int]int{}
	used := map[int]bool{}
	for _, i := range before.rows {
		best, n := -1, 0
		for _, j := range after.rows {
			if used[j] || !v2FileMatch(before.file(i), after.file(j)) {
				continue
			}
			best, n = j, n+1
			if v2Field(before.file(i), "file", "name") == v2Field(after.file(j), "file", "name") {
				n = 1
				break
			}
		}
		if n != 1 {
			return nil, false
		}
		used[best] = true
		paired[i] = best
	}
	return paired, true
}
