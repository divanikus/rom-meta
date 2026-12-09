package catalogmodel

import (
	"bytes"
	"slices"
	"testing"
)

func TestReviewedMainDisc(t *testing.T) {
	const game = `title: Orbit
default_release: Orbit
releases:
  Orbit:
    authority: {source: redump, entry_name: Orbit, entry_id: '003'}
    aliases: [Flat]
    regions: [USA]
    status: retail
    owner: {pinned: true}
  Orbit (Bonus Disc): {}
  Museum: {}
variants:
  fan: {kind: translation, based_on: Orbit}
sources:
  example:
    matches:
      - releases: [{release: Orbit, reason: evidence}, Museum]
`
	const fp = `items:
  - {release: Orbit, file: {name: main.bin}}
  - {release: Museum, file: {name: other.bin}}
  - {release: Orbit (Bonus Disc), file: {name: bonus.bin}}
`
	c := legacyCard(t, game, fp)
	holds := slices.Clone(c.Holds)
	prepared, err := c.WithReviewedLegacyMain("Orbit")
	if err != nil {
		t.Fatal(err)
	}
	if !prepared.LegacyDiscFragment("Orbit") || prepared.Game.Editions["base"].Releases["Orbit"] != nil {
		t.Fatal(prepared.Holds)
	}
	if _, err := PreviewV2(prepared, nil); err == nil {
		t.Fatal("unassembled main accepted")
	}
	if _, err := prepared.WithReviewedLegacyMain("Orbit"); err == nil {
		t.Fatal("main twice")
	}
	set := &Release{DiscSet: &DiscSet{Discs: []Disc{{Number: 1, Disc: "Orbit"}, {Number: 2, Disc: "Orbit (Bonus Disc)", Optional: true}}}}
	if _, err := prepared.WithReviewedLegacyDiscSets(map[string]*Release{"Orbit": set}); err == nil {
		t.Fatal("shadowed physical media key")
	}
	projected, err := prepared.WithReviewedLegacyDiscSets(map[string]*Release{"Orbit (set 2)": set})
	if err != nil {
		t.Fatal(err)
	}
	native, err := PreviewV2(projected, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Card{projected, native} {
		if _, key, ok := x.Default(); !ok || key != "Orbit (set 2)" {
			t.Fatal("default", x.Holds)
		}
		d := x.Game.Discs["Orbit"]
		if d == nil || d.Authority["entry_id"].Value != "003" || d.Extra["owner"].Content[1].Value != "true" || d.Extra["regions"].Content[0].Value != "USA" || d.Extra["status"].Value != "retail" || !slices.Equal(d.Aliases, []string{"Flat"}) || len(x.Game.Discs) != 2 {
			t.Fatal(d)
		}
		m := x.Game.Sources["example"].Matches
		if m[0].Targets[0] != (Target{Disc: "Orbit"}) || x.Game.Variants["fan"].BasedOn.Disc != "Orbit" || x.Fingerprints.Items[0].Disc != "Orbit" || x.Fingerprints.Items[1].Release != "Museum" || x.Fingerprints.Items[2].Disc != "Orbit (Bonus Disc)" {
			t.Fatal("links changed", m)
		}
	}
	m := native.Game.Sources["example"].Matches
	if len(m) != 2 || m[0].TargetEvidence["reason"].Value != "evidence" || m[1].Targets[0] != (Target{Edition: "base", Release: "Museum"}) {
		t.Fatal(m)
	}
	if !slices.Equal(holds, c.Holds) || c.Game.Discs["Orbit"] != nil || c.Game.Editions["base"].Releases["Orbit"] == nil || c.legacyCandidates["Orbit"].Hold != "" || c.Game.Variants["fan"].BasedOn.Release != "Orbit" || c.Fingerprints.Items[0].Release != "Orbit" || c.Game.Sources["example"].Matches[0].Targets[0].Release != "Orbit" {
		t.Fatal("mutated input")
	}
	g, f := projected.OriginalDocuments()
	if !bytes.Equal(g, []byte(game)) || !bytes.Equal(f, []byte(fp)) {
		t.Fatal("source bytes changed")
	}
}

func TestReviewedLegacyCompanion(t *testing.T) {
	c := legacyCard(t, `title: Course
default_release: Course (Disc 1)
releases: {'Course (Disc 1)': {}}
`, "")
	next, err := Decode("Side", []byte(`title: Extra
default_release: Tour (Disc 0)
releases: {'Tour (Disc 0)': {owner: original}}
`), []byte("items: [{release: Tour (Disc 0), file: {name: tour.bin}}]"))
	if err != nil {
		t.Fatal(err)
	}
	donor, err := next.WithReviewedLegacyCompanion("Tour (Disc 0)")
	if err != nil {
		t.Fatal(err)
	}
	side, err := PreviewV2(donor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(side.Game.Editions) != 0 || side.Game.Extra["legacy_default_release"].Value != "Tour (Disc 0)" || side.Fingerprints.Items[0].Disc != "Tour (Disc 0)" || !next.LegacyDiscFragment("Tour (Disc 0)") || next.Game.Extra["default_release"].Value != "Tour (Disc 0)" || len(next.Holds) != 2 {
		t.Fatal("companion default or input changed")
	}
	set := &Release{DiscSet: &DiscSet{Discs: []Disc{{Number: 0, Card: "Side", Disc: "Tour (Disc 0)", Optional: true}, {Number: 1, Disc: "Course (Disc 1)"}}}}
	sets := map[string]*Release{"Product": set}
	companions := map[string]*Card{"Side": donor}
	assembled, err := c.WithReviewedLegacyCompanionSets(sets, "", companions)
	if err != nil {
		t.Fatal(err)
	}
	native, err := PreviewV2(assembled, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{native, side}); err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{native}); err == nil {
		t.Fatal("missing external owner")
	}
	if len(native.Game.Discs) != 1 || native.Game.Discs["Tour (Disc 0)"] != nil || !c.LegacyDiscFragment("Course (Disc 1)") {
		t.Fatal("copied external physical payload")
	}
	if _, err := c.WithReviewedLegacyDiscSets(sets); err == nil {
		t.Fatal("ordinary review accepted external slot")
	}
	for _, bad := range []*Card{nil, next, side, c} {
		if _, err := c.WithReviewedLegacyCompanionSets(sets, "", map[string]*Card{"Side": bad}); err == nil {
			t.Fatal("unprepared owner")
		}
	}
	for _, change := range []func([]Disc){
		func(x []Disc) { x[0].Optional = false },
		func(x []Disc) { x[0].Number = 1; x[1].Number = 2 },
		func(x []Disc) { x[0].Disc = "wrong" },
		func(x []Disc) { x[0].Card = c.Folder },
		func(x []Disc) { x[0].Alternatives = []string{"reviewed"} },
		func(x []Disc) {
			x[0], x[1] = x[1], x[0]
			x[0].Number = 1
			x[1].Number = 2
			x[0].Optional = true
			x[1].Optional = false
		},
	} {
		slots := slices.Clone(set.DiscSet.Discs)
		change(slots)
		if _, err := c.WithReviewedLegacyCompanionSets(map[string]*Release{"Product": {DiscSet: &DiscSet{Discs: slots}}}, "", companions); err == nil {
			t.Fatal("unsafe external review", slots)
		}
	}
}

func TestReviewedCompanionsKeepOtherReleases(t *testing.T) {
	const input = `title: Extra
default_release: Retail
releases:
  Retail: {}
  A (Disc 2): {}
  B (Disc 3): {}
  Held (Disc 2): {hold: owner}
  Held: {hold: owner}
  Special: {authority: {source: mame}}
`
	c := legacyCard(t, input, "")
	for _, key := range []string{"unknown", "Held", "A (Disc 2)", "Special"} {
		if _, err := c.WithReviewedLegacyMain(key); err == nil {
			t.Fatal(key)
		}
	}
	for _, key := range []string{"Retail", "Held (Disc 2)", "unknown"} {
		if _, err := c.WithReviewedLegacyCompanion(key); err == nil {
			t.Fatal(key)
		}
	}
	c = legacyCard(t, "title: Extra\ndefault_release: Retail\nreleases: {Retail: {}, 'A (Disc 2)': {}, 'B (Disc 3)': {}}\n", "items: [{release: Retail, file: {name: game.bin}}, {release: A (Disc 2), file: {name: demo.bin}}]")
	first, err := c.WithReviewedLegacyCompanion("A (Disc 2)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PreviewV2(first, nil); err == nil {
		t.Fatal("leftover fragment")
	}
	second, err := first.WithReviewedLegacyCompanion("B (Disc 3)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.WithReviewedLegacyCompanion("A (Disc 2)"); err == nil {
		t.Fatal("repeated companion")
	}
	next, err := PreviewV2(second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, key, ok := next.Default(); !ok || key != "Retail" || len(next.Game.Discs) != 2 || next.Fingerprints.Items[0].Release != "Retail" || next.Fingerprints.Items[1].Disc != "A (Disc 2)" || len(first.reviewedCompanions) != 1 || len(c.reviewedCompanions) != 0 {
		t.Fatal("lost unrelated release or leaked authorization")
	}
}
