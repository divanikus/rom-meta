package catalogmodel

import (
	"strings"
	"testing"
)

func validationFixture() *Card {
	return &Card{Version: 2, Folder: "Orbit", Game: Game{
		SchemaVersion: 2, Title: "Orbit", DefaultEdition: "main",
		Editions: map[string]*Edition{
			"main": {DefaultRelease: "eu", Releases: map[string]*Release{
				"eu": {DiscSet: &DiscSet{Discs: []Disc{{Number: 0, Disc: "intro", Label: "A", Role: "opening"}, {Number: 1, Disc: "game", Label: "II", Alternatives: []string{"alt"}}}}},
				"jp": {DiscSet: &DiscSet{Discs: []Disc{{Number: 1, Disc: "intro"}, {Number: 2, Disc: "alt"}}}},
				"us": {},
			}},
			"plus": {Releases: map[string]*Release{"us": {}}},
		},
		Discs: map[string]*Entry{"intro": {}, "game": {}, "alt": {}, "data": {}, "fix": {}},
		Variants: map[string]*Variant{
			"hack": {Kind: "hack"},
			"fix":  {Kind: "bugfix", BasedOn: &Base{Variant: "hack"}},
		},
	}}
}

func variantSet() *DiscSet {
	return &DiscSet{Discs: []Disc{{Number: 1, Disc: "fix"}, {Number: 2, Disc: "data"}}}
}

func scopedSources(targets ...Target) map[string]Source {
	return map[string]Source{"manual": {Matches: []Match{{Targets: targets}, {}}}}
}

func TestValidateV2Structure(t *testing.T) {
	zero := 0
	three := 3
	for _, tc := range []struct {
		name string
		edit func(*Card, *Edition, *Release)
		want string
	}{
		{"shared across sets and game-only parent", func(*Card, *Edition, *Release) {}, ""},
		{"edition base", func(c *Card, _ *Edition, _ *Release) { c.Game.Variants["hack"].BasedOn = &Base{Edition: "main"} }, ""},
		{"release base", func(c *Card, _ *Edition, _ *Release) {
			c.Game.Variants["hack"].BasedOn = &Base{Edition: "main", Release: "eu"}
		}, ""},
		{"disc base and boot zero", func(c *Card, _ *Edition, r *Release) {
			r.DiscSet.Boot = &zero
			c.Game.Variants["hack"].BasedOn = &Base{Disc: "game"}
		}, ""},
		{"invalid key", func(c *Card, _ *Edition, _ *Release) { c.Game.Discs[" bad"] = &Entry{} }, "invalid disc"},
		{"legacy alias", func(c *Card, _ *Edition, _ *Release) { c.Game.Discs["alt"].LegacyKeys = []string{"game"} }, "collides"},
		{"unsafe legacy folder", func(c *Card, _ *Edition, _ *Release) { c.Game.LegacyKeys = []string{"../other"} }, "legacy folder"},
		{"ambiguous old release", func(c *Card, e *Edition, _ *Release) {
			e.Releases["us"].LegacyKeys = []string{"old"}
			c.Game.Editions["plus"].Releases["us"].LegacyKeys = []string{"old"}
		}, "ambiguous"},
		{"ambiguous old variant", func(c *Card, _ *Edition, _ *Release) {
			c.Game.Variants["hack"].LegacyKeys = []string{"old"}
			c.Game.Variants["fix"].LegacyKeys = []string{"old"}
		}, "ambiguous"},
		{"missing edition", func(c *Card, _ *Edition, _ *Release) { c.Game.DefaultEdition = "absent" }, "default_edition"},
		{"missing release", func(_ *Card, e *Edition, _ *Release) { e.DefaultRelease = "no" }, "default_release"},
		{"two payloads", func(_ *Card, _ *Edition, r *Release) { r.MAME = &Special{} }, "one payload"},
		{"ordinary release", func(_ *Card, _ *Edition, r *Release) { r.DiscSet = nil }, ""},
		{"invalid special", func(_ *Card, _ *Edition, r *Release) { r.DiscSet = nil; r.Other = &Special{} }, "kind"},
		{"MAME set", func(_ *Card, _ *Edition, r *Release) { r.DiscSet = nil; r.MAME = &Special{} }, ""},
		{"two specials", func(_ *Card, _ *Edition, r *Release) { r.DiscSet = nil; r.MAME = &Special{}; r.ScummVM = &Special{} }, "one payload"},
		{"special", func(_ *Card, _ *Edition, r *Release) { r.DiscSet = nil; r.Other = &Special{Kind: "directory"} }, ""},
		{"foreign path", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs[1].Card = "../Peer" }, "invalid companion"},
		{"self alias", func(c *Card, _ *Edition, r *Release) {
			c.Game.LegacyKeys = []string{"Old"}
			r.DiscSet.Discs[1].Card = "Old"
		}, "invalid companion"},
		{"empty set", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs = nil }, "slots"},
		{"single shared slot", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs = r.DiscSet.Discs[:1] }, ""},
		{"single optional slot", func(_ *Card, _ *Edition, r *Release) {
			r.DiscSet.Discs = []Disc{{Number: 1, Disc: "intro", Optional: true}}
		}, "required"},
		{"single external slot", func(_ *Card, _ *Edition, r *Release) {
			r.DiscSet.Discs = []Disc{{Number: 1, Disc: "intro", Card: "Peer"}}
		}, "first disc"},
		{"invalid start", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs[0].Number = -1 }, "start"},
		{"gap", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs[1].Number = 2 }, "noncontiguous"},
		{"invalid boot", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Boot = &three }, "boot"},
		{"unknown alternative", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs[1].Alternatives = []string{"absent"} }, "unknown"},
		{"repeated alternative", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs[1].Alternatives = []string{"intro"} }, "repeated"},
		{"held", func(c *Card, _ *Edition, _ *Release) { c.Game.Discs["alt"].Hold = "fragment" }, "held"},
		{"foreign opener", func(_ *Card, _ *Edition, r *Release) { r.DiscSet.Discs[0].Card = "game-extra" }, "first disc"},
		{"kind missing", func(c *Card, _ *Edition, _ *Release) { c.Game.Variants["fix"].Kind = "" }, "kind"},
		{"ambiguous base", func(c *Card, _ *Edition, _ *Release) { c.Game.Variants["fix"].BasedOn.Disc = "game" }, "exactly one"},
		{"release without edition", func(c *Card, _ *Edition, _ *Release) { c.Game.Variants["fix"].BasedOn = &Base{Release: "eu"} }, "exactly one"},
		{"unknown base", func(c *Card, _ *Edition, _ *Release) { c.Game.Variants["hack"].BasedOn = &Base{Variant: "missing"} }, "unknown variant"},
		{"cycle", func(c *Card, _ *Edition, _ *Release) { c.Game.Variants["hack"].BasedOn = &Base{Variant: "fix"} }, "cycle"},
		{"output owns original", func(c *Card, _ *Edition, _ *Release) {
			c.Game.Variants["fix"].DiscSet = variantSet()
			c.Game.Variants["fix"].DiscSet.Discs[1].Disc = "alt"
		}, "ownership"},
		{"base owns output", func(c *Card, _ *Edition, _ *Release) {
			c.Game.Variants["hack"].BasedOn = &Base{Disc: "data"}
			c.Game.Variants["fix"].DiscSet = variantSet()
		}, "ownership"},
		{"shared variant output", func(c *Card, _ *Edition, _ *Release) {
			c.Game.Variants["hack"].DiscSet = variantSet()
			c.Game.Variants["fix"].DiscSet = variantSet()
		}, "ownership"},
		{"source scopes", func(c *Card, e *Edition, r *Release) {
			c.Game.Sources = scopedSources(Target{Variant: "hack"}, Target{Edition: "plus"})
			e.Sources = scopedSources(Target{Edition: "main", Release: "us"})
			r.Sources = scopedSources(Target{Disc: "game"}, Target{Disc: "intro"}, Target{Disc: "alt"})
		}, ""},
		{"missing target", func(c *Card, _ *Edition, _ *Release) { c.Game.Sources = scopedSources(Target{}) }, "exactly one"},
		{"source dangling", func(_ *Card, e *Edition, _ *Release) { e.Sources = scopedSources(Target{Disc: "missing"}) }, "unknown"},
		{"wrong edition", func(_ *Card, e *Edition, _ *Release) {
			e.Sources = scopedSources(Target{Edition: "plus", Release: "us"})
		}, "out-of-scope"},
		{"wrong release", func(_ *Card, _ *Edition, r *Release) {
			r.Sources = scopedSources(Target{Edition: "main", Release: "jp"})
		}, "out-of-scope"},
		{"wrong disc", func(_ *Card, _ *Edition, r *Release) { r.Sources = scopedSources(Target{Disc: "data"}) }, "out-of-scope"},
		{"duplicate target", func(_ *Card, e *Edition, _ *Release) {
			e.Sources = scopedSources(Target{Disc: "intro"}, Target{Disc: "intro"})
		}, "repeated"},
		{"empty scope", func(c *Card, _ *Edition, _ *Release) { c.Game.Sources = scopedSources([]Target{}...) }, "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validationFixture()
			ed := c.Game.Editions["main"]
			tc.edit(c, ed, ed.Releases["eu"])
			err := ValidateLocal(c)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestValidateV2PlatformOwnership(t *testing.T) {
	owner := validationFixture()
	extra := &Card{Version: 2, Folder: "Renamed", Game: Game{SchemaVersion: 2, Title: "Original", LegacyKeys: []string{"Earlier"}, Editions: map[string]*Edition{}, Discs: map[string]*Entry{
		"second": {LegacyKeys: []string{"old disc"}}, "other": {LegacyKeys: []string{"old alt"}},
	}}}
	d := &owner.Game.Editions["main"].Releases["eu"].DiscSet.Discs[1]
	d.Card, d.Disc, d.Alternatives = "Renamed", "second", []string{"other"}
	if err := ValidateLocal(owner); err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{owner}); err == nil || !strings.Contains(err.Error(), "companion") {
		t.Fatal(err)
	}
	cards := []*Card{owner, extra}
	if err := Validate(cards); err != nil {
		t.Fatal(err)
	}
	extra.Folder = "Moved again"
	if err := Validate(cards); err == nil {
		t.Fatal("stale folder without legacy key")
	}
	extra.Game.LegacyKeys = []string{"Renamed", "Earlier"}
	d.Disc = "old disc"
	d.Alternatives = []string{"second"}
	if err := Validate(cards); err == nil || !strings.Contains(err.Error(), "repeated") {
		t.Fatal(err)
	}
	d.Alternatives = []string{"old alt"}
	if err := Validate(cards); err != nil {
		t.Fatal(err)
	}
	d.Alternatives = []string{"missing"}
	if err := Validate(cards); err == nil {
		t.Fatal("missing external alternative")
	}
	d.Alternatives = nil
	extra.Game.LegacyKeys = []string{"Orbit"}
	if err := Validate(cards); err == nil || !strings.Contains(err.Error(), "legacy key") {
		t.Fatal(err)
	}
	extra.Game.LegacyKeys = []string{"Renamed", "Earlier"}
	extra.Game.Variants = map[string]*Variant{"peer": {Kind: "hack", DiscSet: &DiscSet{Discs: []Disc{{Number: 1, Disc: "second"}, {Number: 2, Disc: "other"}}}}}
	if err := Validate(cards); err == nil || !strings.Contains(err.Error(), "ownership") {
		t.Fatal(err)
	}
	extra.Game.Variants = nil
	legacy, err := Decode("Legacy", []byte("title: Legacy\nreleases: {intro: {}}\ndisc_sets:\n  bundle:\n    discs:\n      - {number: 1, preferred: intro}\n      - {number: 2, card: Earlier, preferred: old disc, alternatives: [old alt]}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{extra, legacy}); err != nil {
		t.Fatal(err)
	}
	extra.Game.Discs["other"].LegacyKeys = []string{"old disc"}
	if err := Validate([]*Card{extra, legacy}); err == nil {
		t.Fatal("ambiguous legacy key accepted")
	}
}

func TestValidateV2Fingerprints(t *testing.T) {
	sha1 := strings.Repeat("a", 40)
	file := "{size: 1024, sha1: " + sha1 + "}"
	for _, tc := range []struct {
		name, items string
		valid       bool
	}{
		{"multiple files one disc", "[{disc: game, file: " + file + "}, {disc: game, file: " + file + "}]", true},
		{"duplicate id", "[{disc: game, id: same}, {disc: alt, id: same}]", false},
		{"missing disc", "[{disc: unknown}]", false},
		{"missing scope", "[{release: us}]", false},
		{"incomplete scope", "[{edition: main}]", false},
		{"foreign release", "[{edition: plus, release: eu}]", false},
		{"direct set", "[{edition: main, release: eu}]", false},
		{"equal release names", "[{edition: main, release: us, file: " + file + "}, {edition: plus, release: us, file: " + file + "}]", true},
		{"variant claim", "[{disc: game, variant: hack}]", false},
		{"mixed release disc", "[{edition: main, release: us, disc: game}]", false},
		{"legacy owner", "[{entry: game}]", false},
		{"patch only", "[{variant: hack, patch: " + file + "}]", false},
		{"weak", "[{variant: hack, file: {size: 1024, crc32: abcdefab}}]", false},
		{"strong", "[{variant: hack, file: " + file + "}]", true},
		{"CHD", "[{variant: hack, file: {kind: chd-combined-sha1, sha1: " + sha1 + "}}]", true},
		{"CHD with file hash", "[{variant: hack, file: {kind: chd-combined-sha1, sha1: " + sha1 + ", crc32: abcdefab}}]", false},
		{"shared", "[{variant: hack, file: " + file + "}, {disc: game, file: " + file + "}]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validationFixture()
			game, _, err := EncodeV2(c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode("Orbit", game, []byte("items: "+tc.items+"\n")); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}

func TestValidateV2VariantCompanion(t *testing.T) {
	owner := validationFixture()
	peer := &Card{Version: 2, Folder: "Companion", Game: Game{SchemaVersion: 2, Title: "Bonus", Editions: map[string]*Edition{}, Discs: map[string]*Entry{"out": {}}}}
	v := owner.Game.Variants["fix"]
	v.DiscSet = &DiscSet{Discs: []Disc{{Number: 1, Disc: "fix"}, {Number: 2, Disc: "out", Card: peer.Folder}}}
	game, _, err := EncodeV2(peer)
	if err != nil {
		t.Fatal(err)
	}
	sha1 := strings.Repeat("b", 40)
	peer, err = Decode("Companion", game, []byte("items: [{disc: out, file: {kind: chd-combined-sha1, sha1: "+sha1+"}}]"))
	if err != nil {
		t.Fatal(err)
	}
	if err = Validate([]*Card{owner, peer}); err != nil {
		t.Fatal(err)
	}
	if err = Validate([]*Card{peer}); err == nil {
		t.Fatal("combined identity with no variant owner")
	}
	peer.Fingerprints.Items[0].Extra = nil
	if err = Validate([]*Card{peer, owner}); err == nil {
		t.Fatal("missing output hash on companion")
	}
}

func TestVariantCannotUseLegacyOriginalAsOutput(t *testing.T) {
	owner := validationFixture()
	legacy, err := Decode("Companion", []byte("title: Original\nreleases: {extra: {}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	owner.Game.Variants["fix"].DiscSet = &DiscSet{Discs: []Disc{{Number: 1, Disc: "fix"}, {Number: 2, Disc: "extra", Card: legacy.Folder}}}
	if err := Validate([]*Card{owner, legacy}); err == nil || !strings.Contains(err.Error(), "original disc") {
		t.Fatal(err)
	}
}

func TestVariantDiscOwnerIncludesCard(t *testing.T) {
	first, second := validationFixture(), validationFixture()
	second.Folder = "Another"
	peer := &Card{Version: 2, Folder: "Bonus", Game: Game{SchemaVersion: 2, Title: "Bonus", Editions: map[string]*Edition{}, Discs: map[string]*Entry{"out": {}}}}
	for _, c := range []*Card{first, second} {
		c.Game.Variants["fix"].DiscSet = &DiscSet{Discs: []Disc{{Number: 1, Disc: "fix"}, {Number: 2, Disc: "out", Card: peer.Folder}}}
	}
	if err := Validate([]*Card{first, second, peer}); err == nil || !strings.Contains(err.Error(), "ownership") {
		t.Fatal(err)
	}
}
