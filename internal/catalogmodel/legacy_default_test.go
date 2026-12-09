package catalogmodel

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const sharedDefaultGame = `title: Orbit
default_release: shared
releases:
  shared: {}
  alt: {}
  first: {}
  second: {}
  retail: {}
disc_sets:
  original:
    boot: 2
    discs: [{number: 1, preferred: shared}, {number: 2, preferred: first}]
  another:
    discs: [{number: 1, preferred: alt, alternatives: [shared]}, {number: 2, preferred: second}]
`

func checkAmbiguous(t *testing.T, err error, disc string, owners ...string) {
	t.Helper()
	var ambiguity *AmbiguousDefaultError
	if !errors.As(err, &ambiguity) || ambiguity.Disc != disc || !slices.Equal(ambiguity.Owners, owners) {
		t.Fatalf("want ambiguous default %q among %q, got %v", disc, owners, err)
	}
}

func TestReviewedDefaultExistingSets(t *testing.T) {
	c := legacyCard(t, sharedDefaultGame, "items: [{release: shared, file: {name: disc.bin}}]\n")
	_, err := c.WithReviewedLegacyDefault("")
	checkAmbiguous(t, err, "shared", "another", "original")
	for _, key := range []string{"another", "original"} {
		next, err := c.WithReviewedLegacyDefault(key)
		if err != nil {
			t.Fatal(err)
		}
		if len(next.Holds) != 0 || next.Game.Extra["default_release"].Value != "shared" || !slices.Equal(next.LegacyDefaultOwners(), []string{"another", "original"}) {
			t.Fatal(next.Holds, next.LegacyDefaultOwners())
		}
		if _, err := next.WithReviewedLegacyDefault(key); err == nil {
			t.Fatal("allowed replay without a default hold")
		}
		v2, err := PreviewV2(next, nil)
		if err != nil {
			t.Fatal(err)
		}
		if ed, release, ok := v2.Default(); !ok || ed != "base" || release != key {
			t.Fatal(ed, release, ok)
		}
		sets := v2.Game.Editions["base"].Releases
		if boot := sets["original"].DiscSet.Boot; boot == nil || *boot != 2 || sets["another"].DiscSet.Boot != nil || v2.Fingerprints.Items[0].Disc != "shared" {
			t.Fatal("changed boot or physical fingerprint")
		}
		if len(v2.LegacyDefaultOwners()) != 0 {
			t.Fatal("v2 exposed a legacy choice")
		}
	}
	if _, _, ok := c.Default(); ok || len(c.Holds) != 1 {
		t.Fatal("mutated v1 input")
	}
}

func TestReviewedDefaultOnlyResolvesExactAmbiguity(t *testing.T) {
	for _, choice := range []string{"shared", "retail", "Another", "another ", "missing"} {
		c := legacyCard(t, sharedDefaultGame, "")
		_, err := c.WithReviewedLegacyDefault(choice)
		checkAmbiguous(t, err, "shared", "another", "original")
	}
	for name, modify := range map[string]func(*Card){
		"missing hold": func(c *Card) { c.Holds = nil },
		"extra hold":   func(c *Card) { c.Holds = append(c.Holds, "unrelated") },
		"inventory":    func(c *Card) { c.Inventory = map[string]*Entry{"bios": {}} },
		"remote":       func(c *Card) { c.Game.Editions["base"].Releases["another"].DiscSet.Discs[0].Card = "other" },
		"missing disc": func(c *Card) { delete(c.Game.Discs, "shared") },
		"implicit":     func(c *Card) { delete(c.Game.Extra, "default_release") },
		"changed owner": func(c *Card) {
			r := c.Game.Editions["base"].Releases
			r["changed"] = r["another"]
			delete(r, "another")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := legacyCard(t, sharedDefaultGame, "")
			modify(c)
			if _, err := c.WithReviewedLegacyDefault("original"); err == nil {
				t.Fatal("accepted stale or unsafe review")
			}
		})
	}
}

func TestReviewedDefaultAssembledSets(t *testing.T) {
	c := legacyCard(t, orphanGame, "")
	second := orbitSet()
	second.DiscSet.Discs[1].Disc = "ending"
	second.DiscSet.Discs[1].Alternatives = []string{"Orbit (Disc 1)"}
	sets := map[string]*Release{"two": second, "one": orbitSet()}
	_, err := c.WithReviewedLegacyDiscSets(sets)
	checkAmbiguous(t, err, "Orbit (Disc 1)", "one", "two")
	for _, key := range []string{"one", "two"} {
		next, err := c.WithReviewedLegacyDiscSetsDefault(sets, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, selected, ok := next.Default(); !ok || selected != key {
			t.Fatal(selected, ok)
		}
	}
	if _, err := c.WithReviewedLegacyDiscSetsDefault(sets, "earlier"); err == nil {
		t.Fatal("accepted non-owner")
	}
	delete(sets, "two")
	if _, err := c.WithReviewedLegacyDiscSetsDefault(sets, "one"); err == nil {
		t.Fatal("accepted redundant choice")
	}
	if _, err := c.WithReviewedLegacyDiscSetsDefault(sets, ""); err != nil {
		t.Fatal(err)
	}
}

func TestReviewedDefaultCombinesExistingAndNewOwners(t *testing.T) {
	game := strings.Replace(sharedDefaultGame, "releases:\n", "releases:\n  Revision (Disc 2): {}\n", 1)
	c := legacyCard(t, game, "")
	sets := map[string]*Release{"revision": {DiscSet: &DiscSet{Discs: []Disc{
		{Number: 1, Disc: "shared"}, {Number: 2, Disc: "Revision (Disc 2)"},
	}}}}
	_, err := c.WithReviewedLegacyDiscSetsDefault(sets, "")
	checkAmbiguous(t, err, "shared", "another", "original", "revision")
	for _, key := range []string{"another", "revision"} {
		next, err := c.WithReviewedLegacyDiscSetsDefault(sets, key)
		if err != nil {
			t.Fatal(err)
		}
		v2, err := PreviewV2(next, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, release, ok := v2.Default(); !ok || release != key {
			t.Fatal(release, ok)
		}
	}
	if _, err := c.WithReviewedLegacyDefault("original"); err == nil {
		t.Fatal("standalone choice cleared a fragment")
	}
	c.Holds = append(c.Holds, "unrelated")
	if _, err := c.WithReviewedLegacyDiscSetsDefault(sets, "original"); err == nil {
		t.Fatal("combined choice cleared unrelated hold")
	}
}

func TestLocalDiscOwnersAcrossEditions(t *testing.T) {
	c := legacyCard(t, sharedDefaultGame, "")
	r := c.Game.Editions["base"].Releases["original"]
	c.Game.Editions["second"] = &Edition{Releases: map[string]*Release{"original": r}}
	if owners := c.LocalDiscOwners("shared"); !slices.Equal(owners, []string{"another", "original", "original"}) {
		t.Fatal(owners)
	}
}
