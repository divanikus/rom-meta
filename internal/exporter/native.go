package exporter

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

// Native summaries contain recognition facts only. Never cache provider
// documents, paths from the host, or a flattened cross-edition namespace.
type nativeSummary struct {
	AddonFor  string
	Owners    []nativeOwner
	Discs     map[string][]string
	DiscFiles map[string][]nativeFile
	Legacy    []string
}
type nativeOwner struct {
	Edition, Release, Variant, Title string
	Names                            []string
	Files                            []nativeFile
	Slots                            []nativeSlot
}
type nativeFile struct {
	Name  string
	Hint  bool
	Proof lookupFingerprint
}
type nativeSlot struct {
	Number   int
	Role     string
	Optional bool
	Card     string
	Keys     []string
}
type nativeMatch struct {
	fp    fingerprint
	owner *nativeOwner
}
type nativeLookup struct {
	addons         *addonIndex
	names          map[string][]nativeMatch
	sets           []nativeMatch
	singleSets     []nativeMatch
	cards          map[string]*nativeSummary
	containerSizes map[int64]bool
}

func readNativeEntry(doc, fps *yaml.Node, path string, entry lookupEntry) (lookupEntry, error) {
	b, err := yaml.Marshal(doc)
	if err != nil {
		return entry, err
	}
	var raw []byte
	if fps != nil {
		raw, err = yaml.Marshal(fps)
		if err != nil {
			return entry, err
		}
	}
	c, err := cm.Decode(filepath.Base(path), b, raw)
	if err != nil {
		return entry, err
	}
	g := &c.Game
	entry.Title = g.Title
	n := &nativeSummary{DiscFiles: map[string][]nativeFile{}, Discs: map[string][]string{}, Legacy: g.LegacyKeys}
	entry.Native = n
	if g.AddonFor != nil {
		n.AddonFor = g.AddonFor.Card
	}
	files := map[cm.Target][]nativeFile{}
	for _, f := range c.Fingerprints.Items {
		node := f.Extra["file"]
		name := field(&node, "name")
		h := func(k string) string { return strings.ToLower(field(&node, k)) }
		t := cm.Target{Edition: f.Edition, Release: f.Release, Variant: f.Variant, Disc: f.Disc}
		files[t] = append(files[t], nativeFile{Name: name, Hint: f.FilenameHint(), Proof: lookupFingerprint{Kind: h("kind"), CHD: strings.EqualFold(filepath.Ext(name), ".chd"), Size: catalogyaml.Int64(catalogyaml.Value(&node, "size")), SHA1: h("sha1"), SHA256: h("sha256"), MD5: h("md5"), CRC: h("crc32")}})
	}
	for k, d := range g.Discs {
		if d.Hold != "" && n.AddonFor == "" {
			continue
		}
		aliases := append([]string{k, d.Authority["entry_name"].Value}, d.Aliases...)
		if n.AddonFor != "" {
			aliases = append(aliases, d.Title)
		}
		for _, f := range files[cm.Target{Disc: k}] {
			if !f.Hint {
				aliases = append(aliases, f.Name)
			}
		}
		for _, a := range append([]string{k}, d.LegacyKeys...) {
			n.Discs[a] = aliases
			n.DiscFiles[a] = files[cm.Target{Disc: k}]
		}
	}
	add := func(o nativeOwner, set *cm.DiscSet) {
		if set != nil {
			for _, d := range set.Discs {
				o.Slots = append(o.Slots, nativeSlot{
					Number: d.Number, Role: d.Role, Optional: d.Optional,
					Card: d.Card, Keys: append([]string{d.Disc}, d.Alternatives...),
				})
			}
		}
		n.Owners = append(n.Owners, o)
	}
	for _, ed := range slices.Sorted(maps.Keys(g.Editions)) {
		e := g.Editions[ed]
		for _, k := range slices.Sorted(maps.Keys(e.Releases)) {
			r := e.Releases[k]
			o := nativeOwner{Edition: ed, Release: k, Title: r.Title, Files: files[cm.Target{Edition: ed, Release: k}]}
			o.Names = append([]string{k, r.Authority["entry_name"].Value, r.Title, e.Title, g.Title}, r.Aliases...)
			aliases := g.Extra["aliases"]
			o.Names = append(o.Names, catalogyaml.Strings(&aliases)...)
			if n.AddonFor != "" {
				o.Names = append(o.Names, r.LegacyKeys...)
			}
			add(o, r.DiscSet)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(g.Variants)) {
		v := g.Variants[k]
		base, err := g.VariantBase(k)
		if err != nil {
			return entry, err
		}
		names := []string{k, v.Title}
		if n.AddonFor != "" {
			names = append(names, v.LegacyKeys...)
		}
		add(nativeOwner{Edition: base.Edition, Variant: k, Title: v.Title, Names: names, Files: files[cm.Target{Variant: k}]}, v.DiscSet)
	}
	return entry, nil
}

func (n *nativeSummary) add(index *catalogIndex, g *game) {
	if index.native == nil {
		index.native = &nativeLookup{names: map[string][]nativeMatch{}, cards: map[string]*nativeSummary{}, containerSizes: map[int64]bool{}}
	}
	db := index.native
	if n.AddonFor != "" {
		db.addSupplement(g, n)
		return
	}
	db.cards[g.path] = n
	for _, files := range n.DiscFiles {
		for _, f := range files {
			if f.Proof.CHD && f.Proof.Kind == "" && !f.Hint {
				db.containerSizes[f.Proof.Size] = true
			}
		}
	}
	for _, old := range n.Legacy {
		db.cards[filepath.Join(filepath.Dir(g.path), old)] = n
	}
	// Include the larger issue for a lone installer as well. A missing
	// main image must not fall through to a game-name launch.
	singles := map[string]bool{}
	for _, o := range n.Owners {
		if len(o.Slots) == 1 {
			for _, key := range o.Slots[0].Keys {
				singles[key] = true
			}
		}
	}
	for i := range n.Owners {
		o := &n.Owners[i]
		fp := fingerprint{game: g, edition: o.Edition, release: o.Release, variant: o.Variant}
		m := nativeMatch{fp, o}
		if len(o.Slots) > 0 {
			db.sets = append(db.sets, m)
			if slices.ContainsFunc(o.Slots, func(s nativeSlot) bool {
				return s.Optional || s.Card == "" && slices.ContainsFunc(s.Keys, func(k string) bool { return singles[k] })
			}) {
				db.singleSets = append(db.singleSets, m)
			}
			continue
		}
		seen := map[string]bool{}
		name := func(value string) {
			if strings.TrimSpace(value) == "" {
				return
			}
			k := completeNameKey(value)
			if k != "" && !seen[k] {
				db.names[k] = append(db.names[k], m)
				seen[k] = true
			}
		}
		for _, v := range o.Names {
			name(v)
		}
		for _, f := range o.Files {
			name(f.Name)
			p := f.Proof
			if f.Hint {
				continue
			}
			v := fp
			v.size, v.chd, v.kind, v.sha1, v.sha256, v.md5, v.crc = p.Size, p.CHD, p.Kind, p.SHA1, p.SHA256, p.MD5, p.CRC
			if p.Kind == "chd-combined-sha1" {
				if index.ByCHD == nil {
					index.ByCHD = map[string][]fingerprint{}
				}
				index.ByCHD[v.sha1] = append(index.ByCHD[v.sha1], v)
			} else if p.Kind == "" && p.Size > 0 && (p.SHA1 != "" || p.SHA256 != "") {
				index.BySize[p.Size] = append(index.BySize[p.Size], v)
			}
		}
	}
}

// Weak evidence is kept out of the v1 automatic name fallback, including
// catalog-only API requests. A mismatch cannot downgrade to a name binding.
func nativeSuggestions(root string, index *catalogIndex, r *Record) bool {
	if index == nil || index.native == nil {
		return false
	}
	found := map[string]NameSuggestion{}
	seen := false
	for _, name := range []string{r.ROM, r.Member} {
		if name == "" {
			continue
		}
		for _, m := range index.native.names[completeNameKey(name)] {
			seen = true
			o := m.owner
			possible := len(o.Files) == 0
			conflict := false
			for _, f := range o.Files {
				if !f.Hint && completeNameKey(f.Name) == completeNameKey(name) && (f.Proof.SHA1 != "" || f.Proof.SHA256 != "") {
					conflict = true
				}
				if f.Hint && (f.Proof.Size == 0 || r.Size == 0 || f.Proof.Size == r.Size) && completeNameKey(f.Name) == completeNameKey(name) {
					possible = true
				}
			}
			if !possible || conflict {
				continue
			}
			rel, err := filepath.Rel(root, m.fp.game.path)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			title := o.Title
			if title == "" {
				title = m.fp.game.name
			}
			found[m.fp.targetKey()] = NameSuggestion{Game: filepath.ToSlash(rel), Title: title, Edition: o.Edition, Release: o.Release, Variant: o.Variant}
		}
	}
	if !seen {
		return false
	}
	r.Status, r.Reason = "unmatched", "No compatible verified payload. Check the filename, file size and catalog fingerprints."
	for _, k := range slices.Sorted(maps.Keys(found)) {
		s := found[k]
		r.Suggestions = append(r.Suggestions, s)
		label := s.Title
		for _, part := range []string{s.Edition, s.Release, s.Variant} {
			if part != "" {
				label += " / " + part
			}
		}
		r.Candidates = append(r.Candidates, label)
	}
	if len(found) > 0 {
		r.Status, r.Reason = "ambiguous", "Filename candidates require manual review. No payload or patch base was verified."
	}
	return true
}

// Only an explicit metadata observation may use a complete native release
// key. File hints, title aliases, variants and disc sets remain separate.
func (index *catalogIndex) metadataCandidates(name string, arcade bool) []fingerprint {
	candidates := slices.Clone(index.nameCandidates(name))
	if index.native == nil {
		return candidates
	}
	for _, m := range index.native.names[completeNameKey(name)] {
		fp := m.fp
		if fp.variant != "" || !arcade && !strings.EqualFold(name, fp.release) {
			continue
		}
		candidates = append(candidates, fp)
	}
	return candidates
}

func releaseNode(fp fingerprint) *yaml.Node {
	root := fp.game.root
	if fp.game.native {
		root = catalogyaml.Value(catalogyaml.Value(root, "editions"), fp.edition)
	}
	return catalogyaml.Value(catalogyaml.Value(root, "releases"), fp.release)
}

func nativeGame(g *game, edition, release, variant string) (*game, error) {
	c, err := manualNative(g)
	if err != nil {
		return nil, err
	}
	return projectNativeGame(g, c, edition, release, variant)
}

func projectNativeGame(g *game, c *cm.Card, edition, release, variant string) (*game, error) {
	view, err := cm.DisplayProjection(c, edition, variant)
	if err != nil {
		return nil, err
	}
	clone := *g
	clone.root, clone.name, clone.edition, clone.native, clone.owners = view, field(view, "title"), edition, false, c.Game.MediaOwners(edition, variant)
	if clone.name == "" {
		return nil, fmt.Errorf("empty title on native card %q", c.Folder)
	}
	clone.deferDefault = c.HasDeferredDefault() && field(view, "default_release") == ""
	if variant == "" {
		if release == "" && !clone.deferDefault {
			release = catalogyaml.DefaultRelease(view)
		}
		clone.discOwners = c.Game.DiscMediaOwners(edition, release, "")
		return &clone, nil
	}
	base, err := c.Game.VariantBase(variant)
	if err != nil {
		return nil, err
	}
	clone.discOwners = variantDiscOwners(c, variant, base)
	if base.Disc != "" || c.Game.Variants[variant].DiscSet != nil {
		item := catalogyaml.Value(catalogyaml.Value(view, "variants"), variant)
		clone.discRegions = catalogyaml.Strings(catalogyaml.Value(item, "regions"))
	}
	if ed, key, ok := variantDisplayDefault(c, variant, base); ok {
		clone.displayDefault, err = projectNativeGame(g, c, ed, key, "")
		if err != nil {
			return nil, err
		}
		// Preserve regional ranking for shared and derivative art without
		// making the default release a member of the selected view.
		if c.Game.Variants[variant].DiscSet == nil {
			item := catalogyaml.Value(catalogyaml.Value(view, "variants"), variant)
			regions := catalogyaml.Value(item, "regions")
			if regions == nil {
				donor := catalogyaml.Value(catalogyaml.Value(clone.displayDefault.root, "releases"), key)
				regions = catalogyaml.Value(donor, "regions")
			}
			clone.discRegions = catalogyaml.Strings(regions)
		}
	}
	return &clone, nil
}

func variantDiscOwners(c *cm.Card, variant string, base cm.Target) map[string]string {
	if base.Release != "" && c.Game.Variants[variant].DiscSet == nil {
		return c.Game.DiscMediaOwners(base.Edition, base.Release, "")
	}
	return c.Game.DiscMediaOwners(base.Edition, "", variant)
}

// Migration records legacy keys on both owners. Preserve v1's display default
// only for unbased variants whose card still has one edition. Keep it out of
// the selected view and all identity / ancestry decisions.
func variantDisplayDefault(c *cm.Card, variant string, base cm.Target) (string, string, bool) {
	if base != (cm.Target{}) || len(c.Game.LegacyKeys) == 0 || len(c.Game.Variants[variant].LegacyKeys) == 0 || len(c.Game.Editions) != 1 {
		return "", "", false
	}
	return c.Default()
}
