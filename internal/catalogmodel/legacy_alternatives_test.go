package catalogmodel

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

const pressingGame = `title: Orbit
default_release: Orbit (Disc 1) (Alt)
releases:
  intro: {}
  main: {}
  prior: {}
  Orbit (Disc 1) (Alt): {title: "First pressing", authority: {entry_id: "001"}, custom: keep}
  Other (Disc 0): {}
  retail: {}
disc_sets:
  Orbit:
    title: Orbit edition
    boot: 1
    inference: {rule: owner}
    discs:
      - {number: 0, preferred: intro, role: opening, label: "00"}
      - {number: 1, preferred: main, role: play, label: I, note: keep, alternatives: [prior]}
variants:
  fan: {kind: translation, based_on: Orbit (Disc 1) (Alt)}
sources:
  sample:
    matches: [{release: Orbit (Disc 1) (Alt)}]
`

const pressingKey = "Orbit (Disc 1) (Alt)"

func TestWithLegacyAlternativesPreservesSetAndPhysicalLinks(t *testing.T) {
	const fp = "items: [{release: Orbit (Disc 1) (Alt), file: {name: track.bin}}]\n"
	c := legacyCard(t, pressingGame, fp)
	holds := slices.Clone(c.Holds)
	rs := c.Game.Editions["base"].Releases
	original := rs["Orbit"].DiscSet
	additions := []LegacyAlternative{{"Orbit", 1, pressingKey}, {"Orbit", 0, "Other (Disc 0)"}}
	next, err := c.WithLegacyAlternatives(additions)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Holds) > 0 || len(next.Game.Editions["base"].Releases) != len(rs) || len(next.Game.Discs) != len(c.Game.Discs) {
		t.Fatal(next.Holds)
	}
	native, err := PreviewV2(next, []EditionPlacement{{From: c.Folder, Game: c.Folder, Edition: "collection"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{native}); err != nil {
		t.Fatal(err)
	}
	if ed, r, ok := native.Default(); !ok || ed != "collection" || r != "Orbit" {
		t.Fatal(ed, r, ok)
	}
	r := native.Game.Editions["collection"].Releases["Orbit"]
	set := r.DiscSet
	if r.Title != "Orbit edition" || set.Boot == nil || *set.Boot != 1 || set.Extra["inference"].Content[1].Value != "owner" || len(set.Discs) != 2 {
		t.Fatal(r)
	}
	a, b := set.Discs[0], set.Discs[1]
	if a.Number != 0 || a.Disc != "intro" || a.Role != "opening" || a.Label != "00" || !slices.Equal(a.Alternatives, []string{"Other (Disc 0)"}) {
		t.Fatal(a)
	}
	if b.Number != 1 || b.Disc != "main" || b.Label != "I" || b.Role != "play" || b.Extra["note"].Value != "keep" || !slices.Equal(b.Alternatives, []string{"prior", pressingKey}) {
		t.Fatal(b)
	}
	d := native.Game.Discs[pressingKey]
	if d.Hold != "" || d.Authority["entry_id"].Value != "001" || d.Extra["custom"].Value != "keep" || native.Game.Variants["fan"].BasedOn.Disc != pressingKey || native.Fingerprints.Items[0].Disc != pressingKey || native.Game.Sources["sample"].Matches[0].Targets[0].Disc != pressingKey {
		t.Fatal(d)
	}
	amended := next.Game.Editions["base"].Releases["Orbit"].DiscSet
	*amended.Boot = 0
	amended.Discs[1].Alternatives[0] = "changed"
	delete(amended.Extra, "inference")
	delete(amended.Discs[1].Extra, "note")
	if !slices.Equal(c.Holds, holds) || !c.LegacyDiscFragment(pressingKey) || *original.Boot != 1 || len(original.Discs[0].Alternatives) != 0 || !slices.Equal(original.Discs[1].Alternatives, []string{"prior"}) || original.Extra["inference"].Kind == 0 || original.Discs[1].Extra["note"].Value != "keep" {
		t.Fatal("input projection changed")
	}
	g, f := next.OriginalDocuments()
	if !bytes.Equal(g, []byte(pressingGame)) || !bytes.Equal(f, []byte(fp)) {
		t.Fatal("source documents changed")
	}
}

func TestWithLegacyAlternativesPartialAndRenamed(t *testing.T) {
	game := strings.Replace(pressingGame, "default_release: "+pressingKey, "default_release: retail", 1)
	game = strings.Replace(game, "  Orbit:\n", "  retail:\n", 1)
	c := legacyCard(t, game, "")
	a := LegacyAlternative{"retail (set 2)", 1, pressingKey}
	next, err := c.WithLegacyAlternatives([]LegacyAlternative{a})
	if err != nil {
		t.Fatal(err)
	}
	if _, r, ok := next.Default(); !ok || r != "retail" || len(next.Holds) != 1 || !next.LegacyDiscFragment("Other (Disc 0)") {
		t.Fatal(r, next.Holds)
	}
	if _, err := PreviewV2(next, nil); err == nil {
		t.Fatal("unresolved sibling accepted")
	}
	if _, err := next.WithLegacyAlternatives([]LegacyAlternative{a}); err == nil {
		t.Fatal("consumed twice")
	}
	next, err = next.WithStandaloneDiscs([]string{"Other (Disc 0)"})
	if err != nil {
		t.Fatal(err)
	}
	native, err := PreviewV2(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := native.Game.Editions["base"].Releases[a.Set]
	if r.Extra["legacy_disc_set_key"].Value != "retail" || !slices.Contains(r.DiscSet.Discs[1].Alternatives, pressingKey) {
		t.Fatal(r)
	}
}

func TestWithLegacyAlternativesRejectsConflicts(t *testing.T) {
	add := LegacyAlternative{"Orbit", 1, pressingKey}
	c := legacyCard(t, pressingGame, "")
	for _, rows := range [][]LegacyAlternative{nil, {add, add}, {add, {"Orbit", 0, pressingKey}}, {{"missing", 1, pressingKey}}, {{"retail", 1, pressingKey}}, {{"Orbit", 2, pressingKey}}, {{"Orbit", 1, "unknown"}}, {{"Orbit", 1, "retail"}}, {{"Orbit", 1, "prior"}}, {{"Orbit", 1, "intro"}}} {
		if v, err := c.WithLegacyAlternatives(rows); err == nil || v != nil {
			t.Fatal(rows)
		}
	}
	for _, change := range []func(*Card){
		func(c *Card) { c.Version = 2 },
		func(c *Card) { c.Holds = nil },
		func(c *Card) { resolveLegacyCompanion(c, pressingKey) },
		func(c *Card) { c.Game.Discs[pressingKey].Extra["hold"] = c.Game.Extra["default_release"] },
		func(c *Card) { c.Game.Discs["main"].Hold = "review" },
		func(c *Card) { c.Game.Editions["base"].Releases["Orbit"].DiscSet.Discs[1].Card = "Other" },
		func(c *Card) { c.Game.Editions["base"].Releases["Orbit"].DiscSet.Discs[0].Number = 1 },
		func(c *Card) {
			c.Game.Editions["base"].Releases["Orbit"].DiscSet.Discs[1].Extra["hold"] = c.Game.Extra["default_release"]
		},
		func(c *Card) {
			c.Game.Editions["base"].Releases["Orbit"].DiscSet.Extra["hold"] = c.Game.Extra["default_release"]
		},
	} {
		c := legacyCard(t, pressingGame, "")
		change(c)
		if v, err := c.WithLegacyAlternatives([]LegacyAlternative{add}); err == nil || v != nil {
			t.Fatal("invalid addition accepted")
		}
	}
}
