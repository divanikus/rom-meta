package dat

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/contentidentity"
)

// Match two exact numbered Redump names. Only one recognized caption on
// disc two may differ. Preserve the shared edition suffix byte for byte.
var companionName = regexp.MustCompile(`^(.+ \(Japan\)) \(Disc ([12])\)((?: \([^()]+\))*)$`)
var companionCaption = regexp.MustCompile(`^(?:Premium CD-ROM|Tokusei Premium Disc|Memory Bank Disc|Taisen Sen'you Disc|Photo Album|Official Catalog CD-ROM|CM Collection(?: [IVX]+)?|What's Next(?: [0-9]{4} [A-Za-z]{3})?|.+ Trial Version)$`)

func companionDraft(platform string, c *cm.Card, groups []DiscSetDecision, row discReview) (discReview, bool) {
	if platform != subtitlePS || len(groups) != 2 {
		return row, false
	}
	var slots [2]reviewSlot
	var prefix, edition, caption string
	for _, g := range groups {
		if g.Status != "held" || len(g.Members) != 1 {
			return row, false
		}
		m := g.Members[0]
		match := companionName.FindStringSubmatch(m.Release)
		if match == nil || m.Slot < 1 || m.Slot > 2 || slots[m.Slot-1].Disc != "" || match[2] != m.Token || len(migrationMarker.FindAllStringIndex(m.Release, 2)) != 1 {
			return row, false
		}
		suffix := match[3]
		if m.Slot == 2 {
			tags := trailingQualifiers(suffix)
			if len(tags) == 0 || !companionCaption.MatchString(tags[0]) {
				return row, false
			}
			caption = tags[0]
			rest, ok := strings.CutPrefix(suffix, " ("+caption+")")
			if !ok {
				return row, false
			}
			suffix = rest
		}
		if prefix != "" && (prefix != match[1] || suffix != edition) {
			return row, false
		}
		prefix, edition = match[1], suffix
		slots[m.Slot-1] = reviewSlot{Number: m.Slot, Disc: m.Release}
	}
	name := prefix + edition
	if _, profile := contentidentity.Analyze(name); profile.Kind != "retail" {
		return row, false
	}
	if !subtitleEvidence(platform, c, slots[:], uniqueDiscPayloads(c)) {
		return row, false
	}
	first := c.Game.Discs[slots[0].Disc]
	meta, err := migrationDiscMetadata(first)
	if err != nil || !slices.Equal(meta.Regions, []string{"Japan"}) || meta.Title == "" || meta.Title+" (Japan)" != prefix {
		return row, false
	}
	for _, r := range c.Game.Editions["base"].Releases {
		if r.DiscSet != nil {
			return row, false
		}
	}
	// A separate one-disc issue can occupy the plain title. Never redirect
	// its default or media. Use the same suffix as v1 set disambiguation.
	if old := c.Game.Editions["base"].Releases[name]; old != nil {
		serial := strings.TrimSpace(old.Authority["serial"].Value)
		if old.MAME != nil || old.ScummVM != nil || old.Other != nil || old.Authority["source"].Value != "redump" || old.Authority["entry_name"].Value != name || serial == "" {
			return row, false
		}
		if !separateCompanionSerial(serial, c, slots[:]) {
			return row, false
		}
		name += " (set 2)"
	}
	sets := []reviewSet{{Name: name, Expected: 2, Discs: slots[:]}}
	next, _, err := resolveReviewed(c, sets)
	if err != nil {
		return row, false
	}
	if _, err := cm.PreviewV2(next, nil); err != nil {
		return row, false
	}
	row.Sets = sets
	row.Reason = fmt.Sprintf("Possible companion disc %q. Verify both discs shipped together. Slots are required by default. Mark a slot optional only if the main content works without it. No boot disc selected.", caption)
	return row, true
}

// A single-disc release with the same title needs separate authority
// evidence. Ignore formatting and mastering suffixes on the serial.
func separateCompanionSerial(existing string, c *cm.Card, slots []reviewSlot) bool {
	serials := map[string]bool{}
	for _, token := range strings.Split(existing, ",") {
		m := playStationSerial.FindStringSubmatch(strings.TrimSpace(token))
		if m == nil {
			return false
		}
		serials[m[1]+m[2]] = true
	}
	for _, s := range slots {
		for _, token := range strings.Split(c.Game.Discs[s.Disc].Authority["serial"].Value, ",") {
			m := playStationSerial.FindStringSubmatch(strings.TrimSpace(token))
			if m == nil || serials[m[1]+m[2]] {
				return false
			}
		}
	}
	return true
}
