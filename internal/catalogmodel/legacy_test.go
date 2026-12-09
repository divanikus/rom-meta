package catalogmodel

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func legacyCard(t *testing.T, game, fp string) *Card {
	t.Helper()
	var raw []byte
	if fp != "" {
		raw = []byte(fp)
	}
	c, err := Decode("Example", []byte(game), raw)
	if err != nil {
		t.Fatal(err)
	}
	a, b := c.OriginalDocuments()
	if !bytes.Equal(a, []byte(game)) || !bytes.Equal(b, raw) || c.Version != 1 {
		t.Fatal("legacy input changed")
	}
	return c
}

func TestLegacyInventoryAndScope(t *testing.T) {
	game := `title: Orbit
default_release: Europe (Rev 1)
owner: {rating: 9}
releases:
  Europe (Rev 1):
    title: Europe
    regions: [EU]
    languages: [en]
    aliases: ["old.zip"]
    description: reviewed
    revision: "1"
    status: retail
    authority: {source: no-intro, entry_name: "Orbit (EU) (Rev 1)", serial: "0001"}
    dumps: [original]
  Orbit Plus: {title: Orbit Plus}
sources:
  example:
    custom: true
    matches:
      - {title: General}
      - {release: Europe (Rev 1), foo: 42}
      - {releases: []}
      - release: Europe (Rev 1)
        releases: [{release: Orbit Plus, region: JP}, Europe (Rev 1)]
`
	fp := `format_note: untouched
roms:
  - {id: retail.1, release: Europe (Rev 1), file: {kind: raw, name: main.bin}}
  - {id: retail.2, release: Europe (Rev 1), file: {name: extra.bin}}
`
	c := legacyCard(t, game, fp)
	g := c.Game
	e := g.Editions["base"]
	key := "Europe (Rev 1)"
	if len(g.Editions) != 1 || e == nil || e.DefaultRelease != key || g.DefaultEdition != "base" || len(e.Releases) != 2 || len(g.Discs) != 0 || len(c.Inventory) != 0 || len(c.Holds) != 1 {
		t.Fatal(g, e, c.Holds)
	}
	r := e.Releases[key]
	if r.Revision != "1" || r.Status != "retail" || r.Languages[0] != "en" || r.Regions[0] != "EU" {
		t.Fatal(r)
	}
	if desc, ok := g.Metadata("base", key, "description"); !ok || desc != "reviewed" {
		t.Fatal(desc)
	}
	if r.LegacyKeys[0] != key || r.Aliases[0] != "old.zip" || r.Authority["serial"].Value != "0001" || r.Extra["dumps"].Content[0].Value != "original" || g.Extra["owner"].Content[1].Value != "9" {
		t.Fatal(r)
	}
	src := g.Sources["example"]
	m := src.Matches
	if src.Extra["custom"].Value != "true" || len(m) != 4 || m[0].Scoped || len(m[1].Targets) != 1 || m[1].Targets[0].Edition != "base" || m[1].Targets[0].Release != key || m[1].Extra["foo"].Value != "42" || !m[2].Scoped || m[2].Targets == nil || len(m[2].Targets) != 0 || !slices.Equal(m[3].Targets, []Target{{Edition: "base", Release: key}, {Edition: "base", Release: "Orbit Plus"}}) {
		t.Fatal(src)
	}
	if len(c.Fingerprints.Items) != 2 || c.Fingerprints.Items[0].Edition != "base" || c.Fingerprints.Items[0].Release != key || c.Fingerprints.Items[1].Extra["file"].Content[1].Value != "extra.bin" || c.Fingerprints.Extra["format_note"].Value != "untouched" {
		t.Fatal(c.Fingerprints)
	}
}

func TestLegacyDiscOwnershipAndDefaults(t *testing.T) {
	const game = `schema_version: 1
title: Voyage
default_release: alt
releases:
  intro: {}
  one: {}
  alt: {}
  shared: {}
  beta: {authority: {entry_name: "Voyage (Beta) (Disk II)"}}
  CD: {tags: ["CD B"]}
  "Voyage (Disc 00)": {}
  standalone: {}
disc_sets:
  red:
    inference: {rule: owner-example}
    discs:
      - {number: 0, preferred: intro, role: opening, label: I, note: reviewed}
      - {number: 1, preferred: one, alternatives: [alt]}
      - {number: 2, preferred: shared}
  blue:
    boot: 2
    discs:
      - {number: 1, preferred: shared}
      - {number: 2, card: Companion, preferred: supplement, alternatives: [backup]}
`
	c := legacyCard(t, game, "")
	ed := c.Game.Editions["base"]
	if len(ed.Releases) != 3 || ed.DefaultRelease != "red" || len(c.Game.Discs) != 7 {
		t.Fatal(ed, c.Holds)
	}
	red := ed.Releases["red"].DiscSet
	if red.Boot != nil || red.Discs[0].Number != 0 || red.Discs[0].Role != "opening" || red.Discs[0].Label != "I" || red.Discs[0].Extra["note"].Value != "reviewed" || red.Discs[1].Alternatives[0] != "alt" || red.Extra["inference"].Content[1].Value != "owner-example" {
		t.Fatal(red)
	}
	blue := ed.Releases["blue"].DiscSet
	if *blue.Boot != 2 || blue.Discs[1].Card != "Companion" || blue.Discs[1].Disc != "supplement" || blue.Discs[1].Alternatives[0] != "backup" {
		t.Fatal(blue)
	}
	for _, key := range []string{"beta", "CD", "Voyage (Disc 00)"} {
		if c.Game.Discs[key].Hold == "" || ed.Releases[key] != nil {
			t.Fatal(key)
		}
	}
	for _, key := range []string{"shared", "beta", "missing", ""} {
		c := legacyCard(t, strings.Replace(game, "default_release: alt", "default_release: "+key, 1), "")
		if c.Game.DefaultEdition != "" || c.Game.Editions["base"].DefaultRelease != "" || !strings.Contains(strings.Join(c.Holds, " "), "default_release") {
			t.Fatal(key, c.Holds)
		}
	}
}

func TestLegacyIncompleteSetAndCollision(t *testing.T) {
	const header = `title: Split
releases: {a: {}, b: {}, c: {}, pair: {}}
disc_sets:
`
	const broken = `  broken:
    discs: [{number: 1, preferred: c}, {number: 3, preferred: b}]
`
	const pair = `  pair:
    discs: [{number: 1, preferred: a}, {number: 2, preferred: b}]
`
	for _, sets := range []string{broken + pair, pair + broken} {
		c := legacyCard(t, header+sets, "")
		if err := Validate([]*Card{c}); err != nil {
			t.Fatal(err)
		}
		ed := c.Game.Editions["base"]
		if ed.Releases["pair"] == nil || ed.Releases["pair"].DiscSet != nil || ed.Releases["pair (set 2)"].DiscSet == nil || len(ed.Releases) != 2 || c.Game.Discs["c"].Hold == "" || c.Game.Discs["b"].Hold != "" || len(c.Holds) != 2 || c.Game.DefaultEdition != "" {
			t.Fatal(ed, c.Holds)
		}
	}
}

func TestLegacyCompanionOnly(t *testing.T) {
	c := legacyCard(t, `title: Companion
releases: {supplement: {}, "Orbit (Disc II)": {}, game: {}}
`, "")
	owner, err := Decode("Owner", []byte(`title: Owner
releases: {intro: {}}
disc_sets:
  story:
    discs:
      - {number: 0, preferred: intro}
      - {number: 1, card: Example, preferred: supplement, alternatives: ["Orbit (Disc II)"]}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = resolveLegacyCompanions([]*Card{owner}); err == nil {
		t.Fatal("missing companion accepted")
	}
	for _, cards := range [][]*Card{{c, owner}, {owner, c}} {
		if err = resolveLegacyCompanions(cards); err != nil {
			t.Fatal(err)
		}
	}
	ed := c.Game.Editions["base"]
	if len(c.Game.Discs) != 2 || len(ed.Releases) != 1 || len(c.Holds) != 0 || ed.DefaultRelease != "game" || c.Game.Discs["Orbit (Disc II)"].Hold != "" {
		t.Fatal(c.Holds, ed)
	}
}

func TestLegacyVariantsAndFingerprints(t *testing.T) {
	const game = `title: Orbit
releases: {usa: {}}
variants:
  port: {kind: translation, languages: [en], based_on: usa, version: "1.0", patch: {sha1: patchhash}}
  revision: {kind: bugfix, based_on: port, group: Team}
  surprise: {kind: mod}
`
	c := legacyCard(t, game, `items:
  - {id: patched, variant: revision, file: {kind: chd-combined-sha1, sha1: "0123456789abcdef0123456789abcdef01234567"}}
  - {id: raw, release: usa, file: {name: "example.bin"}}
`)
	v := c.Game.Variants
	if len(v) != 3 || len(c.Game.Discs) != 0 || v["port"].BasedOn.Edition != "base" || v["port"].BasedOn.Release != "usa" || v["port"].Version != "1.0" || v["port"].Extra["patch"].Content[1].Value != "patchhash" || v["revision"].BasedOn.Variant != "port" || v["revision"].Extra["group"].Value != "Team" || v["surprise"].BasedOn != nil {
		t.Fatal(v)
	}
	if c.Fingerprints.Items[0].Variant != "revision" || c.Fingerprints.Items[1].Release != "usa" || c.Fingerprints.Items[1].Edition != "base" {
		t.Fatal(c.Fingerprints)
	}
	for _, bad := range []string{strings.Replace(game, "based_on: usa", "based_on: missing", 1), strings.Replace(game, "based_on: usa", "based_on: revision", 1), strings.Replace(game, "surprise:", "usa:", 1)} {
		if _, err := Decode("Example", []byte(bad), nil); err == nil {
			t.Fatal("bad variant accepted")
		}
	}
	const collision = `items:
  - {release: usa, file: {size: 13, sha1: "1234567890abcdef1234567890abcdef12345678"}}
  - {variant: port, file: {size: "13", sha1: "1234567890ABCDEF1234567890ABCDEF12345678"}}
`
	for _, bad := range []string{collision, "items: [{release: missing}]", "items: [{release: usa, variant: revision}]", "items: [{variant: revision, file: {name: weak}}]"} {
		if _, err := Decode("Example", []byte(game), []byte(bad)); err == nil {
			t.Fatal("bad fingerprint accepted", bad)
		}
	}
}

func TestLegacySpecialRecords(t *testing.T) {
	arcade := legacyCard(t, `title: Example
arcade: {platform: Arcade, kind: collection}
releases:
  parent: {authority: {source: mame}, mame: {hardware: Board, snapshot: v1}}
`, "")
	m := arcade.Game.Editions["base"].Releases["parent"]
	if m.MAME == nil || m.Authority["source"].Value != "mame" || m.MAME.Extra["hardware"].Value != "Board" {
		t.Fatal(m)
	}
	scumm := legacyCard(t, `title: Quest
scummvm: {id: "game:quest"}
releases: {Quest: {authority: {source: scummvm, entry_id: "game:quest"}}}
`, "")
	s := scumm.Game.Editions["base"].Releases["Quest"]
	if s.ScummVM == nil || s.Authority["entry_id"].Value != "game:quest" || s.ScummVM.Extra["id"].Value != "game:quest" {
		t.Fatal(s)
	}
}

func TestLegacyMissingScopesStayRestricted(t *testing.T) {
	c := legacyCard(t, `title: Signal
releases: {known: {}}
sources:
  local:
    matches:
      - {release: missing}
      - {releases: [{unparsed: old}]}
      - {release: null}
      - {release: missing, releases: [known]}
      - {title: whole}
`, "")
	m := c.Game.Sources["local"].Matches
	if len(c.Holds) != 4 || len(m) != 5 || m[0].Extra["release"].Value != "missing" || len(m[3].Targets) != 1 || m[3].Targets[0].Release != "known" || m[4].Scoped {
		t.Fatal(c.Holds, m)
	}
	for _, match := range m[:3] {
		if !match.Scoped || match.Targets == nil || len(match.Targets) != 0 {
			t.Fatal(match)
		}
	}
}

func TestLegacyDiscLabelsAreInventoryOnly(t *testing.T) {
	c := legacyCard(t, `title: Signal
releases:
  "Signal (Disc I)": {}
  "Signal [CD A]": {}
  "Signal (Disk 0)": {}
  "Signal (Opening Disc)": {}
  "Signal (Install Disc)": {}
  "Signal II": {}
`, "")
	if len(c.Game.Discs) != 5 || len(c.Holds) != 5 || len(c.Game.Editions["base"].Releases) != 1 || c.Game.Editions["base"].DefaultRelease != "Signal II" {
		t.Fatal(c.Holds)
	}
}

// A companion link on another card is sometimes the only evidence that a
// v1 release is a disc. All projected references must move together.
func TestLegacyCompanionRemapsOwners(t *testing.T) {
	const game = `title: Companion
releases:
  game: {}
  side: {aliases: [old], authority: {source: example, entry_id: "0004"}, custom: {side: data}}
variants:
  translated: {kind: translation, languages: [en], based_on: side}
sources:
  example:
    matches:
      - {releases: [side, game]}
`
	const fp = `items:
  - {release: side, file: {name: first.bin}}
  - {release: side, file: {name: second.bin}}
  - {release: game, file: {name: game.bin}}
`
	c := legacyCard(t, game, fp)
	owner, err := Decode("Owner", []byte(`title: Owner
releases: {one: {}}
disc_sets:
  both:
    discs:
      - {number: 1, preferred: one}
      - {number: 2, card: Example, preferred: side}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := []*Card{owner, c}
	if err := Validate(cards); err != nil {
		t.Fatal(err)
	}
	if c.Game.Discs["side"] != nil || c.Fingerprints.Items[0].Release != "side" {
		t.Fatal("validation mutated the legacy projection")
	}
	if err := resolveLegacyCompanions(cards); err != nil {
		t.Fatal(err)
	}
	d := c.Game.Discs["side"]
	if d == nil || d.Authority["entry_id"].Value != "0004" || d.Aliases[0] != "old" || d.Extra["custom"].Content[1].Value != "data" {
		t.Fatal(d)
	}
	for _, f := range c.Fingerprints.Items[:2] {
		if f.Disc != "side" || f.Edition != "" || f.Release != "" {
			t.Fatal(f)
		}
	}
	if f := c.Fingerprints.Items[2]; f.Edition != "base" || f.Release != "game" {
		t.Fatal(f)
	}
	b := c.Game.Variants["translated"].BasedOn
	if b.Disc != "side" || b.Edition != "" || b.Release != "" {
		t.Fatal(b)
	}
	m := c.Game.Sources["example"].Matches[0]
	if !slices.Equal(m.Targets, []Target{{Disc: "side"}, {Edition: "base", Release: "game"}}) || m.Extra["releases"].Content[0].Value != "side" {
		t.Fatal(m)
	}
	a, z := c.OriginalDocuments()
	if string(a) != game || string(z) != fp {
		t.Fatal("v1 input changed")
	}
}

func TestLegacyHeldInventoryAndDiscScopes(t *testing.T) {
	c := legacyCard(t, `title: Example
releases:
  "[BIOS] Boot": {authority: {source: example, entry_id: "0031"}}
  first: {}
  second: {}
disc_sets:
  pair:
    discs: [{number: 1, preferred: first}, {number: 2, preferred: second}]
sources:
  example:
    matches: [{releases: ["[BIOS] Boot", first]}]
variants:
  partial: {kind: mod, based_on: first}
`, `items:
  - {release: "[BIOS] Boot", file: {name: bios.bin}}
  - {release: first, file: {name: first.bin}}
`)
	const key = "[BIOS] Boot"
	if len(c.Inventory) != 1 || c.Inventory[key].Hold == "" || c.Inventory[key].Authority["entry_id"].Value != "0031" || len(c.Game.Discs) != 2 || len(c.Game.Editions["base"].Releases) != 1 {
		t.Fatal(c.Inventory, c.Game.Discs)
	}
	if legacyCompanion(c, key) != nil || c.Fingerprints.Items[0].Inventory != key || c.Fingerprints.Items[1].Disc != "first" || c.Game.Variants["partial"].BasedOn.Disc != "first" {
		t.Fatal(c.Fingerprints)
	}
	if m := c.Game.Sources["example"].Matches[0]; !slices.Equal(m.Targets, []Target{{Inventory: key}, {Disc: "first"}}) {
		t.Fatal(m)
	}
}
