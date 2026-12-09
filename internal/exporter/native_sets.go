package exporter

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/dat"
)

// Use the importer's single ordering rule for lettered, Roman, zero-based
// and padded groups. Inference orders observations, it never creates owners.
func orderedMembers(names []string) []string {
	report := dat.InferV2DiscPaths(names)
	if len(report.Entries) != 1 || report.Entries[0].Status != "added" || len(report.Entries[0].Members) != len(names) {
		return nil
	}
	ordered := make([]string, 0, len(names))
	for _, member := range report.Entries[0].Members {
		ordered = append(ordered, member.Release)
	}
	return ordered
}

type discEvidence struct {
	name    string
	size    int64
	header  string
	payload *PayloadProof
}

// Compare only like representations. A CHD header is neither a container
// digest nor a Redump track. Hints alone cannot discharge a slot.
func (d discEvidence) match(names []string, files []nativeFile) int {
	key := discSetMemberKey(completeNameKey(d.name))
	named := false
	for _, a := range names {
		if key != "" && key == discSetMemberKey(completeNameKey(a)) {
			named = true
		}
	}
	// A disc can declare both combined header identity and full container
	// proofs. Compare all available representations regardless of row order.
	var headerSeen, headerMatch, payloadSeen, payloadMatch, wrongSize, hintOnly bool
	for _, f := range files {
		p := f.Proof
		sizeDiffers := p.Size > 0 && d.size != 0 && p.Size != d.size
		if f.Hint {
			if key != "" && completeNameKey(f.Name) == completeNameKey(d.name) {
				hintOnly = true
				wrongSize = wrongSize || sizeDiffers
			}
			continue
		}
		if p.Kind == "chd-combined-sha1" && d.header != "" {
			headerSeen = true
			h, err := hex.DecodeString(d.header)
			if err == nil && len(h) == 124 && p.SHA1 == d.header[168:208] && (p.Size == 0 || p.Size == int64(binary.BigEndian.Uint64(h[32:40]))) {
				headerMatch = true
			}
		} else if p.Kind == "" && (p.SHA1 != "" || p.SHA256 != "") && (f.Name == "" && !strings.EqualFold(filepath.Ext(d.name), ".chd") || strings.EqualFold(filepath.Ext(f.Name), filepath.Ext(d.name))) {
			wrongSize = wrongSize || sizeDiffers
			if a := d.payload; a != nil {
				payloadSeen = true
				if !sizeDiffers && p.Size == a.Size && fingerprintMatches(fingerprint{sha1: p.SHA1, sha256: p.SHA256, md5: p.MD5, crc: p.CRC}, hashes{a.Size, a.SHA1, a.SHA256, a.MD5, a.CRC32}) {
					payloadMatch = true
				}
			}
		}
	}
	if headerSeen && !headerMatch || payloadSeen && !payloadMatch {
		if named || headerMatch || payloadMatch {
			return -1
		}
		return 0
	}
	if payloadMatch {
		return 3
	}
	if headerMatch {
		return 2
	}
	if named {
		if wrongSize {
			return -1
		}
		return 1
	}
	if hintOnly {
		// A filename hint is enough to flag a possible extra for review.
		// It cannot fill a position or justify a filename-only launch.
		return -1
	}
	return 0
}

// DiscCoverage reports single-image and optional set membership. Unresolved means no unique
// assignment was possible. Present follows input order and
// Missing follows catalog order. Neither list changes the launch order.
type DiscCoverage struct {
	Unresolved bool           `json:"unresolved,omitempty"`
	Present    []DiscPosition `json:"present,omitempty"`
	Missing    []DiscPosition `json:"missing,omitempty"`
}

type DiscPosition struct {
	Number   int    `json:"number"`
	Role     string `json:"role,omitempty"`
	Optional bool   `json:"optional,omitempty"`
	Card     string `json:"card,omitempty"`
	Disc     string `json:"disc,omitempty"`
}

func (s nativeSlot) position(key string) DiscPosition {
	return DiscPosition{Number: s.Number, Role: s.Role, Optional: s.Optional, Card: s.Card, Disc: key}
}

type setFit struct {
	match           nativeMatch
	levels          []int
	weakest         int
	coverage        *DiscCoverage
	missingRequired bool
}

func (n *nativeLookup) fit(m nativeMatch, inputs []discEvidence) (setFit, bool, error) {
	fit := setFit{match: m, levels: make([]int, len(inputs)), weakest: 3}
	slots := make([]int, len(inputs))
	keys := make([]string, len(inputs))
	conflict := make([]bool, len(inputs))
	partial, hasOptional := false, false
	for i, slot := range m.owner.Slots {
		hasOptional = hasOptional || slot.Optional
		path := m.fp.game.path
		if slot.Card != "" {
			path = filepath.Join(filepath.Dir(path), slot.Card)
		}
		c := n.cards[path]
		if c == nil {
			return fit, false, fmt.Errorf("unknown companion %q", slot.Card)
		}
		for _, k := range slot.Keys {
			aliases, ok := c.Discs[k]
			if !ok {
				return fit, false, fmt.Errorf("absent or held disc %q", k)
			}
			for j, d := range inputs {
				level := d.match(aliases, c.DiscFiles[k])
				if level == 0 {
					continue
				}
				partial = true
				if level < 0 {
					conflict[j] = true
				} else if level > fit.levels[j] {
					fit.levels[j], slots[j], keys[j] = level, i, k
					if len(aliases) > 0 {
						keys[j] = aliases[0] // Current disc key, even for a legacy slot reference.
					}
				} else if level == fit.levels[j] {
					if slots[j] != i {
						slots[j] = -1
					} else {
						// Two equivalent pressings establish the position only.
						keys[j] = ""
					}
				}
			}
		}
	}
	used := make([]bool, len(m.owner.Slots))
	for j, slot := range slots {
		if fit.levels[j] == 0 || slot < 0 || used[slot] || hasOptional && conflict[j] && fit.levels[j] == 1 {
			fit.weakest = 0
			return fit, partial, nil
		}
		fit.weakest = min(fit.weakest, fit.levels[j])
		used[slot] = true
	}
	if hasOptional || len(inputs) == 1 {
		fit.coverage = &DiscCoverage{}
		for j, slot := range slots {
			fit.coverage.Present = append(fit.coverage.Present, m.owner.Slots[slot].position(keys[j]))
		}
	}
	for i, slot := range m.owner.Slots {
		if !used[i] {
			fit.missingRequired = fit.missingRequired || !slot.Optional
			if fit.coverage != nil {
				fit.coverage.Missing = append(fit.coverage.Missing, slot.position(""))
			}
		}
	}
	return fit, partial, nil
}

func bindNativeSet(root string, idx *catalogIndex, r *Record, names []string, p Profile, system string) (bool, error) {
	if len(names) > 32 {
		return false, nil
	}
	inputs := make([]discEvidence, len(names))
	for i, name := range names {
		inputs[i].name = name
		if r.Catalog != nil {
			f := r.Catalog.Files[i]
			inputs[i].name, inputs[i].size = f.Name, f.Size
		}
		if r.Disc != nil {
			f := r.Disc.Files[i]
			inputs[i].name, inputs[i].size, inputs[i].header = f.Name, f.Size, f.Header
		}
	}
	return selectNativeSet(root, idx, r, inputs, p, system, false, false)
}

// Compare singleton evidence before accepting a direct release. Never
// resolve a playlist member here until the whole playlist has been seen.
func selectNativeSingleton(root string, idx *catalogIndex, r *Record, input discEvidence, p Profile, system string, direct bool) (bool, error) {
	return selectNativeSet(root, idx, r, []discEvidence{input}, p, system, false, direct)
}

func selectNativeSet(root string, idx *catalogIndex, r *Record, inputs []discEvidence, p Profile, system string, playlist, direct bool) (bool, error) {
	if idx == nil || idx.native == nil || len(inputs) == 0 || len(inputs) > 32 {
		return false, nil
	}
	sets := idx.native.sets
	if len(inputs) == 1 {
		sets = idx.native.singleSets
	}
	var chosen setFit
	partial, tied, optionalHit, slotConflict := false, false, false, false
	for _, m := range sets {
		fit, hit, err := idx.native.fit(m, inputs)
		if err != nil {
			return false, err
		}
		partial = partial || hit
		optionalHit = optionalHit || hit && slices.ContainsFunc(m.owner.Slots, func(s nativeSlot) bool { return s.Optional })
		slotConflict = slotConflict || len(inputs) == 1 && fit.weakest == 0 && fit.levels[0] >= 2
		if fit.weakest == 0 || fit.missingRequired && fit.coverage == nil {
			continue
		}
		// A shared physical image alone selects its explicit one-slot
		// release. Only suppress a larger set on the same card and key.
		if len(inputs) == 1 && len(m.owner.Slots) > 1 && fit.weakest >= 2 {
			pos := fit.coverage.Present[0]
			if pos.Card == "" && pos.Disc != "" && slices.ContainsFunc(idx.native.cards[m.fp.game.path].Owners, func(o nativeOwner) bool {
				return len(o.Slots) == 1 && slices.Contains(o.Slots[0].Keys, pos.Disc)
			}) {
				continue
			}
		}
		if fit.weakest > chosen.weakest {
			chosen, tied = fit, false
		} else if fit.weakest == chosen.weakest {
			tied = true
		}
	}
	if !partial || direct && chosen.weakest < 2 && !slotConflict {
		return false, nil
	}
	fp := chosen.match.fp
	if chosen.weakest == 0 || tied || direct || slotConflict || fp.variant != "" && (!playlist || chosen.weakest < 2) || fp.variant == "" && translationInput(r) {
		if optionalHit || len(inputs) == 1 {
			r.DiscCoverage = &DiscCoverage{Unresolved: true}
		}
		r.Status, r.Reason = "ambiguous", "members do not identify one complete declared disc set"
		return true, nil
	}
	r.DiscCoverage = chosen.coverage
	if chosen.coverage != nil {
		for _, slot := range chosen.coverage.Missing {
			what := "required"
			if slot.Optional {
				what = "optional"
			}
			detail := fmt.Sprintf("Missing %s disc %d", what, slot.Number)
			if slot.Role != "" {
				detail += " (" + slot.Role + ")"
			}
			r.Warnings = append(r.Warnings, detail)
		}
	}
	if chosen.missingRequired {
		r.Status, r.Reason = "ambiguous", "required discs are missing from the declared disc set"
		return true, nil
	}
	if len(inputs) == 1 && chosen.weakest < 2 {
		r.Status, r.Reason = "ambiguous", "a single disc requires an exact payload fingerprint or CHD header match"
		return true, nil
	}
	if playlist && chosen.coverage != nil && chosen.coverage.Present[0].Optional {
		r.Status, r.Reason = "ambiguous", "playlist starts with an optional disc"
		return true, nil
	}
	if chosen.weakest >= 2 {
		r.Status, r.MatchedBy, r.Reason = "matched", "playlist-hash", "every supplied disc has an exact payload fingerprint"
		if chosen.weakest == 2 {
			r.MatchedBy, r.Reason = "playlist-chd-header", "declared disc identities include CHD header evidence, without raw track verification"
		}
		if !playlist && len(inputs) == 1 {
			r.MatchedBy = "disc-" + strings.TrimPrefix(r.MatchedBy, "playlist-")
		}
		if err := attachFingerprintRecord(root, fp, r, p, system); err != nil {
			return true, err
		}
	} else {
		if err := loadGameDocument(root, fp.game); err != nil {
			return true, err
		}
		g, err := nativeGame(fp.game, fp.edition, fp.release, "")
		if err != nil {
			return true, err
		}
		r.Status, r.MatchedBy, r.Reason = "matched", "game-name", "one declared disc set by member names; payloads unverified"
		r.TitleContext = releaseTitleContext(g.root, fp.release)
		if err = attachMetadataRecord(root, g, "", fp.release, r, p, system); err != nil {
			return true, err
		}
		if playlist {
			r.MatchedBy = "playlist-name"
		}
	}
	if playlist {
		header := "disc-chd-header"
		if fp.variant != "" {
			header = "variant-chd-header"
		}
		for i, level := range chosen.levels {
			r.Playlist[i].MatchedBy = []string{"", "game-name", header, "hash"}[level]
		}
	}
	return true, nil
}

func (r *ExportResolver) bindNativePlaylist(input ExportInput, rec *Record, profile Profile, parts []Record) (bool, error) {
	if r.index == nil || r.index.native == nil || len(r.index.native.sets) == 0 {
		return false, nil
	}
	direct := false
	inputs := make([]discEvidence, len(parts))
	for i, part := range parts {
		if part.MatchedBy == "hash" || part.MatchedBy == "variant-chd-header" || part.Status == "ambiguous" {
			if len(parts) != 1 {
				return false, nil
			}
			direct = true
		}
		inputs[i] = discEvidence{name: filepath.Base(part.ROM), size: part.Size, payload: part.Payload}
		if part.Disc != nil && len(part.Disc.Files) == 1 {
			inputs[i].header = part.Disc.Files[0].Header
		}
	}
	for i, part := range parts {
		m := PlaylistInput{ROM: part.ROM, Size: part.Size, SHA1: part.SHA1}
		if input.Parts[i].Kind == "disc" {
			m.Disc = part.Disc
			m.Size = discSize(part.Disc)
		}
		rec.Playlist = append(rec.Playlist, m)
	}
	handled, err := selectNativeSet(r.Root, r.index, rec, inputs, profile, r.System, true, direct)
	if !handled || rec.Status != "matched" {
		rec.Playlist = nil
	}
	return handled, err
}
