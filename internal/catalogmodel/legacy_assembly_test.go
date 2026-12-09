package catalogmodel

import (
	"bytes"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

const orphanGame = `# untouched
title: Orbit
default_release: Orbit (Disc 1)
owner: {note: keep}
releases:
  Orbit (Disc 0): {custom: [intro]}
  Orbit (Disc 1): {authority: {entry_id: "001"}}
  retail: {}
  original: {}
  ending: {}
disc_sets:
  earlier:
    discs: [{number: 1, preferred: original}, {number: 2, preferred: ending}]
variants:
  fan: {kind: translation, based_on: Orbit (Disc 1)}
sources:
  example:
    matches:
      - releases: [{release: Orbit (Disc 1), region: USA}]
`

func orbitSet() *Release {
	return &Release{DiscSet: &DiscSet{Discs: []Disc{
		{Number: 0, Label: "00", Role: "opening", Disc: "Orbit (Disc 0)"},
		{Number: 1, Label: "01", Role: "play", Disc: "Orbit (Disc 1)"},
	}, Extra: Extras{"inference": {Kind: yaml.ScalarNode, Tag: "!!str", Value: "test"}}}}
}

func TestWithLegacyDiscSetsPreservesPhysicalLinks(t *testing.T) {
	const fp = "items: [{release: Orbit (Disc 1), file: {name: side.bin}}]\n"
	c := legacyCard(t, orphanGame, fp)
	holds := slices.Clone(c.Holds)
	r := orbitSet()
	projected, err := c.WithLegacyDiscSets(map[string]*Release{"Orbit": r})
	if err != nil {
		t.Fatal(err)
	}
	if projected.Version != 1 || len(projected.Holds) != 0 {
		t.Fatal(projected)
	}
	r.DiscSet.Discs[0].Number = 1
	native, err := PreviewV2(projected, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range []*Card{projected, native} {
		ed, key, ok := card.Default()
		if !ok || ed != "base" || key != "Orbit" {
			t.Fatal(ed, key)
		}
		releases := card.Game.Editions[ed].Releases
		if len(releases) != 3 || releases["earlier"].DiscSet.Discs[1].Disc != "ending" || releases["retail"] == nil {
			t.Fatal(releases)
		}
		set := releases[key].DiscSet
		if set.Boot != nil || set.Discs[0].Number != 0 || set.Discs[0].Label != "00" || set.Discs[1].Role != "play" || set.Extra["inference"].Value != "test" {
			t.Fatal(set)
		}
		if card.Game.Extra["owner"].Content[1].Value != "keep" || card.Game.Discs["Orbit (Disc 0)"].Extra["custom"].Content[0].Value != "intro" || card.Game.Discs["Orbit (Disc 1)"].Authority["entry_id"].Value != "001" {
			t.Fatal(card.Game)
		}
		const disc = "Orbit (Disc 1)"
		if card.Fingerprints.Items[0].Disc != disc || card.Game.Variants["fan"].BasedOn.Disc != disc || card.Game.Sources["example"].Matches[0].Targets[0] != (Target{Disc: disc}) {
			t.Fatal("disc evidence was promoted to the set")
		}
	}
	if native.Game.Sources["example"].Matches[0].TargetEvidence["region"].Value != "USA" {
		t.Fatal("lost target evidence")
	}
	if !slices.Equal(c.Holds, holds) || !c.LegacyDiscFragment("Orbit (Disc 1)") || c.Game.Editions["base"].Releases["Orbit"] != nil {
		t.Fatal("source mutated")
	}
	for _, card := range []*Card{c, projected} {
		a, b := card.OriginalDocuments()
		if !bytes.Equal(a, []byte(orphanGame)) || !bytes.Equal(b, []byte(fp)) {
			t.Fatal("v1 documents changed")
		}
	}
}

func TestWithLegacyDiscSetsRejectsStalePlans(t *testing.T) {
	for label, change := range map[string]func(*Card, *Release){
		"duplicate member": func(_ *Card, r *Release) { r.DiscSet.Discs[1].Disc = r.DiscSet.Discs[0].Disc },
		"accepted disc":    func(_ *Card, r *Release) { r.DiscSet.Discs[1].Disc = "ending" },
		"unknown":          func(_ *Card, r *Release) { r.DiscSet.Discs[0].Disc = "gone" },
		"gap":              func(_ *Card, r *Release) { r.DiscSet.Discs[1].Number = 2 },
		"singleton":        func(_ *Card, r *Release) { r.DiscSet.Discs = r.DiscSet.Discs[:1] },
		"external":         func(_ *Card, r *Release) { r.DiscSet.Discs[1].Card = "Other" },
		"alternative":      func(_ *Card, r *Release) { r.DiscSet.Discs[1].Alternatives = []string{"retail"} },
		"boot":             func(_ *Card, r *Release) { r.DiscSet.Boot = new(int) },
		"optional":         func(_ *Card, r *Release) { r.DiscSet.Discs[0].Optional = true },
		"no payload":       func(_ *Card, r *Release) { r.DiscSet = nil },
		"mixed payload":    func(_ *Card, r *Release) { r.MAME = &Special{} },
		"hold":             func(c *Card, _ *Release) { c.Holds = append(c.Holds, "default_release: user override") },
		"stale hold":       func(c *Card, _ *Release) { c.Holds = c.Holds[1:] },
		"native":           func(c *Card, _ *Release) { c.Version = 2 },
	} {
		t.Run(label, func(t *testing.T) {
			c := legacyCard(t, orphanGame, "")
			r := orbitSet()
			change(c, r)
			holds := slices.Clone(c.Holds)
			if v, err := c.WithLegacyDiscSets(map[string]*Release{"Orbit": r}); err == nil || v != nil {
				t.Fatal("unsafe proposal accepted")
			}
			if !slices.Equal(c.Holds, holds) || c.Game.Discs["Orbit (Disc 0)"].Hold == "" || c.Game.Editions["base"].Releases["Orbit"] != nil {
				t.Fatal("failed proposal mutated input")
			}
		})
	}
	c := legacyCard(t, orphanGame, "")
	for _, key := range []string{"", "base", "ReTaIl", "earlier", "FAN", "Orbit (Disc 1)"} {
		if _, err := c.WithLegacyDiscSets(map[string]*Release{key: orbitSet()}); err == nil {
			t.Fatal(key)
		}
	}
	for _, bad := range []map[string]*Release{nil, {"Orbit": nil}, {"Orbit": orbitSet(), "Other": orbitSet()}} {
		if _, err := c.WithLegacyDiscSets(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestWithLegacyDiscSetsCoverageAndDefaults(t *testing.T) {
	for _, tc := range []struct{ additional, choice, want string }{
		{"", "", "Orbit"},
		{", retail: {}", "default_release: retail", "retail"},
		{", retail: {}", "", ""},
		{"", "default_release: stale", ""},
		{", 'Extra (Disc 1)': {}", "default_release: Orbit (Disc 0)", ""},
	} {
		c := legacyCard(t, "title: Orbit\nreleases: {'Orbit (Disc 0)': {}, 'Orbit (Disc 1)': {}"+tc.additional+"}\n"+tc.choice+"\n", "")
		v, err := c.WithLegacyDiscSets(map[string]*Release{"Orbit": orbitSet()})
		if tc.want == "" {
			if err == nil || v != nil {
				t.Fatalf("expected hold for %+v", tc)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, key, ok := v.Default(); !ok || key != tc.want {
			t.Fatal(tc, key)
		}
	}
}

func TestWithLegacyDiscSetsAfterCompanionResolution(t *testing.T) {
	c := legacyCard(t, `title: Orbit
default_release: Plus (Disc I)
releases:
  Orbit (Disc 0): {}
  Orbit (Disc 1): {}
  Plus (Disc I): {}
  Plus (Disc II): {}
  side: {}
`, "items: [{release: side, file: {name: other.iso}}]")
	owner, err := Decode("Owner", []byte(`title: Owner
releases: {local: {}}
disc_sets:
  pair:
    discs: [{number: 1, preferred: local}, {number: 2, preferred: side, card: Example}]
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveLegacyCompanions([]*Card{c, owner}); err != nil {
		t.Fatal(err)
	}
	sets := map[string]*Release{"Orbit": orbitSet(), "Plus": {DiscSet: &DiscSet{Discs: []Disc{
		{Number: 1, Label: "I", Disc: "Plus (Disc I)"},
		{Number: 2, Label: "II", Disc: "Plus (Disc II)"},
	}}}}
	v, err := c.WithLegacyDiscSets(sets)
	if err != nil {
		t.Fatal(err)
	}
	native, err := PreviewV2(v, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{native, owner}); err != nil {
		t.Fatal(err)
	}
	if _, key, ok := native.Default(); !ok || key != "Plus" || native.Fingerprints.Items[0].Disc != "side" || len(native.Game.Editions["base"].Releases) != 2 {
		t.Fatal(native.Game)
	}
	if _, err := v.WithLegacyDiscSets(sets); err == nil {
		t.Fatal("already assembled members accepted again")
	}
}

func TestWithReviewedLegacyDiscSetsSharedAndAlternate(t *testing.T) {
	c := legacyCard(t, orphanGame, "items: [{release: Orbit (Disc 1), file: {name: alt.bin}}]\n")
	r := orbitSet()
	boot := 1
	r.DiscSet.Boot = &boot
	r.DiscSet.Discs[0].Optional = true
	r.DiscSet.Discs[0].Alternatives = []string{"Orbit (Disc 1)"}
	r.DiscSet.Discs[1].Disc = "ending"
	sets := map[string]*Release{"reissue": r}
	if _, err := c.WithLegacyDiscSets(sets); err == nil {
		t.Fatal("automatic assembly accepted a reviewed-only set")
	}
	next, err := c.WithReviewedLegacyDiscSets(sets)
	if err != nil {
		t.Fatal(err)
	}
	boot = 10
	r.DiscSet.Discs[0].Optional = false
	r.DiscSet.Discs[0].Alternatives[0] = "changed"
	native, err := PreviewV2(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	releases := native.Game.Editions["base"].Releases
	set := releases["reissue"].DiscSet
	if set.Boot == nil || *set.Boot != 1 || !set.Discs[0].Optional || set.Discs[1].Disc != "ending" || releases["earlier"].DiscSet.Discs[1].Disc != "ending" {
		t.Fatal(set)
	}
	const alt = "Orbit (Disc 1)"
	if _, key, ok := native.Default(); !ok || key != "reissue" || !slices.Equal(set.Discs[0].Alternatives, []string{alt}) || native.Fingerprints.Items[0].Disc != alt {
		t.Fatal("default or physical evidence lost")
	}
	if !c.LegacyDiscFragment(alt) || c.Game.Editions["base"].Releases["reissue"] != nil {
		t.Fatal("mutated v1 input")
	}
}

func TestWithReviewedLegacyDiscSetsSharedFragment(t *testing.T) {
	c := legacyCard(t, orphanGame, "")
	second := orbitSet()
	second.DiscSet.Discs[1].Disc = "ending"
	sets := map[string]*Release{"one": orbitSet(), "two": second}
	next, err := c.WithReviewedLegacyDiscSets(sets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PreviewV2(next, nil); err != nil {
		t.Fatal(err)
	}
	second.DiscSet.Discs[0].Disc = "Orbit (Disc 1)"
	if _, err := c.WithReviewedLegacyDiscSets(sets); err == nil {
		t.Fatal("accepted ambiguous default")
	}
}

func TestWithReviewedLegacyDiscSetsInvalid(t *testing.T) {
	for name, modify := range map[string]func(*Card, *Release, map[string]*Release){
		"unknown": func(_ *Card, r *Release, _ map[string]*Release) {
			r.DiscSet.Discs[0].Alternatives = []string{"unknown"}
		},
		"ordinary": func(_ *Card, r *Release, _ map[string]*Release) { r.DiscSet.Discs[0].Alternatives = []string{"retail"} },
		"companion only": func(c *Card, r *Release, _ map[string]*Release) {
			c.Game.Discs["side"] = &Entry{}
			r.DiscSet.Discs[0].Alternatives = []string{"side"}
		},
		"repeated": func(_ *Card, r *Release, _ map[string]*Release) {
			r.DiscSet.Discs[1].Alternatives = []string{"Orbit (Disc 0)"}
		},
		"nonlocal": func(_ *Card, r *Release, _ map[string]*Release) { r.DiscSet.Discs[1].Card = "Elsewhere" },
		"boot":     func(_ *Card, r *Release, _ map[string]*Release) { boot := 2; r.DiscSet.Boot = &boot },
		"missing":  func(_ *Card, r *Release, _ map[string]*Release) { r.DiscSet.Discs[0].Disc = "ending" },
		"no fragment": func(c *Card, _ *Release, sets map[string]*Release) {
			sets["copy"] = c.Game.Editions["base"].Releases["earlier"]
		},
		"same inventory": func(c *Card, _ *Release, sets map[string]*Release) {
			d := c.Game.Extra["default_release"]
			d.Value = "retail"
			c.Game.Extra["default_release"] = d
			legacyDefault(c)
			other := orbitSet()
			a := other.DiscSet.Discs
			a[0].Disc, a[1].Disc = a[1].Disc, a[0].Disc
			sets["copy"] = other
		},
		"other hold": func(c *Card, _ *Release, _ map[string]*Release) { c.Holds = append(c.Holds, "unrelated") },
	} {
		t.Run(name, func(t *testing.T) {
			c := legacyCard(t, orphanGame, "")
			r := orbitSet()
			sets := map[string]*Release{"Orbit": r}
			modify(c, r, sets)
			if next, err := c.WithReviewedLegacyDiscSets(sets); err == nil || next != nil {
				t.Fatal("invalid review accepted")
			}
		})
	}
}
