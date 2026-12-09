package catalogmodel

import (
	"slices"
	"strings"
	"testing"
)

func TestLegacySetCollisionKeepsPhysicalOwner(t *testing.T) {
	for _, tc := range []struct {
		name, releases, first, selected string
		target                          Target
	}{
		{"standalone", "pair: {}, one: {}, two: {}", "one", "pair", Target{Edition: "base", Release: "pair"}},
		{"first disc", "pair: {}, two: {}", "pair", "pair (set 2)", Target{Disc: "pair"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := legacyCard(t, "title: Story\ndefault_release: pair\nreleases: {"+tc.releases+"}\n"+`variants:
  patch: {kind: hack, based_on: pair}
sources:
  example: {matches: [{release: pair}]}
disc_sets:
  pair:
    owner_note: {reviewed: true}
    discs:
      - {number: 1, preferred: `+tc.first+`, custom: keep}
      - {number: 2, preferred: two}
`, "items: [{release: pair, file: {name: pair.bin}}]")
			if len(c.Holds) != 0 {
				t.Fatal(c.Holds)
			}
			check := func(c *Card) {
				t.Helper()
				g := &c.Game
				if ed, k, ok := c.Default(); !ok || ed != "base" || k != tc.selected {
					t.Fatal(ed, k, ok)
				}
				if got, ok := g.ResolveTarget("pair"); !ok || got != tc.target {
					t.Fatal(got, ok)
				}
				if got, ok := g.ResolveTarget("pair (set 2)"); !ok || got != (Target{Edition: "base", Release: "pair (set 2)"}) {
					t.Fatal(got, ok)
				}
				if !slices.Equal(g.MediaKeys("pair"), []string{"pair"}) || !slices.Equal(g.MediaKeys("pair (set 2)"), []string{"pair (set 2)"}) || !g.MediaDirectories()["pair"] {
					t.Fatal(g.MediaDirectories())
				}
				rel := g.Editions["base"].Releases["pair (set 2)"]
				if rel.Extra["legacy_disc_set_key"].Value != "pair" || len(rel.LegacyKeys) != 0 || rel.DiscSet.Extra["owner_note"].Content[1].Value != "true" || rel.DiscSet.Discs[0].Extra["custom"].Value != "keep" {
					t.Fatal(rel)
				}
				if !slices.Equal(g.Sources["example"].Matches[0].Targets, []Target{tc.target}) {
					t.Fatal(g.Sources)
				}
				f := c.Fingerprints.Items[0]
				b := g.Variants["patch"].BasedOn
				if f.Edition != tc.target.Edition || f.Release != tc.target.Release || f.Disc != tc.target.Disc || b.Edition != f.Edition || b.Release != f.Release || b.Disc != f.Disc {
					t.Fatal(f, b)
				}
			}
			check(c)
			native, err := PreviewV2(c, nil)
			if err != nil {
				t.Fatal(err)
			}
			check(native)
			check(c)
		})
	}
}

func TestLegacySetKeysReserveAllNamesBeforeSuffixes(t *testing.T) {
	const header = `title: Orbit
default_release: shared
releases: {a: {}, b: {}, shared: {}, pair: {}}
variants: {"Pair (set 3)": {kind: mod}}
disc_sets:
`
	const first = `  pair:
    discs: [{number: 1, preferred: a}, {number: 2, preferred: shared}]
`
	const second = `  "pair (set 2)":
    discs: [{number: 1, preferred: b}, {number: 2, preferred: shared}]
`
	for _, body := range []string{first + second, second + first} {
		c := legacyCard(t, header+body, "")
		r := c.Game.Editions["base"].Releases
		if len(r) != 3 || r["pair"].DiscSet != nil || r["pair (set 2)"].DiscSet.Discs[0].Disc != "b" || r["pair (set 4)"].DiscSet.Discs[0].Disc != "a" {
			t.Fatal(r)
		}
		if _, _, ok := c.Default(); ok || len(c.Holds) != 1 || !strings.Contains(c.Holds[0], "multiple logical releases") {
			t.Fatal(c.Holds)
		}
		if _, err := PreviewV2(c, nil); err == nil {
			t.Fatal("shared disc selected a default")
		}
	}
	c := legacyCard(t, header+strings.Replace(first, "    discs:", "    legacy_disc_set_key: {owner: original}\n    discs:", 1), "")
	r := c.Game.Editions["base"].Releases["pair (set 2)"]
	if len(c.Holds) != 1 || !strings.Contains(c.Holds[0], "legacy_disc_set_key") || r.DiscSet.Extra["legacy_disc_set_key"].Content[1].Value != "original" || r.Extra["legacy_disc_set_key"].Value != "pair" {
		t.Fatal(c.Holds, r)
	}
}
