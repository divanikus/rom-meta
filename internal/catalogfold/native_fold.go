package catalogfold

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

// Compare complete rows after normalizing only their owner. All fields,
// including source evidence and the order of tracks, must agree.
func discRows(c *cm.Card, key, edition string) []byte {
	var rows []cm.Fingerprint
	for _, f := range c.Fingerprints.Items {
		if edition != "" && f.Edition == edition && f.Release == key {
			f.Edition, f.Release, f.Disc = "", "", key
		} else if edition != "" || f.Disc != key {
			continue
		}
		file := f.Extra["file"]
		// Native decoding already checked hash syntax.
		hash := catalogyaml.Scalar(catalogyaml.Value(&file, "sha1")) + catalogyaml.Scalar(catalogyaml.Value(&file, "sha256"))
		if strings.Trim(hash, "0") == "" || catalogyaml.Int64(catalogyaml.Value(&file, "size")) <= 0 {
			return nil
		}
		rows = append(rows, f)
	}
	if len(rows) == 0 {
		return nil
	}
	raw, err := yaml.Marshal(rows)
	if err != nil {
		return nil
	}
	return raw
}

// Only share a direct release when the other card already declares
// the same physical key in a set. Keep all logical release metadata.
func shareDirectDisc(direct, boxed *cm.Card) {
	for ed, e := range direct.Game.Editions {
		for key, r := range e.Releases {
			if r.DiscSet != nil || r.MAME != nil || r.ScummVM != nil || r.Other != nil || direct.Game.Discs[key] != nil || boxed.Game.Discs[key] == nil || len(boxed.LocalDiscOwners(key)) == 0 {
				continue
			}
			rows := discRows(direct, key, ed)
			if rows == nil || !bytes.Equal(rows, discRows(boxed, key, "")) {
				continue
			}
			r.DiscSet = &cm.DiscSet{Discs: []cm.Disc{{Number: 1, Disc: key}}}
			direct.Fingerprints.Items = slices.DeleteFunc(direct.Fingerprints.Items, func(f cm.Fingerprint) bool { return f.Edition == ed && f.Release == key })
		}
	}
}

func sameSharedDisc(a, b *cm.Card, key string) bool {
	single := func(c *cm.Card) bool {
		for _, ed := range c.Game.Editions {
			for _, r := range ed.Releases {
				if s := r.DiscSet; s != nil && len(s.Discs) == 1 && s.Discs[0].Disc == key {
					return true
				}
			}
		}
		return false
	}
	if !single(a) && !single(b) {
		return false
	}
	x, err := yaml.Marshal(a.Game.Discs[key])
	if err != nil {
		return false
	}
	y, err := yaml.Marshal(b.Game.Discs[key])
	if err != nil || !bytes.Equal(x, y) {
		return false
	}
	left := discRows(a, key, "")
	return left != nil && bytes.Equal(left, discRows(b, key, ""))
}

func nativeGroup(games []catalogGame) (bool, error) {
	native := games[0].Native
	for _, g := range games {
		if native != g.Native {
			return false, fmt.Errorf("cannot fold mixed catalog schemas")
		}
	}
	return native, nil
}

// mergeNative operates on native cards, never on a flattened export view.
// The old folder remains a valid companion alias. Slots whose card becomes
// the surviving owner must use local disc keys after the merge.
func mergeNative(games []catalogGame, group Group) ([]byte, []byte, error) {
	// A fold can retire more than one folder. Do not silently use the
	// survivor's legacy aliases as exact add-on targets.
	dir := filepath.Dir(games[0].Path)
	refs := group.discRefs
	if refs == nil || refs.path != dir {
		refs = &discReferences{path: dir}
	}
	if err := refs.load(); err != nil {
		return nil, nil, err
	}
	for _, removed := range games[1:] {
		if owners := refs.addons[removed.Folder]; len(owners) > 0 {
			return nil, nil, &discReferenceHold{fmt.Sprintf("addon_for on %q references removed game %q, review the target before folding", owners[0], removed.Folder)}
		}
	}
	var out *cm.Card
	implicitDefaults := map[*cm.Edition]string{}
	var aliases, alternate, ignored []string
	var key string
	var conflicts []string
	for _, member := range games {
		game, err := catalogfs.ReadFile(filepath.Join(member.Path, "game.yaml"))
		if err != nil {
			return nil, nil, err
		}
		fp, err := catalogfs.ReadFile(filepath.Join(member.Path, "fingerprints.yaml"))
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
		c, err := cm.Decode(member.Folder, game, fp)
		if err != nil {
			return nil, nil, err
		}
		if c.Game.AddonFor != nil {
			return nil, nil, &discReferenceHold{fmt.Sprintf("add-on %q requires explicit addon_for review before folding", c.Folder)}
		}
		if c.Version != 2 || member.HasRomsetBindings {
			return nil, nil, fmt.Errorf("ordinary native fold requires schema 2 cards without snapshot bindings")
		}
		if member.ContentKey != "" {
			key = member.ContentKey
		}
		for _, alias := range member.Aliases {
			aliases = appendUniqueString(aliases, alias)
		}
		for _, title := range member.AlternateTitles {
			alternate = appendUniqueString(alternate, title)
		}
		ignored = appendEvidenceTokens(ignored, member.IgnoredEvidence...)
		for _, field := range []string{"aliases", "alternate_titles"} {
			if n, ok := c.Game.Extra[field]; ok {
				if n.Kind != yaml.SequenceNode {
					return nil, nil, fmt.Errorf("%s must be a sequence", field)
				}
				for _, v := range n.Content {
					if v.Tag != "!!str" {
						return nil, nil, fmt.Errorf("invalid %s entry", field)
					}
				}
			}
			delete(c.Game.Extra, field)
		}
		if n, ok := c.Game.Extra["fold"]; ok {
			if n.Kind != yaml.MappingNode {
				return nil, nil, fmt.Errorf("invalid fold decisions")
			}
			catalogedit.Delete(&n, "content_key")
			catalogedit.Delete(&n, "ignore_evidence")
			c.Game.Extra["fold"] = n
		}
		for field := range group.Edits {
			delete(c.Game.Extra, field)
		}
		// A card-wide match belongs only to its original material. Preserve
		// explicit narrower targets and record newly needed scopes before union.
		for _, src := range c.Game.Sources {
			for i := range src.Matches {
				m := &src.Matches[i]
				if len(m.Targets) > 0 {
					continue
				}
				for _, ed := range slices.Sorted(maps.Keys(c.Game.Editions)) {
					for _, name := range slices.Sorted(maps.Keys(c.Game.Editions[ed].Releases)) {
						m.Targets = append(m.Targets, cm.Target{Edition: ed, Release: name})
					}
				}
				for _, k := range slices.Sorted(maps.Keys(c.Game.Variants)) {
					m.Targets = append(m.Targets, cm.Target{Variant: k})
				}
				for _, k := range slices.Sorted(maps.Keys(c.Game.Discs)) {
					m.Targets = append(m.Targets, cm.Target{Disc: k})
				}
				if len(m.Targets) == 0 {
					return nil, nil, fmt.Errorf("cannot scope provider evidence for empty card %q", c.Folder)
				}
			}
		}
		if out == nil {
			out = c
			if out.Game.Extra == nil {
				out.Game.Extra = cm.Extras{}
			}
			if out.Game.DefaultEdition == "" && len(out.Game.Editions) == 1 {
				for k := range out.Game.Editions {
					out.Game.DefaultEdition = k
				}
			}
			continue
		}
		if member.Title != out.Game.Title {
			aliases = appendUniqueString(aliases, member.Title)
		}
		out.Game.LegacyKeys = appendUniqueString(out.Game.LegacyKeys, c.Folder)
		for _, k := range c.Game.LegacyKeys {
			out.Game.LegacyKeys = appendUniqueString(out.Game.LegacyKeys, k)
		}
		for k := range c.Game.Editions {
			if out.Game.Editions[k] != nil {
				scopeNativeEdition(&out.Game, k)
				scopeNativeEdition(&c.Game, k)
			}
		}
		mergeNativeExtras(&out.Game.Extra, c.Game.Extra, "", &conflicts)
		mergeNativeSources(&out.Game.Sources, c.Game.Sources, "sources", &conflicts)
		shareDirectDisc(out, c)
		shareDirectDisc(c, out)
		if out.Game.Discs == nil {
			out.Game.Discs = map[string]*cm.Entry{}
		}
		for k, d := range c.Game.Discs {
			if out.Game.Discs[k] != nil {
				if !sameSharedDisc(out, c, k) {
					return nil, nil, fmt.Errorf("duplicate disc key %q", k)
				}
				c.Fingerprints.Items = slices.DeleteFunc(c.Fingerprints.Items, func(f cm.Fingerprint) bool { return f.Disc == k })
				continue
			}
			out.Game.Discs[k] = d
		}
		if out.Game.Variants == nil {
			out.Game.Variants = map[string]*cm.Variant{}
		}
		for k, v := range c.Game.Variants {
			if out.Game.Variants[k] != nil {
				return nil, nil, fmt.Errorf("duplicate variant key %q", k)
			}
			out.Game.Variants[k] = v
		}
		for _, k := range slices.Sorted(maps.Keys(c.Game.Editions)) {
			ed := c.Game.Editions[k]
			prior := out.Game.Editions[k]
			if prior == nil {
				out.Game.Editions[k] = ed
				continue
			}
			if ed.Title != prior.Title {
				return nil, nil, fmt.Errorf("edition %q has conflicting titles", k)
			}
			if prior.DefaultRelease == "" && len(prior.Releases) == 1 {
				for n := range prior.Releases {
					implicitDefaults[prior] = n
				}
			}
			mergeNativeExtras(&prior.Extra, ed.Extra, "editions."+k, &conflicts)
			mergeNativeSources(&prior.Sources, ed.Sources, "editions."+k+".sources", &conflicts)
			for name, r := range ed.Releases {
				if prior.Releases[name] != nil {
					return nil, nil, fmt.Errorf("duplicate release %q in edition %q", name, k)
				}
				prior.Releases[name] = r
			}
		}
		mergeNativeExtras(&out.Fingerprints.Extra, c.Fingerprints.Extra, "fingerprints", &conflicts)
		if fp != nil {
			out.Fingerprints.SchemaVersion = 2
		}
		out.Fingerprints.Items = append(out.Fingerprints.Items, c.Fingerprints.Items...)
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return nil, nil, &fieldConflicts{Fields: conflicts}
	}
	// A deferred physical default from any member suppresses implicit selection.
	if !out.HasDeferredDefault() {
		for edition, release := range implicitDefaults {
			edition.DefaultRelease = release
		}
	}
	if len(aliases) > 0 {
		out.Game.Extra["aliases"] = *catalogyaml.StringSequence(aliases)
	}
	if len(alternate) > 0 {
		out.Game.Extra["alternate_titles"] = *catalogyaml.StringSequence(alternate)
	}
	if group.IdentityReview != nil {
		key = group.IdentityReview.ContentKey
	}
	if group.ownerReview != nil {
		key = group.ownerReview.Key
	}
	if key != "" || len(ignored) > 0 {
		fold, ok := out.Game.Extra["fold"]
		if !ok {
			fold = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
		if key != "" {
			if err := catalogyaml.Set(&fold, "content_key", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}); err != nil {
				return nil, nil, err
			}
		}
		if len(ignored) > 0 {
			if err := catalogyaml.Set(&fold, "ignore_evidence", catalogyaml.StringSequence(ignored)); err != nil {
				return nil, nil, err
			}
		}
		if group.ownerReview != nil {
			reviews, err := catalogyaml.EnsureMapping(&fold, "owner_reviews")
			if err != nil {
				return nil, nil, err
			}
			var node yaml.Node
			if err := node.Encode(group.ownerReview); err != nil {
				return nil, nil, err
			}
			if err := catalogyaml.Set(reviews, key, &node); err != nil {
				return nil, nil, err
			}
		}
		out.Game.Extra["fold"] = fold
	}
	local := func(s *cm.DiscSet) {
		if s == nil {
			return
		}
		resolve := func(k string) string {
			if out.Game.Discs[k] != nil {
				return k
			}
			for current, d := range out.Game.Discs {
				if slices.Contains(d.LegacyKeys, k) {
					return current
				}
			}
			return k
		}
		for i := range s.Discs {
			slot := &s.Discs[i]
			if slot.Card != "" && (slot.Card == out.Folder || slices.Contains(out.Game.LegacyKeys, slot.Card)) {
				slot.Card = ""
				slot.Disc = resolve(slot.Disc)
				for j, k := range slot.Alternatives {
					slot.Alternatives[j] = resolve(k)
				}
			}
		}
	}
	for _, e := range out.Game.Editions {
		for _, r := range e.Releases {
			local(r.DiscSet)
		}
	}
	for _, v := range out.Game.Variants {
		local(v.DiscSet)
	}
	// A previously unique media path cannot turn into an ambiguous reference.
	entries, err := nativeMediaKeys(games)
	if err != nil {
		return nil, nil, err
	}
	if len(entries) > 0 {
		owners := out.Game.MediaDirectories()
		for _, k := range entries {
			if !owners[k] {
				return nil, nil, fmt.Errorf("ambiguous media owner %q after merge", k)
			}
		}
	}
	data, files, err := cm.EncodeV2(out)
	if err == nil && len(group.Edits) > 0 {
		data, err = catalogedit.Apply(data, group.Edits)
		if err == nil {
			_, err = cm.Decode(out.Folder, data, files)
		}
	}
	return data, files, err
}

// An edition-level match must not spread to releases from a different
// card when both cards use the same local edition key.
func scopeNativeEdition(g *cm.Game, edition string) {
	ed := g.Editions[edition]
	keys := slices.Sorted(maps.Keys(ed.Releases))
	scope := func(sources map[string]cm.Source, nested bool) {
		for _, s := range sources {
			for i := range s.Matches {
				m := &s.Matches[i]
				t := cm.Target{Edition: edition}
				if !(nested && len(m.Targets) == 0) && !slices.Contains(m.Targets, t) {
					continue
				}
				targets := slices.DeleteFunc(m.Targets, func(candidate cm.Target) bool { return candidate.Edition == edition })
				for _, key := range keys {
					targets = append(targets, cm.Target{Edition: edition, Release: key})
				}
				m.Targets = targets
			}
		}
	}
	scope(g.Sources, false)
	scope(ed.Sources, true)
}

func nativeMediaKeys(games []catalogGame) ([]string, error) {
	var keys []string
	for _, game := range games {
		entries, err := catalogfs.ReadDir(filepath.Join(game.Path, "media"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() && !strings.EqualFold(e.Name(), "_fold") {
				keys = append(keys, e.Name())
			}
		}
	}
	return keys, nil
}

func mergeNativeExtras(dst *cm.Extras, src cm.Extras, path string, conflicts *[]string) {
	if *dst == nil {
		*dst = cm.Extras{}
	}
	for k, n := range src {
		name := k
		if path != "" {
			name = path + "." + k
		}
		old, ok := (*dst)[k]
		if !ok {
			(*dst)[k] = n
			continue
		}
		if equalNode(&old, &n) {
			continue
		}
		if old.Kind == yaml.MappingNode && n.Kind == yaml.MappingNode {
			if err := mergeExtra(&old, &n, name, conflicts); err == nil {
				(*dst)[k] = old
				continue
			}
		}
		*conflicts = append(*conflicts, name)
	}
}
func sourceCheckTime(n yaml.Node) (time.Time, bool) {
	if n.Kind != yaml.ScalarNode || (n.ShortTag() != "!!str" && n.ShortTag() != "!!timestamp") {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, n.Value)
	return t, err == nil
}

func mergeNativeSources(dst *map[string]cm.Source, src map[string]cm.Source, path string, conflicts *[]string) {
	if *dst == nil {
		*dst = map[string]cm.Source{}
	}
	for k, s := range src {
		existing := (*dst)[k]
		previous, previousOK := sourceCheckTime(existing.Extra["checked_at"])
		incoming, incomingOK := sourceCheckTime(s.Extra["checked_at"])
		if previousOK && incomingOK {
			if incoming.After(previous) {
				existing.Extra["checked_at"] = s.Extra["checked_at"]
			}
			s.Extra = maps.Clone(s.Extra)
			delete(s.Extra, "checked_at")
		}
		mergeNativeExtras(&existing.Extra, s.Extra, path+"."+k, conflicts)
		existing.Matches = append(existing.Matches, s.Matches...)
		(*dst)[k] = existing
	}
}
