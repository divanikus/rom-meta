package catalogmodel

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestOptionalSlotRoundTrip(t *testing.T) {
	const input = `schema_version: 2
title: Orbit
editions:
  main:
    releases:
      pair:
        disc_set:
          boot: 0
          discs:
            - {number: 0, disc: game, optional: false}
            - {number: 1, disc: bonus, alternatives: [alt], role: video, optional: true, note: keep}
      other:
        disc_set:
          discs:
            - {number: 1, disc: bonus}
            - {number: 2, disc: game}
discs: {game: {}, bonus: {}, alt: {}}
`
	c, err := Decode("Orbit", []byte(input), nil)
	if err != nil {
		t.Fatal(err)
	}
	game, fp, err := EncodeV2(c)
	if err != nil || bytes.Count(game, []byte("optional:")) != 1 {
		t.Fatalf("encode: %v\n%s", err, game)
	}
	again, err := Decode(c.Folder, game, fp)
	if err != nil {
		t.Fatal(err)
	}
	releases := again.Game.Editions["main"].Releases
	pair := releases["pair"].DiscSet
	bonus := pair.Discs[1]
	if pair.Boot == nil || *pair.Boot != 0 || pair.Discs[0].Optional || !bonus.Optional ||
		!slices.Equal(bonus.Alternatives, []string{"alt"}) || bonus.Extra["note"].Value != "keep" ||
		releases["other"].DiscSet.Discs[0].Optional {
		t.Fatalf("lost slot-local semantics: %+v", pair)
	}
	for _, bad := range []string{"null", "0", "yes", "'true'", "[]", "{}"} {
		doc := strings.Replace(input, "optional: true", "optional: "+bad, 1)
		if _, err := Decode("Orbit", []byte(doc), nil); err == nil || !strings.Contains(err.Error(), "discs[1].optional") {
			t.Errorf("optional: %s, got %v", bad, err)
		}
	}
}

func TestOptionalSlotValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*DiscSet)
		want string
	}{
		{"boot zero", func(s *DiscSet) { s.Boot = new(int) }, "boot selects optional"},
		{"all optional", func(s *DiscSet) { s.Discs[1].Optional = true }, "required slot"},
		{"undeclared", func(s *DiscSet) { s.Discs[0].Disc = "absent" }, "unknown or held disc"},
		{"repeated", func(s *DiscSet) { s.Discs[0].Alternatives = []string{"alt"} }, "repeated disc"},
		{"companion", func(s *DiscSet) {
			s.Discs[1].Optional = true
			s.Discs[0].Optional = false
			s.Discs[1].Card = "Missing"
		}, "companion card"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validationFixture()
			s := c.Game.Editions["main"].Releases["eu"].DiscSet
			s.Discs[0].Optional = true
			tc.edit(s)
			if err := Validate([]*Card{c}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestOptionalSetCHDEvidence(t *testing.T) {
	c := validationFixture()
	c.Game.Editions["main"].Releases["eu"].DiscSet.Discs[1].Optional = true
	game, _, err := EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 40)
	header := "{kind: chd-combined-sha1, size: 128, sha1: " + digest + "}"
	raw := "{name: play.bin, size: 128, sha1: " + digest + "}"
	for _, tc := range []struct {
		name, rows string
		valid      bool
	}{
		{"required", "{disc: intro, file: " + header + "}", true},
		{"optional", "{disc: game, file: " + header + "}", true},
		{"alternate", "{disc: alt, file: " + header + "}", true},
		{"direct release", "{edition: main, release: us, file: " + header + "}", false},
		{"inventoried only", "{disc: data, file: " + header + "}", false},
		{"same owner", "{disc: intro, file: " + header + "}, {disc: intro, file: " + raw + "}", true},
		{"separate representations", "{disc: intro, file: " + header + "}, {variant: hack, file: " + raw + "}", true},
		{"matching variant header", "{disc: intro, file: " + header + "}, {variant: hack, file: " + header + "}", false},
		{"mixed hashes", "{disc: intro, file: {kind: chd-combined-sha1, sha1: " + digest + ", crc32: abcdefab}}", false},
		{"zero", "{disc: intro, file: {kind: chd-combined-sha1, sha1: '" + strings.Repeat("0", 40) + "'}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Decode(c.Folder, game, []byte("items: ["+tc.rows+"]"))
			if err == nil {
				err = Validate([]*Card{got})
			}
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}

func TestOptionalSetCompanionCHDRequiresDeclaredMembership(t *testing.T) {
	owner := validationFixture()
	s := owner.Game.Editions["main"].Releases["eu"].DiscSet
	s.Discs[1] = Disc{Number: 1, Disc: "video", Card: "Extras", Optional: true}
	peer, err := Decode("Extras", []byte("schema_version: 2\ntitle: Extras\neditions: {}\ndiscs: {video: {}}\n"),
		[]byte("items: [{disc: video, file: {kind: chd-combined-sha1, sha1: "+strings.Repeat("a", 40)+"}}]"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate([]*Card{peer, owner}); err != nil {
		t.Fatal(err)
	}
	s.Discs[1].Optional = false
	if err := Validate([]*Card{peer, owner}); err == nil || !strings.Contains(err.Error(), "CHD combined") {
		t.Fatal("accepted CHD header on all-required set", err)
	}
}

func TestOptionalDiscDisplayUsesRequiredMembers(t *testing.T) {
	c := discProjectionCard(t)
	g := &c.Game
	releases := g.Editions["main"].Releases
	releases["set"].DiscSet.Discs[1].Optional = true
	releases["other"].DiscSet.Discs[1].Optional = true
	if got := g.DiscMediaOwners("main", "set", ""); !maps.Equal(got, map[string]string{"intro": "intro", "opening": "intro"}) {
		t.Fatal("optional art or pressing leaked into main release", got)
	}
	if got := g.setRegions(releases["other"].DiscSet); !slices.Equal(got, []string{"Japan"}) {
		t.Fatal("bonus changed inferred region", got)
	}
	pair := g.Variants["pair"].DiscSet
	pair.Discs[1].Optional = true
	if got := g.DiscMediaOwners("", "", "pair"); !maps.Equal(got, map[string]string{"patched": "patched"}) {
		t.Fatal("bonus leaked into variant", got)
	}
	pair.Discs[0].Optional = true
	if err := ValidateLocal(c); err == nil || !strings.Contains(err.Error(), "required slot") {
		t.Fatal("accepted all-optional variant", err)
	}
}
