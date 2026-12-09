package catalogmodel

import (
	"bytes"
	"slices"
	"testing"
)

func TestReviewedAddonPreservesVolumeOwners(t *testing.T) {
	const one, two, three = "Voices (Disc 1)", "Voices (Disc 2)", "Voices (Disc 3)"
	const game = `title: Voices
default_release: Voices (Disc 2)
releases:
  Voices (Disc 1): {regions: Japan, custom: owner}
  Voices (Disc 2): {aliases: [Second], authority: {source: redump, entry_id: '003'}}
  Voices (Disc 3): {}
variants:
  fan: {kind: translation, based_on: Voices (Disc 2)}
sources:
  local:
    matches:
      - releases: [{release: Voices (Disc 1), note: first}, Voices (Disc 2)]
      - title: Shared
`
	const fp = `items:
  - {release: Voices (Disc 1), file: {name: one.bin}}
  - {release: Voices (Disc 2), file: {name: two.bin}}
  - {release: Voices (Disc 3), file: {name: three.bin}}
  - {variant: fan, file: {name: fan.bin, size: 12, sha1: '1234567890123456789012345678901234567890'}}
`
	c := legacyCard(t, game, fp)
	holds := slices.Clone(c.Holds)
	next, err := c.WithReviewedAddon("Orbit", []string{three, one, two})
	if err != nil {
		t.Fatal(err)
	}
	if next.Version != 1 || len(next.Holds) != 0 || len(next.Game.Discs) != 0 {
		t.Fatal(next.Version, next.Holds, next.Game.Discs)
	}
	native, err := PreviewV2(next, []EditionPlacement{{From: c.Folder, Game: c.Folder, Edition: "later", Releases: []string{two, three}}})
	if err != nil {
		t.Fatal(err)
	}
	g := native.Game
	if native.Version != 2 || g.SchemaVersion != 3 || g.AddonFor == nil || g.AddonFor.Card != "Orbit" || native.Fingerprints.SchemaVersion != 2 {
		t.Fatal(g, native.Fingerprints)
	}
	if ed, key, ok := native.Default(); !ok || ed != "later" || key != two {
		t.Fatal(ed, key, ok)
	}
	first, second := g.Editions["base"].Releases[one], g.Editions["later"].Releases[two]
	if first.Extra["custom"].Value != "owner" || !slices.Equal(first.Regions, []string{"Japan"}) || !slices.Equal(second.Aliases, []string{"Second"}) || second.Authority["entry_id"].Value != "003" {
		t.Fatal(first, second)
	}
	m := g.Sources["local"].Matches
	if len(m) != 3 || m[0].Targets[0] != (Target{Edition: "base", Release: one}) || m[0].TargetEvidence["note"].Value != "first" || m[1].Targets[0] != (Target{Edition: "later", Release: two}) || len(m[2].Targets) != 0 {
		t.Fatal(m)
	}
	items := native.Fingerprints.Items
	if b := g.Variants["fan"].BasedOn; b.Edition != "later" || b.Release != two || b.Disc != "" || len(items) != 4 || items[3].Variant != "fan" {
		t.Fatal(b, items)
	}
	for i, key := range []string{one, two, three} {
		f := items[i]
		r := g.Editions[f.Edition].Releases[key]
		if f.Release != key || f.Disc != "" || r == nil || r.DiscSet != nil || !slices.Equal(r.LegacyKeys, []string{key}) {
			t.Fatal(f, r)
		}
	}
	delete(next.Game.Editions["base"].Releases[one].Extra, "custom")
	a, b := c.OriginalDocuments()
	if !bytes.Equal(a, []byte(game)) || !bytes.Equal(b, []byte(fp)) || !slices.Equal(c.Holds, holds) || c.Game.AddonFor != nil || c.Game.SchemaVersion != 2 || c.Game.Discs[one].Extra["custom"].Value != "owner" || c.Fingerprints.Items[1].Disc != two || c.Game.Variants["fan"].BasedOn.Disc != two || c.Game.Sources["local"].Matches[0].Targets[0].Disc != one {
		t.Fatal("review changed the original v1 projection")
	}
}

func TestReviewedAddonRejectsPartialOrConflictingReview(t *testing.T) {
	const first, second = "Voices (Disc 1)", "Voices (Disc 2)"
	const game = "title: Voices\nreleases:\n  Voices (Disc 1): {}\n  Voices (Disc 2): {}\n"
	const original = game + "default_release: Voices (Disc 1)\n"
	keys := []string{first, second}
	c := legacyCard(t, original, "")
	for _, parent := range []string{"", "Example", "eXaMpLe", "../Orbit", "Orbit ", ".hidden"} {
		if _, err := c.WithReviewedAddon(parent, keys); err == nil {
			t.Fatal("invalid parent", parent)
		}
	}
	for _, partial := range [][]string{nil, {first}, {first, first}, {first, "missing"}} {
		if _, err := c.WithReviewedAddon("Orbit", partial); err == nil {
			t.Fatal("invalid inventory", partial)
		}
	}
	for _, input := range []string{
		original + "sources: {local: {matches: [{release: unknown}]}}\n",
		game,
		game + "  ordinary: {}\ndefault_release: ordinary\n",
		game + "default_release: unknown\n",
	} {
		if _, err := legacyCard(t, input, "").WithReviewedAddon("Orbit", keys); err == nil {
			t.Fatal("accepted inconsistent card", input)
		}
	}
	c.Game.Extra["addon_for"] = c.Game.Extra["default_release"]
	if _, err := c.WithReviewedAddon("Orbit", keys); err == nil {
		t.Fatal("overwrote an extension field")
	}
	delete(c.Game.Extra, "addon_for")
	resolveLegacyCompanion(c, second)
	if _, err := c.WithReviewedAddon("Orbit", keys); err == nil {
		t.Fatal("claimed another set's companion")
	}
}
