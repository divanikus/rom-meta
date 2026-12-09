package dat

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

type v2MediaMove struct{ Folder, From, To string }

type v2Owner struct {
	card    *cm.Card
	edition string
}
type v2Location struct {
	card   *cm.Card
	target cm.Target
}
type v2Rename map[v2Location]cm.Target

// refreshV2 owns the staged models passed by the caller. Any error or
// review conflict discards the whole in-memory result before publication.
func refreshV2(existing, incoming []*cm.Card, review ...v2EditionInput) ([]*cm.Card, []v2MediaMove, []string, error) {
	old, err := v2Assets(existing)
	if err != nil {
		return nil, nil, nil, err
	}
	fresh, err := v2Assets(incoming)
	if err != nil {
		return nil, nil, nil, err
	}
	matches, conflicts := old.match(fresh)
	if len(conflicts) > 0 {
		return nil, nil, conflicts, nil
	}
	if conflicts := checkAddonGrouping(fresh, matches); len(conflicts) > 0 {
		return nil, nil, conflicts, nil
	}
	cards := slices.Clone(existing)
	folders := map[string]*cm.Card{}
	for _, c := range existing {
		folders[strings.ToLower(c.Folder)] = c
	}
	owners := map[*cm.Card]map[*cm.Card]bool{}
	editions := map[v2Owner]map[v2Owner]bool{}
	oldSets, freshSets := v2DiscEditions(existing), v2DiscEditions(incoming)
	byFolder := map[string]*cm.Card{}
	for _, c := range incoming {
		byFolder[c.Folder] = c
	}
	explicit := map[v2Owner]bool{}
	for _, r := range review {
		explicit[v2Owner{byFolder[r.Game], r.Edition}] = true
	}
	// A repeated placement is an assertion about the existing graph. It
	// cannot silently move reviewed records or substitute another edition.
	// For a shared disc, one of its existing slots must satisfy the assertion.
	anchor := func(from v2Owner, asset *v2Asset, candidates ...v2Owner) {
		if len(candidates) == 0 {
			return
		}
		found := false
		for _, to := range candidates {
			if explicit[from] && !from.agrees(to) {
				continue
			}
			if editions[from] == nil {
				editions[from] = map[v2Owner]bool{}
			}
			editions[from][to] = true
			found = true
		}
		if !found {
			conflicts = append(conflicts, fmt.Sprintf("%s: requested placement %q / %q conflicts with existing ownership", asset.describe(), from.card.Folder, from.edition))
		}
	}
	// Record all placements before adding anything. An incoming authority
	// bundle may have been manually split across several cards or editions.
	for a, b := range matches {
		if owners[a.card] == nil {
			owners[a.card] = map[*cm.Card]bool{}
		}
		owners[a.card][b.card] = true
		if a.target.Release != "" {
			anchor(v2Owner{a.card, a.target.Edition}, b, v2Owner{b.card, b.target.Edition})
		} else if b.target.Release != "" {
			if len(freshSets[v2Location{a.card, a.target}]) != 0 {
				conflicts = append(conflicts, a.describe()+": reviewed standalone is referenced by a disc set")
			}
		} else {
			for _, from := range freshSets[v2Location{a.card, a.target}] {
				anchor(from, b, oldSets[v2Location{b.card, b.target}]...)
			}
		}
	}
	// An entirely new edition may have no matched releases yet.
	for from := range explicit {
		if len(owners[from.card]) == 0 || len(editions[from]) != 0 {
			continue
		}
		for dst := range owners[from.card] {
			to := v2Owner{dst, from.edition}
			if from.agrees(to) {
				editions[from] = map[v2Owner]bool{to: true}
				break
			}
		}
		if len(editions[from]) == 0 {
			conflicts = append(conflicts, fmt.Sprintf("requested placement %q / %q conflicts with existing game", from.card.Folder, from.edition))
		}
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return nil, nil, conflicts, nil
	}
	for _, c := range incoming {
		if len(owners[c]) > 0 {
			continue
		}
		key := strings.ToLower(c.Folder)
		if folders[key] != nil {
			conflicts = append(conflicts, fmt.Sprintf("%s: existing folder has no matching authority evidence", c.Folder))
			continue
		}
		cards = append(cards, c)
		folders[key] = c
	}
	changes := v2Rename{}
	var moves []v2MediaMove
	for _, a := range fresh.assets {
		b := matches[a]
		if b == nil {
			continue
		}
		pairs, ok := v2PairFiles(b, a)
		if !ok {
			conflicts = append(conflicts, b.describe()+": changed or ambiguous file inventory, review content and dependent variants")
			continue
		}
		if err := updateV2Record(b, a, pairs); err != nil {
			return nil, nil, nil, err
		}
		// Distinguish an owner-assigned key from one that tracked the DAT name.
		if !b.followsAuthority || b.key() == a.key() {
			continue
		}
		target := a.target
		target.Edition = b.target.Edition
		from := v2Location{b.card, b.target}
		if t, ok := b.card.Game.ResolveTarget(b.key()); !ok || t != b.target {
			conflicts = append(conflicts, b.describe()+": ambiguous media key during rename")
			continue
		}
		changes[from] = target
		moves = append(moves, v2MediaMove{b.card.Folder, b.key(), a.key()})
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return nil, nil, conflicts, nil
	}
	if err := changes.apply(existing); err != nil {
		return nil, nil, []string{err.Error()}, nil
	}
	for _, move := range moves {
		c := folders[strings.ToLower(move.Folder)]
		if _, ok := c.Game.ResolveTarget(move.To); !ok {
			return nil, nil, []string{fmt.Sprintf("%s: ambiguous media destination %q", c.Folder, move.To)}, nil
		}
	}
	// Unmatched source records inherit a uniquely anchored assignment. Never
	// choose an edition merely by map order or by its being the default.
	discs := map[v2Location]v2Location{}
	for _, a := range fresh.assets {
		var dst v2Location
		if b := matches[a]; b != nil {
			dst = v2Location{b.card, changes.lookup(b.card, b.target)}
		} else if len(owners[a.card]) == 0 {
			dst = v2Location{a.card, a.target}
		} else {
			o, ok := v2Placement(a.card, a.target.Edition, owners, editions)
			if !ok {
				conflicts = append(conflicts, a.describe()+": ambiguous placement for added record")
				continue
			}
			dst = v2Location{o.card, a.target}
			dst.target.Edition = o.edition
			if err := v2Insert(a, dst); err != nil {
				conflicts = append(conflicts, err.Error())
				continue
			}
		}
		if dst.target.Disc != "" {
			discs[v2Location{a.card, a.target}] = dst
		}
	}
	if len(conflicts) > 0 {
		return nil, nil, conflicts, nil
	}
	if err := v2MergeSets(existing, incoming, owners, editions, discs); err != nil {
		return nil, nil, []string{err.Error()}, nil
	}
	slices.SortFunc(cards, func(a, b *cm.Card) int { return strings.Compare(a.Folder, b.Folder) })
	if err := cm.Validate(cards); err != nil {
		return nil, nil, []string{err.Error()}, nil
	}
	return cards, moves, nil, nil
}

func (from v2Owner) agrees(to v2Owner) bool {
	return from.edition == to.edition && (from.card.Folder == to.card.Folder || slices.Contains(to.card.Game.LegacyKeys, from.card.Folder))
}

func v2Placement(c *cm.Card, ed string, owners map[*cm.Card]map[*cm.Card]bool, editions map[v2Owner]map[v2Owner]bool) (v2Owner, bool) {
	candidates := editions[v2Owner{c, ed}]
	if len(candidates) == 1 {
		for o := range candidates {
			return o, true
		}
	}
	if len(candidates) > 1 || len(owners[c]) != 1 {
		return v2Owner{}, false
	}
	for dst := range owners[c] {
		if ed != "" && dst.Game.Editions[ed] == nil && len(dst.Game.Editions) > 0 && ed == "base" {
			if len(dst.Game.Editions) > 1 {
				return v2Owner{}, false
			}
			for key := range dst.Game.Editions {
				ed = key
			}
		}
		return v2Owner{dst, ed}, true
	}
	return v2Owner{}, false
}

func v2Insert(a *v2Asset, dst v2Location) error {
	c, t := dst.card, dst.target
	if t.Disc != "" {
		if c.Game.Discs == nil {
			c.Game.Discs = map[string]*cm.Entry{}
		}
		if c.Game.Discs[t.Disc] != nil {
			return fmt.Errorf("%s: disc key %q is occupied", c.Folder, t.Disc)
		}
		c.Game.Discs[t.Disc] = a.card.Game.Discs[a.target.Disc]
	} else {
		ed := v2EnsureEdition(c, t.Edition, a.card.Game.Editions[a.target.Edition])
		if ed.Releases[t.Release] != nil {
			return fmt.Errorf("%s: release key %q is occupied", c.Folder, t.Release)
		}
		ed.Releases[t.Release] = a.card.Game.Editions[a.target.Edition].Releases[a.target.Release]
	}
	for _, i := range a.rows {
		f := a.card.Fingerprints.Items[i]
		f.Edition, f.Release, f.Disc = t.Edition, t.Release, t.Disc
		c.Fingerprints.Items = append(c.Fingerprints.Items, f)
	}
	return nil
}

func v2EnsureEdition(c *cm.Card, key string, source *cm.Edition) *cm.Edition {
	if ed := c.Game.Editions[key]; ed != nil {
		return ed
	}
	ed := *source
	ed.Releases = map[string]*cm.Release{}
	if len(c.Game.Editions) == 0 {
		c.Game.DefaultEdition = key
	}
	c.Game.Editions[key] = &ed
	return &ed
}

func updateV2Record(old, fresh *v2Asset, pairs map[int]int) error {
	var before, after cm.Extras
	if d := old.target.Disc; d != "" {
		prev := old.card.Game.Discs[d]
		next := fresh.card.Game.Discs[fresh.target.Disc]
		before, after = prev.Authority, next.Authority
		if prev.Hold != "" && v2Field(prev.Extra, "inference", "rule") == discRuleV2 && v2Field(prev.Extra, "inference", "hold") == prev.Hold && next.Hold == "" {
			prev.Hold = ""
			delete(prev.Extra, "inference")
		}
	} else if d := fresh.target.Disc; d != "" {
		// Keep the reviewed release and its placement. Only the DAT
		// authority and paired files come from the inferred orphan.
		before = old.card.Game.Editions[old.target.Edition].Releases[old.target.Release].Authority
		after = fresh.card.Game.Discs[d].Authority
	} else {
		prev := old.card.Game.Editions[old.target.Edition].Releases[old.target.Release]
		next := fresh.card.Game.Editions[fresh.target.Edition].Releases[fresh.target.Release]
		before, after = prev.Authority, next.Authority
		if old.name != fresh.name {
			if tags, ok := prev.Extra["tags"]; ok && slices.Equal(catalogyaml.Strings(&tags), releaseTags(old.name)) {
				if updated, ok := next.Extra["tags"]; ok {
					prev.Extra["tags"] = updated
				} else {
					delete(prev.Extra, "tags")
				}
			}
			if prev.Title == baseTitle(old.name) {
				prev.Title = next.Title
			}
			if slices.Equal(prev.Regions, releaseRegions(old.name)) {
				prev.Regions = next.Regions
			}
			if slices.Equal(prev.Languages, releaseLanguages(old.name)) {
				prev.Languages = next.Languages
			}
		}
	}
	for _, k := range []string{"entry_id", "cloneof_id", "version", "serial"} {
		delete(before, k)
	}
	maps.Copy(before, after)
	if len(old.rows) == 0 {
		for _, i := range fresh.rows {
			f := fresh.card.Fingerprints.Items[i]
			f.Edition, f.Release, f.Disc = old.target.Edition, old.target.Release, old.target.Disc
			old.card.Fingerprints.Items = append(old.card.Fingerprints.Items, f)
		}
	}
	for i, j := range pairs {
		prev, next := old.file(i), fresh.file(j)
		for k, n := range next {
			existing := prev[k]
			var owned []string
			if k == "source" {
				owned = []string{"entry_id", "cloneof_id"}
			}
			if err := preserveUnownedFields(&n, &existing, owned...); err != nil {
				return err
			}
			prev[k] = n
		}
	}
	return nil
}

func (changes v2Rename) lookup(c *cm.Card, t cm.Target) cm.Target {
	if next, ok := changes[v2Location{c, t}]; ok {
		return next
	}
	return t
}

// Rebuild maps simultaneously. Sequentially renaming A to B before B to A
// would silently lose one release and repoint its dependents.
func (changes v2Rename) apply(cards []*cm.Card) error {
	if len(changes) == 0 {
		return nil
	}
	folders := map[string]*cm.Card{}
	destinations := map[*cm.Card]map[string]bool{}
	for from, to := range changes {
		if destinations[from.card] == nil {
			destinations[from.card] = map[string]bool{}
		}
		destinations[from.card][firstNonEmpty(to.Disc, to.Release)] = true
	}
	for _, c := range cards {
		folders[c.Folder] = c
		for _, old := range c.Game.LegacyKeys {
			folders[old] = c
		}
	}
	for _, c := range cards {
		release := func(e, k string) string { return changes.lookup(c, cm.Target{Edition: e, Release: k}).Release }
		disc := func(owner *cm.Card, k string) string { return changes.lookup(owner, cm.Target{Disc: k}).Disc }
		sources := func(providers map[string]cm.Source) {
			for _, src := range providers {
				for _, m := range src.Matches {
					for i, t := range m.Targets {
						m.Targets[i] = changes.lookup(c, t)
					}
				}
			}
		}
		// Migrated v1 cards can retain their own key as a legacy alias.
		// Drop that redundant alias during swaps to avoid ambiguous media.
		retire := func(old, next string, keys []string) []string {
			if old == next || !destinations[c][old] {
				return keys
			}
			return slices.DeleteFunc(keys, func(k string) bool { return k == old })
		}
		set := func(s *cm.DiscSet) {
			if s == nil {
				return
			}
			for i := range s.Discs {
				slot := &s.Discs[i]
				owner := c
				if slot.Card != "" {
					owner = folders[slot.Card]
				}
				slot.Disc = disc(owner, slot.Disc)
				for j, k := range slot.Alternatives {
					slot.Alternatives[j] = disc(owner, k)
				}
			}
		}
		sources(c.Game.Sources)
		for _, ed := range slices.Sorted(maps.Keys(c.Game.Editions)) {
			e := c.Game.Editions[ed]
			sources(e.Sources)
			e.DefaultRelease = release(ed, e.DefaultRelease)
			renamed := make(map[string]*cm.Release, len(e.Releases))
			for _, key := range slices.Sorted(maps.Keys(e.Releases)) {
				r := e.Releases[key]
				sources(r.Sources)
				set(r.DiscSet)
				newKey := release(ed, key)
				if renamed[newKey] != nil {
					return fmt.Errorf("%s: release destination %q is occupied", c.Folder, newKey)
				}
				r.LegacyKeys = retire(key, newKey, r.LegacyKeys)
				renamed[newKey] = r
			}
			e.Releases = renamed
		}
		for _, v := range c.Game.Variants {
			set(v.DiscSet)
			if b := v.BasedOn; b != nil {
				b.Release = release(b.Edition, b.Release)
				b.Disc = disc(c, b.Disc)
			}
		}
		if len(c.Game.Discs) > 0 {
			renamed := map[string]*cm.Entry{}
			for _, key := range slices.Sorted(maps.Keys(c.Game.Discs)) {
				newKey := disc(c, key)
				if renamed[newKey] != nil {
					return fmt.Errorf("%s: disc destination %q is occupied", c.Folder, newKey)
				}
				d := c.Game.Discs[key]
				d.LegacyKeys = retire(key, newKey, d.LegacyKeys)
				renamed[newKey] = d
			}
			c.Game.Discs = renamed
		}
		for i := range c.Fingerprints.Items {
			f := &c.Fingerprints.Items[i]
			f.Release = release(f.Edition, f.Release)
			f.Disc = disc(c, f.Disc)
		}
	}
	return nil
}

// Technical discs belong to a card. Only their reviewed slots identify the
// edition(s) to which a subsequently added release can be assigned.
func v2DiscEditions(cards []*cm.Card) map[v2Location][]v2Owner {
	index := map[v2Location][]v2Owner{}
	currentFolders := map[string]*cm.Card{}
	for _, c := range cards {
		currentFolders[c.Folder] = c
		for _, old := range c.Game.LegacyKeys {
			currentFolders[old] = c
		}
	}
	for _, c := range cards {
		for edition, ed := range c.Game.Editions {
			for _, r := range ed.Releases {
				if r.DiscSet == nil {
					continue
				}
				for _, slot := range r.DiscSet.Discs {
					owner := c
					if slot.Card != "" {
						owner = currentFolders[slot.Card]
					}
					for _, key := range append([]string{slot.Disc}, slot.Alternatives...) {
						if owner != nil && owner.Game.Discs[key] == nil {
							for real, record := range owner.Game.Discs {
								if slices.Contains(record.LegacyKeys, key) {
									key = real
									break
								}
							}
						}
						loc := v2Location{owner, cm.Target{Disc: key}}
						index[loc] = append(index[loc], v2Owner{c, edition})
					}
				}
			}
		}
	}
	return index
}

// A reviewed set may span multiple cards, share discs or use a different
// default and boot slot. Do not replace its membership with fresh inference.
func v2MergeSets(cards, incoming []*cm.Card, owners map[*cm.Card]map[*cm.Card]bool, editions map[v2Owner]map[v2Owner]bool, discs map[v2Location]v2Location) error {
	existingSlots := v2DiscEditions(cards)
	freshFolders := map[string]*cm.Card{}
	for _, c := range incoming {
		freshFolders[c.Folder] = c
	}
	for _, c := range incoming {
		for _, ed := range slices.Sorted(maps.Keys(c.Game.Editions)) {
			e := c.Game.Editions[ed]
			for _, key := range slices.Sorted(maps.Keys(e.Releases)) {
				r := e.Releases[key]
				if r.DiscSet == nil {
					continue
				}
				var dst *cm.Card
				seen := 0
				for i := range r.DiscSet.Discs {
					d := &r.DiscSet.Discs[i]
					src := c
					if d.Card != "" {
						src = freshFolders[d.Card]
					}
					lookup := func(name string) v2Location { return discs[v2Location{src, cm.Target{Disc: name}}] }
					found := lookup(d.Disc)
					if found.card == nil {
						return fmt.Errorf("%s: unknown disc %q", c.Folder, d.Disc)
					}
					if i == 0 {
						dst = found.card
					}
					if len(existingSlots[found]) > 0 {
						seen++
					}
					d.Disc, d.Card = found.target.Disc, ""
					if found.card != dst {
						d.Card = found.card.Folder
					}
					for j, name := range d.Alternatives {
						alt := lookup(name)
						if alt.card != found.card {
							return fmt.Errorf("%s: ambiguous owner for alternative %q", c.Folder, name)
						}
						d.Alternatives[j] = alt.target.Disc
					}
				}
				if len(owners[c]) == 0 || seen == len(r.DiscSet.Discs) {
					continue
				}
				if seen > 0 {
					return fmt.Errorf("%s: new set %q partially overlaps reviewed slots", c.Folder, key)
				}
				o, ok := v2Placement(c, ed, owners, editions)
				if !ok || o.card != dst {
					return fmt.Errorf("%s: ambiguous edition for new set %q", c.Folder, key)
				}
				target := v2EnsureEdition(dst, o.edition, e)
				if target.Releases[key] != nil {
					return fmt.Errorf("%s: occupied set destination %q", dst.Folder, key)
				}
				target.Releases[key] = r
			}
		}
	}
	return nil
}
