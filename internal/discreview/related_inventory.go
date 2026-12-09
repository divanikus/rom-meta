package discreview

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
)

// correlateExtensions links a later printed position to an observed local
// group on another card. Keep unknown edition flags intact. A match is a
// navigation hint only and never creates a cross-card decision.
func correlateExtensions(rows []*Proposal) {
	type id struct {
		platform, marker, name string
		position               int
	}
	type target struct{ folder, name string }
	byNext := map[id][]target{}
	for _, r := range rows {
		for _, g := range r.Groups {
			if len(g.Members) < 2 {
				continue
			}
			last := g.Members[len(g.Members)-1]
			p := readKey(last.Key)
			if p.marker == "" || p.slot.Total != "" || last.Position < 1 {
				continue
			}
			k := id{r.Platform, p.marker, g.Name, last.Position + 1}
			byNext[k] = append(byNext[k], target{r.Folder, g.Name})
		}
	}
	for _, r := range rows {
		var parts []keyPart
		for _, k := range r.Remaining {
			parts = append(parts, readKey(k))
		}
		names := repeatedNames(parts)
		for _, p := range parts {
			if p.marker == "" || p.slot.Total != "" || p.member.Position < 2 {
				continue
			}
			name := strings.TrimSpace(p.prefix)
			stripped := false
			for _, raw := range p.labels {
				tag := raw[1 : len(raw)-1]
				if !stripped && p.isSubtitle(tag, names) && (p.member.Role == "" || p.member.Subtitle == tag) {
					stripped = true
					continue
				}
				name += " " + raw
			}
			matches := byNext[id{r.Platform, p.marker, name, p.member.Position}]
			if len(matches) == 1 && matches[0].folder != r.Folder {
				r.Extensions = append(r.Extensions, ExtensionHint{p.member.Key, matches[0].folder, matches[0].name})
			}
		}
	}
}

type ExtensionHint struct {
	Key    string `json:"key"`
	Folder string `json:"folder"`
	Group  string `json:"group"`
}

// InventoryHint points into an existing release. It is not a proposed
// membership, a claim of interchangeable pressings or an approval.
type InventoryHint struct {
	Kind           string `json:"kind"`
	CheckLanguages bool   `json:"check_languages,omitempty"`
	Fragment       string `json:"fragment,omitempty"`
	Platform       string `json:"platform"`
	Folder         string `json:"folder"`
	Edition        string `json:"edition,omitempty"`
	Release        string `json:"release,omitempty"`
	Key            string `json:"key,omitempty"`
}

type inventoryPeer struct {
	platform string
	numbered []InventoryHint
}

type inventoryOwner struct{ platform, folder string }

type inventoryIndex struct {
	// Retain folder names and direct numbered releases for later platforms.
	// Never keep a decoded platform, its fingerprints or provider evidence.
	folders map[string][]inventoryPeer
	local   map[inventoryOwner][]InventoryHint
}

func newInventoryIndex() *inventoryIndex {
	return &inventoryIndex{make(map[string][]inventoryPeer), make(map[inventoryOwner][]InventoryHint)}
}

// A pressing label can explain different images at the same position.
// Keep edition, build, language and all unfamiliar suffixes intact.
var inventoryPressing = regexp.MustCompile(`^(?:Alt(?: [0-9]+)?|[0-9]+M(?:B[0-9]+)?(?:, [0-9]+M(?:B[0-9]+)?)*|RE-[0-9]+)$`)
var inventoryEdition = regexp.MustCompile(`(?: - (?:Game of the Year Edition|Ultimate Edition|Legendary Edition|[0-9]+(?:st|nd|rd|th) Anniversary Edition|The Full Package)| DLC)$`)

func inventoryScope(p keyPart) string {
	if p.marker == "" {
		if p.member.Role == "" {
			return p.member.Key
		}
		// Only strip a terminal role. A later unknown tag may identify an issue.
		return strings.TrimSuffix(p.member.Key, " ("+p.member.Subtitle+")")
	}
	scope := strings.TrimSpace(p.prefix)
	for _, raw := range p.labels {
		tag := raw[1 : len(raw)-1]
		if p.member.Subtitle != tag && !inventoryPressing.MatchString(tag) {
			scope += " " + raw
		}
	}
	return scope
}

// Compare only actual, published targets with the handful of pending
// scopes on this platform. Never index a held disc as an available owner.
func (idx *inventoryIndex) add(platform string, cards []*cm.Card) {
	type request struct {
		owner inventoryOwner
		part  keyPart
		base  bool
		scope string
	}
	wanted := map[string][]request{}
	for _, c := range cards {
		if !c.HasDeferredDiscs() {
			continue
		}
		for k := range c.Game.Discs {
			if !c.DeferredFragment(k) {
				continue
			}
			p := readKey(k)
			if p.member.Position < 0 && p.member.Role == "" {
				continue
			}
			scope := inventoryScope(p)
			req := request{owner: inventoryOwner{platform, c.Folder}, part: p, scope: scope}
			lookup := withoutLanguages(scope)
			wanted[lookup] = append(wanted[lookup], req)
			// A named expansion or bundled edition can share a regional base.
			// Preserve the full edition in the hint's source and never merge it.
			title, tail, ok := strings.Cut(scope, " (")
			if stem := inventoryEdition.ReplaceAllString(title, ""); ok && stem != "" && stem != title {
				req.base = true
				req.scope = stem + " (" + tail
				lookup = withoutLanguages(req.scope)
				wanted[lookup] = append(wanted[lookup], req)
			}
		}
	}
	for _, c := range cards {
		peer := inventoryPeer{platform: platform}
		for edition, ed := range c.Game.Editions {
			for name, rel := range ed.Releases {
				ref := InventoryHint{Platform: platform, Folder: c.Folder, Edition: edition, Release: name}
				p := readKey(name)
				if rel.DiscSet == nil && p.member.Position >= 0 {
					ref.Key = name
					peer.numbered = append(peer.numbered, ref)
				}
				if len(wanted) == 0 {
					continue
				}
				// A standalone numbered volume is not itself a base game.
				if p.marker == "" && p.member.Role == "" && c.Game.AddonFor == nil {
					lookup := withoutLanguages(name)
					for _, q := range wanted[lookup] {
						// Only a missing list warrants investigation. Two different
						// explicit language lists must never match.
						if q.scope != name && lookup != name && lookup != q.scope {
							continue
						}
						h := ref
						h.CheckLanguages = q.scope != name
						h.Fragment = q.part.member.Key
						h.Kind = "possible_owner"
						if q.base {
							h.Kind = "possible_base_edition"
						}
						idx.local[q.owner] = append(idx.local[q.owner], h)
					}
				}
				match := func(part keyPart, position int) {
					if position < 0 || part.member.Position != position {
						return
					}
					scope := inventoryScope(part)
					for _, q := range wanted[withoutLanguages(scope)] {
						if q.scope != scope || q.base || q.part.marker != part.marker || q.part.slot.Total != part.slot.Total || q.part.member.Position < 0 {
							continue
						}
						h := ref
						h.Key = part.member.Key
						h.Fragment = q.part.member.Key
						switch {
						case q.part.member.Position == position:
							h.Kind = "same_position"
						case q.owner.folder != c.Folder:
							h.Kind = "other_position"
						default:
							continue
						}
						idx.local[q.owner] = append(idx.local[q.owner], h)
					}
				}
				if rel.DiscSet == nil {
					match(p, p.member.Position)
					continue
				}
				for _, slot := range rel.DiscSet.Discs {
					// Do not attribute an external image to this card.
					if slot.Card != "" {
						continue
					}
					match(readKey(slot.Disc), slot.Number)
					for _, alt := range slot.Alternatives {
						match(readKey(alt), slot.Number)
					}
				}
			}
		}
		// Existing queue-to-queue navigation is handled by relate.
		if !c.HasDeferredDiscs() {
			idx.folders[c.Folder] = append(idx.folders[c.Folder], peer)
		}
	}
}

func (idx *inventoryIndex) annotate(rows []*Proposal) {
	for _, r := range rows {
		hints := slices.Clone(idx.local[inventoryOwner{r.Platform, r.Folder}])
		for _, peer := range idx.folders[r.Folder] {
			if peer.platform == r.Platform {
				continue
			}
			h := InventoryHint{Kind: "same_folder", Platform: peer.platform, Folder: r.Folder}
			if len(r.Fragments) == 1 && len(peer.numbered) == 1 {
				f, other := r.Fragments[0], peer.numbered[0]
				if total := readKey(f.Key).slot.Total; (total == "" || total == "2") && complementary(f, DescribeKey(other.Key)) {
					h = other
					h.Kind = "possible_companion"
					h.Fragment = f.Key
				}
			}
			hints = append(hints, h)
		}
		slices.SortFunc(hints, func(a, b InventoryHint) int {
			return cmp.Or(
				cmp.Compare(a.Fragment, b.Fragment), cmp.Compare(a.Kind, b.Kind),
				cmp.Compare(a.Platform, b.Platform), cmp.Compare(a.Folder, b.Folder),
				cmp.Compare(a.Edition, b.Edition), cmp.Compare(a.Release, b.Release), cmp.Compare(a.Key, b.Key),
			)
		})
		r.Inventory = slices.Compact(hints)
	}
}
