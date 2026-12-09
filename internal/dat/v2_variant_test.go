package dat

import (
	"bytes"
	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"slices"
	"strings"
	"testing"
)

func reviewedVariantCard(t *testing.T) *catalogmodel.Card {
	t.Helper()
	c, err := catalogmodel.Decode("Orbit", []byte("schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {jp: {}}}}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func reviewedVariantRows(t *testing.T, text string) []V2VariantInput {
	t.Helper()
	var rows []V2VariantInput
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func variantBytes(t *testing.T, c *catalogmodel.Card) []byte {
	t.Helper()
	g, f, err := catalogmodel.EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	return append(g, f...)
}

func TestV2VariantCreationAndEnrichment(t *testing.T) {
	rows := reviewedVariantRows(t, `
- game: Orbit
  kind: translation
  file: {name: 'Orbit (Japan) [English v1.0].sfc'}
  author: Community
  languages: [en]
  based_on: {edition: base, release: jp}
- game: Orbit
  kind: hack
  name: Expert Mode
  based_on: {variant: 'Orbit (Japan) [English v1.0]'}
- game: Orbit
  key: my restoration
  kind: restoration
  name: Descriptive Title
`)
	c := reviewedVariantCard(t)
	cards := []*catalogmodel.Card{c}
	if err := attachV2Variants(cards, rows); err != nil {
		t.Fatal(err)
	}
	const key = "Orbit (Japan) [English v1.0]"
	v := c.Game.Variants[key]
	if len(c.Game.Variants) != 3 || v == nil || v.Extra["author"].Value != "Community" || v.BasedOn.Release != "jp" || c.Game.Variants["Expert Mode"].BasedOn.Variant != key || c.Game.Variants["my restoration"].BasedOn != nil {
		t.Fatal(string(variantBytes(t, c)))
	}
	if len(c.Fingerprints.Items) != 1 || !c.Fingerprints.Items[0].FilenameHint() {
		t.Fatal("missing hint")
	}
	c.Fingerprints.Items[0].Extra["note"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "owner"}
	c.Fingerprints.Items[0].ID = "preserved"
	v.Title = "Owner title"
	rows[0].File = reviewedVariantRows(t, "- file: {name: 'Orbit (Japan) [English v1.0].sfc', size: 64, sha1: "+strings.Repeat("a", 40)+"}")[0].File
	if err := attachV2Variants(cards, rows); err != nil {
		t.Fatal(err)
	}
	f := c.Fingerprints.Items[0]
	if f.Variant != key || f.FilenameHint() || f.ID != "preserved" || f.Extra["note"].Value != "owner" || c.Game.Variants[key].Title != "Owner title" {
		t.Fatal(string(variantBytes(t, c)))
	}
	before := variantBytes(t, c)
	slices.Reverse(rows)
	if err := attachV2Variants(cards, rows); err != nil || !bytes.Equal(before, variantBytes(t, c)) {
		t.Fatal("non-idempotent refresh", err)
	}
}

func TestV2VariantCollisionPolicy(t *testing.T) {
	for _, tc := range []struct{ label, first, second, want string }{
		{"metadata", "version: '1'", "version: '2'", "English [1]"},
		{"strong", "file: {size: 64, sha1: " + strings.Repeat("a", 40) + "}", "file: {size: 64, sha1: " + strings.Repeat("b", 40) + "}", "English [aaaaaaaaaaaa]"},
		{"unresolved", "file: {name: x.rom}", "file: {name: y.rom}", ""},
		{"weak", "file: {name: x.rom}", "file: {size: 64, sha1: " + strings.Repeat("a", 40) + "}", ""},
		{"shared prefix", "file: {size: 64, sha1: " + strings.Repeat("a", 40) + "}", "file: {size: 64, sha1: " + strings.Repeat("a", 39) + "b}", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			const start = "- {game: Orbit, name: English, kind: translation, "
			rows := reviewedVariantRows(t, start+tc.first+"}\n"+start+tc.second+"}\n")
			var prior []byte
			for i := 0; i < 2; i++ {
				c := reviewedVariantCard(t)
				cards := []*catalogmodel.Card{c}
				err := attachV2Variants(cards, rows)
				if tc.want == "" {
					if err == nil {
						t.Fatal("unresolved collision accepted")
					}
					return
				}
				if err != nil || c.Game.Variants[tc.want] == nil || len(c.Game.Variants) != 2 {
					t.Fatal(err, c.Game.Variants)
				}
				out := variantBytes(t, c)
				if prior != nil && !bytes.Equal(prior, out) {
					t.Fatal("input order changed output")
				}
				if err := attachV2Variants(cards, rows); err != nil || !bytes.Equal(out, variantBytes(t, c)) {
					t.Fatal("unstable repeated import", err)
				}
				prior = out
				slices.Reverse(rows)
			}
		})
	}
}

func TestV2VariantNewGameOnlyAndExistingKey(t *testing.T) {
	rows := reviewedVariantRows(t, `
- {game: Quest, name: Hard Mode, kind: hack}
- game: Quest
  new_game_title: Quest
  key: translation-abc123
  kind: translation
  file: {name: translated.chd, kind: chd-combined-sha1, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
`)
	cards, err := ensureV2VariantCards(nil, rows)
	if err != nil {
		t.Fatal(err)
	}
	if err = attachV2Variants(cards, rows); err != nil {
		t.Fatal(err)
	}
	c := cards[0]
	if len(c.Game.Editions) != 0 || len(c.Game.Variants) != 2 || c.Game.Variants["translation-abc123"].BasedOn != nil {
		t.Fatal("invented base")
	}
	rows[1].Key = ""
	rows[1].Name = "Another title"
	rows[1].File["name"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "renamed.chd"}
	cards, err = ensureV2VariantCards(cards, rows)
	if err != nil || len(cards) != 1 {
		t.Fatal(err)
	}
	if err = attachV2Variants(cards, rows); err != nil {
		t.Fatal(err)
	}
	f := c.Fingerprints.Items[0].Extra["file"]
	if c.Game.Variants["Another title"] != nil || len(c.Fingerprints.Items) != 1 || catalogyaml.Scalar(catalogyaml.Value(&f, "name")) != "translated.chd" {
		t.Fatal("lost prior name or duplicated output")
	}
	hint := reviewedVariantRows(t, "- {game: Quest, key: translation-abc123, kind: translation, file: {name: translated.chd}}")
	before := variantBytes(t, c)
	if err := attachV2Variants(cards, hint); err != nil || !bytes.Equal(before, variantBytes(t, c)) {
		t.Fatal("downgrade on filename replay", err)
	}
}

func TestV2VariantReviewConflicts(t *testing.T) {
	for _, bad := range []string{
		"game: NotThere, key: fan, kind: hack",
		"game: ../outside, new_game_title: Bad, key: fan, kind: hack",
		"game: Orbit, key: ../outside, kind: hack",
		"game: Orbit, key: JP, kind: translation",
		"game: Orbit, kind: hack",
		"game: Orbit, name: fan",
		"game: Orbit, key: fan, kind: hack, based_on: {variant: fan}",
		"game: Orbit, key: fan, kind: hack, based_on: {edition: base, release: missing}",
		"game: Orbit, key: fan, kind: hack, file: {name: a.sfc, sha1: bad}",
		"game: Orbit, key: fan, kind: hack, file: {name: a.sfc, sha: bad}",
		"game: Orbit, key: fan, kind: hack, file: {name: a.sfc, size: 16, sha256: " + strings.Repeat("f", 64) + "}",
		"game: Orbit, key: fan, kind: hack, file: {name: a.sfc, size: 16, sha1: " + strings.Repeat("b", 40) + "}",
		"game: Orbit, key: new, kind: hack, file: {name: a.sfc, size: 16, sha1: " + strings.Repeat("a", 40) + "}",
	} {
		c := reviewedVariantCard(t)
		cards := []*catalogmodel.Card{c}
		before := reviewedVariantRows(t, "- {game: Orbit, key: fan, kind: hack, file: {name: a.sfc, size: 16, sha1: "+strings.Repeat("a", 40)+"}}")
		if err := attachV2Variants(cards, before); err != nil {
			t.Fatal(err)
		}
		rows := reviewedVariantRows(t, "- {"+bad+"}")
		cards, err := ensureV2VariantCards(cards, rows)
		if err == nil && attachV2Variants(cards, rows) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestV2VariantIncrementalCollisions(t *testing.T) {
	rows := reviewedVariantRows(t, `
- {game: Orbit, kind: translation, name: English, version: '1', file: {name: One.bin}}
- {game: Orbit, kind: translation, name: English, version: '2', file: {name: Two.bin}}
`)
	for _, batch := range []bool{true, false} {
		c := reviewedVariantCard(t)
		cards := []*catalogmodel.Card{c}
		if !batch {
			if err := attachV2Variants(cards, rows[:1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := attachV2Variants(cards, rows); err != nil {
			t.Fatal(err)
		}
		if !batch && c.Game.Variants["English"] == nil {
			t.Fatal("renamed an existing owner")
		}
		if c.Game.Variants["English [2]"] == nil {
			t.Fatal("missing qualified owner")
		}
		before := variantBytes(t, c)
		if err := attachV2Variants(cards, rows[1:]); err != nil || !bytes.Equal(variantBytes(t, c), before) {
			t.Fatal("partial refresh changed ownership", err)
		}
	}
}
