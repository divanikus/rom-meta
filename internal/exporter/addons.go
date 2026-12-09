package exporter

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Add-ons are indexed only as exclusions. They never enter playable
// name, payload, variant or set indexes, even when their target is absent.
type addonIndex struct {
	names   map[string][]addonCandidate
	sizes   map[int64][]addonProof
	headers map[string][]addonProof
}

type addonCandidate struct {
	id     AddonIdentity
	parent string
}

type addonProof struct {
	candidate addonCandidate
	file      nativeFile
}

func (n *nativeLookup) addSupplement(g *game, summary *nativeSummary) {
	if n.addons == nil {
		n.addons = &addonIndex{names: map[string][]addonCandidate{}, sizes: map[int64][]addonProof{}, headers: map[string][]addonProof{}}
	}
	a := n.addons
	add := func(id AddonIdentity, names []string, files []nativeFile) {
		id.Card = filepath.Base(g.path)
		c := addonCandidate{id, summary.AddonFor}
		byName := func(name string) {
			if strings.TrimSpace(name) == "" {
				return
			}
			if key := discSetMemberKey(completeNameKey(name)); key != "" {
				a.names[key] = append(a.names[key], c)
			}
		}
		for _, name := range names {
			byName(name)
		}
		for _, f := range files {
			byName(f.Name)
			if f.Hint {
				continue
			}
			p := f.Proof
			switch p.Kind {
			case "chd-combined-sha1":
				a.headers[p.SHA1] = append(a.headers[p.SHA1], addonProof{c, f})
			case "":
				if p.Size > 0 && (p.SHA1 != "" || p.SHA256 != "") {
					a.sizes[p.Size] = append(a.sizes[p.Size], addonProof{c, f})
					if p.CHD {
						n.containerSizes[p.Size] = true
					}
				}
			}
		}
	}
	for _, o := range summary.Owners {
		add(AddonIdentity{Edition: o.Edition, Release: o.Release, Variant: o.Variant}, o.Names, o.Files)
	}
	// Disc membership never implies a standalone release. Use the actual
	// physical key even when the matching name is a legacy alias.
	for k, names := range summary.Discs {
		if len(names) > 0 {
			add(AddonIdentity{Disc: names[0]}, append([]string{k}, names...), summary.DiscFiles[k])
		}
	}
	add(AddonIdentity{}, append([]string{g.name, filepath.Base(g.path)}, summary.Legacy...), nil)
}

// Filter before ordinary matching, including fallback by a shortened game
// title. A name can withhold an input, but cannot prove an add-on payload.
func holdAddon(index *catalogIndex, r *Record) bool {
	if index == nil || index.native == nil || index.native.addons == nil {
		return false
	}
	a := index.native.addons
	hits := map[addonCandidate]bool{}
	strong := false
	hit := func(c addonCandidate, exact bool) {
		if exact && !strong {
			clear(hits)
			strong = true
		}
		if exact == strong {
			hits[c] = true
		}
	}
	name := func(value string) {
		if value == "" || strong {
			return
		}
		for _, c := range a.names[discSetMemberKey(completeNameKey(value))] {
			hit(c, false)
		}
	}
	name(r.ROM)
	if r.Catalog != nil {
		for _, f := range r.Catalog.Files {
			name(f.Name)
		}
	}
	if r.Payload != nil {
		for _, p := range PayloadParts(*r.Payload) {
			name(p.Member)
			for _, f := range a.sizes[p.Size] {
				proof := f.file.Proof
				if proof.CHD == strings.EqualFold(filepath.Ext(r.ROM), ".chd") &&
					fingerprintMatches(fingerprint{sha1: proof.SHA1, sha256: proof.SHA256, md5: proof.MD5, crc: proof.CRC}, hashes{p.Size, p.SHA1, p.SHA256, p.MD5, p.CRC32}) {
					hit(f.candidate, true)
				}
			}
		}
	}
	if r.Disc != nil {
		for _, d := range r.Disc.Files {
			name(d.Name)
			if len(d.Header) != 248 {
				continue
			}
			for _, f := range a.headers[d.Header[168:208]] {
				if (discEvidence{name: d.Name, size: d.Size, header: d.Header}).match(nil, []nativeFile{f.file}) == 2 {
					hit(f.candidate, true)
				}
			}
		}
	}
	if len(hits) == 0 || !strong && uniqueDirectProof(index, r) {
		return false
	}
	r.Status = "unsupported"
	r.Reason = "Possible add-on by name. Inventory only, file identity unverified."
	if strong {
		r.Reason = "Input matches add-on evidence. Inventory only, no game launch."
	}
	first := true
	for c := range hits {
		if first {
			r.AddonFor = c.parent
			r.Addon = &AddonIdentity{Card: c.id.Card}
			first = false
		} else if r.Addon != nil && (c.id.Card != r.Addon.Card || c.parent != r.AddonFor) {
			r.Addon, r.AddonFor = nil, ""
		}
		if len(hits) == 1 {
			r.Addon = &c.id
			break
		}
		label := c.id.Card
		for _, key := range []string{c.id.Edition, c.id.Release, c.id.Variant, c.id.Disc} {
			if key != "" {
				label += " / " + key
			}
		}
		r.Candidates = append(r.Candidates, fmt.Sprintf("%s (add-on for %s)", label, c.parent))
	}
	sort.Strings(r.Candidates)
	return true
}

// A title or filename hint on a supplement must never mask a verified
// direct release. Actual shared payloads are always held above.
func uniqueDirectProof(index *catalogIndex, r *Record) bool {
	if p := r.Payload; p != nil && len(p.Components) == 0 {
		h := hashes{p.Size, p.SHA1, p.SHA256, p.MD5, p.CRC32}
		if len(directPayloadMatches(index, h, strings.ToLower(filepath.Ext(r.ROM)))) == 1 {
			return true
		}
	}
	if r.Disc == nil || r.Disc.Directory || len(r.Disc.Files) != 1 {
		return false
	}
	matches, err := directCHDMatches(index, r)
	return err == nil && len(matches) == 1
}
