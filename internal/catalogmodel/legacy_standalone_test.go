package catalogmodel

import (
	"bytes"
	"slices"
	"testing"
)

func TestWithStandaloneDiscsPreservesReleaseAndLinks(t *testing.T) {
	const key = "Orbit (Disc 07) (Unit VII)"
	const game = `title: Orbit
default_release: Orbit (Disc 07) (Unit VII)
releases:
  Orbit (Disc 07) (Unit VII):
    title: Lesson
    regions: Europe
    languages: [en, fr]
    revision: A
    status: retail
    aliases: [Seven]
    authority: {source: redump, entry_id: '003'}
    custom: {note: keep}
  other: {}
variants:
  fan: {kind: translation, based_on: Orbit (Disc 07) (Unit VII)}
sources:
  example:
    matches:
      - releases: [{release: Orbit (Disc 07) (Unit VII), note: owner}, other]
      - title: Shared
`
	const fp = `items:
  - {release: Orbit (Disc 07) (Unit VII), file: {name: lesson.bin}}
  - {release: other, file: {name: other.bin}}
  - {variant: fan, file: {name: custom.bin, size: 12, sha1: '1234567890123456789012345678901234567890'}}
`
	c := legacyCard(t, game, fp)
	holds := slices.Clone(c.Holds)
	next, err := c.WithStandaloneDiscs([]string{key})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Holds) != 0 || len(next.Game.Discs) != 0 || next.Version != 1 {
		t.Fatal(next.Holds, next.Game.Discs)
	}
	if next.Game.Sources["example"].Matches[0].Targets[0] != (Target{Edition: "base", Release: key}) {
		t.Fatal("unqualified v1 projection")
	}
	native, err := PreviewV2(next, []EditionPlacement{{Game: c.Folder, From: c.Folder, Edition: "lessons", Releases: []string{key}}})
	if err != nil {
		t.Fatal(err)
	}
	ed, name, ok := native.Default()
	if !ok || ed != "lessons" || name != key {
		t.Fatal(ed, name, ok)
	}
	r := native.Game.Editions[ed].Releases[key]
	if r == nil || r.DiscSet != nil || r.Title != "Lesson" || r.Status != "retail" || r.Revision != "A" || !slices.Equal(r.Languages, []string{"en", "fr"}) || !slices.Equal(r.Regions, []string{"Europe"}) || !slices.Equal(r.Aliases, []string{"Seven"}) || !slices.Equal(r.LegacyKeys, []string{key}) || r.Extra["custom"].Content[1].Value != "keep" || r.Authority["entry_id"].Value != "003" {
		t.Fatal(r)
	}
	m := native.Game.Sources["example"].Matches
	if len(m) != 3 || m[0].Targets[0] != (Target{Edition: ed, Release: key}) || m[0].TargetEvidence["note"].Value != "owner" || m[1].Targets[0] != (Target{Edition: "base", Release: "other"}) || len(m[2].Targets) != 0 {
		t.Fatal(m)
	}
	items := native.Fingerprints.Items
	base := native.Game.Variants["fan"].BasedOn
	if items[0].Edition != ed || items[0].Release != key || items[0].Disc != "" || items[1].Release != "other" || items[2].Variant != "fan" || base.Edition != ed || base.Release != key || base.Disc != "" {
		t.Fatal(items, base)
	}
	if !c.LegacyDiscFragment(key) || !slices.Equal(c.Holds, holds) || c.Game.Editions["base"].Releases[key] != nil || c.Game.Sources["example"].Matches[0].Targets[0] != (Target{Disc: key}) || c.Game.Variants["fan"].BasedOn.Disc != key || c.Fingerprints.Items[0].Disc != key {
		t.Fatal("input links changed")
	}
	g, f := next.OriginalDocuments()
	if !bytes.Equal(g, []byte(game)) || !bytes.Equal(f, []byte(fp)) {
		t.Fatal("source documents changed")
	}
}

func TestWithStandaloneDiscsAndSets(t *testing.T) {
	const game = `title: Orbit
default_release: Orbit (Disc 1)
releases:
  Orbit (Disc 1): {}
  Orbit (Disc 2): {}
  guide: {authority: {entry_name: Orbit (CD III)}}
  companion: {tags: [Disk A]}
`
	c := legacyCard(t, game, "")
	next, err := c.WithStandaloneDiscs([]string{"guide", "companion"})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Holds) != 3 || !next.LegacyDiscFragment("Orbit (Disc 1)") || !next.LegacyDiscFragment("Orbit (Disc 2)") {
		t.Fatal(next.Holds)
	}
	if _, err := PreviewV2(next, nil); err == nil {
		t.Fatal("other fragments silently resolved")
	}
	original := &Release{DiscSet: &DiscSet{Discs: []Disc{{Number: 1, Disc: "Orbit (Disc 1)"}, {Number: 2, Disc: "Orbit (Disc 2)"}}}}
	complete, err := next.WithReviewedLegacyDiscSets(map[string]*Release{"Orbit": original})
	if err != nil {
		t.Fatal(err)
	}
	native, err := PreviewV2(complete, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ed, key, ok := native.Default(); !ok || ed != "base" || key != "Orbit" || len(native.Game.Discs) != 2 || len(native.Game.Editions[ed].Releases) != 3 {
		t.Fatal(ed, key, ok)
	}
}

func TestWithStandaloneDiscsRejectsStaleAndUnrelated(t *testing.T) {
	c := legacyCard(t, orphanGame, "")
	for _, keys := range [][]string{nil, {"missing"}, {"original"}, {"retail"}, {"Orbit (Disc 0)", "Orbit (Disc 0)"}, {"Orbit (Disc 1)", "earlier"}} {
		if _, err := c.WithStandaloneDiscs(keys); err == nil {
			t.Fatal(keys)
		}
	}
	const key = "Orbit (Disc 1)"
	for _, change := range []func(*Card){
		func(c *Card) { c.Holds = nil },
		func(c *Card) { c.Version = 2 },
		func(c *Card) { resolveLegacyCompanion(c, key) },
	} {
		c := legacyCard(t, "title: Orbit\nreleases: {Orbit (Disc 1): {}}\n", "")
		change(c)
		if _, err := c.WithStandaloneDiscs([]string{key}); err == nil {
			t.Fatal("stale or accepted disc selected")
		}
	}
	for _, raw := range []string{"Orbit (Bonus Disc): {}", "Orbit (Disc 1): {hold: owner}"} {
		c := legacyCard(t, "title: Orbit\nreleases: {"+raw+"}\n", "")
		if len(c.Game.Discs) != 1 {
			t.Fatal("expected a single held disc", raw)
		}
		for key := range c.Game.Discs {
			if _, err := c.WithStandaloneDiscs([]string{key}); err == nil {
				t.Fatal(raw)
			}
		}
	}
	stale := legacyCard(t, "title: Orbit\ndefault_release: Orbit (Disc 1)\nreleases: {Orbit (Disc 1): {}}\n", "")
	stale.Holds = stale.Holds[:1]
	if _, err := stale.WithStandaloneDiscs([]string{key}); err == nil {
		t.Fatal("missing default hold accepted")
	}
	for _, extra := range []string{"default_release: unknown\n", "sources: {provider: {matches: [{release: unknown}]}}\n", ""} {
		c := legacyCard(t, "title: Orbit\nreleases: {Orbit (Disc 1): {}, other: {}}\n"+extra, "")
		next, err := c.WithStandaloneDiscs([]string{key})
		if err != nil {
			t.Fatal(err)
		}
		if len(next.Holds) == 0 {
			t.Fatal("invalid default or source hold removed", extra)
		}
		if _, err := PreviewV2(next, nil); err == nil {
			t.Fatal("unexpected preview", extra)
		}
	}
}
