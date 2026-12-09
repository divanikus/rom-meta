package catalogmodel

import (
	"bytes"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const addonExample = `schema_version: 3
title: Orbit Voices
addon_for: {card: Orbit}
default_edition: base
editions:
  base:
    default_release: first
    releases:
      first: {authority: {serial: "001"}}
      second: {}
      third: {}
custom: evidence
sources: {local: {addon_for: provider-evidence}}
`

func TestAddonPortableVolumes(t *testing.T) {
	const fp = `schema_version: 2
items:
  - {edition: base, release: first, file: {name: One.iso}}
  - {edition: base, release: second, file: {name: Two.iso}}
  - {edition: base, release: third, file: {name: Three.iso}}
`
	for _, register := range []string{fp, strings.TrimPrefix(fp, "schema_version: 2\n")} {
		card, err := Decode("Voices", []byte(addonExample), []byte(register))
		if err != nil {
			t.Fatal(err)
		}
		if err = Validate([]*Card{card}); err != nil {
			t.Fatal(err)
		}
		if unresolved := UnresolvedAddons([]*Card{card}); len(unresolved) != 1 || unresolved["Voices"] != "Orbit" {
			t.Fatal(unresolved)
		}
		game, files, err := EncodeV2(card)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(game, []byte("schema_version: 3")) || bytes.Contains(files, []byte("schema_version: 3")) {
			t.Fatal(string(game), string(files))
		}
		out, err := Decode(card.Folder, game, files)
		if err != nil {
			t.Fatal(err)
		}
		if out.Version != 2 || out.Game.SchemaVersion != 3 || out.Game.AddonFor.Card != "Orbit" || out.Game.Extra["custom"].Value != "evidence" || out.Game.Sources["local"].Extra["addon_for"].Value != "provider-evidence" || len(out.Game.Editions["base"].Releases) != 3 {
			t.Fatal(out.Game)
		}
		if ed, r, ok := out.Default(); !ok || ed != "base" || r != "first" {
			t.Fatal(ed, r, ok)
		}
		if len(out.Fingerprints.Items) != 3 || out.Fingerprints.Items[1].Release != "second" || out.Fingerprints.Items[1].Edition != "base" {
			t.Fatal(out.Fingerprints)
		}
		parent := validationFixture()
		for _, pair := range [][]*Card{{out, parent}, {parent, out}} {
			if err := Validate(pair); err != nil {
				t.Fatal(err)
			}
			if unresolved := UnresolvedAddons(pair); len(unresolved) != 0 {
				t.Fatal(unresolved)
			}
		}
		parent.Folder = "Renamed"
		parent.Game.LegacyKeys = []string{"Orbit"}
		if unresolved := UnresolvedAddons([]*Card{parent, out}); unresolved["Voices"] != "Orbit" {
			t.Fatalf("resolved alias: %v", unresolved)
		}
	}
}

func TestAddonMalformedLinks(t *testing.T) {
	for _, link := range []string{"{}", "null", "Orbit", "{card: 123}", "{card: Voices}", "{card: '../Orbit'}", "{card: 'D:\\Orbit'}", "{card: .hidden}", "{card: Orbit, edition: base}", "{card: Orbit, card: Other}"} {
		if _, err := Decode("Voices", []byte(strings.Replace(addonExample, "{card: Orbit}", link, 1)), nil); err == nil {
			t.Errorf("accepted %q", link)
		}
	}
	if _, err := Decode("Voices", []byte(strings.Replace(addonExample, "second: {}", "second: {addon_for: {card: Other}}", 1)), nil); err == nil {
		t.Fatal("release-level link accepted")
	}
	if _, err := Decode("Voices", []byte(addonExample), []byte("schema_version: 3\nitems: []")); err == nil {
		t.Fatal("accepted add-on discriminator in register")
	}
	plain := validationFixture()
	plain.Game.Extra = Extras{"addon_for": yaml.Node{Kind: yaml.MappingNode}}
	if _, _, err := EncodeV2(plain); err == nil {
		t.Fatal("extension reinterpreted as add-on")
	}
	plain.Game.Extra = nil
	plain.Game.AddonFor = &AddonFor{Card: "Other"}
	if _, _, err := EncodeV2(plain); err == nil {
		t.Fatal("unsafe add-on emitted")
	}
	plain.Game.SchemaVersion = 3
	plain.Game.AddonFor = nil
	if _, _, err := EncodeV2(plain); err == nil {
		t.Fatal("unsafe add-on demotion")
	}
}

func TestAddonGraph(t *testing.T) {
	a, b := validationFixture(), validationFixture()
	b.Folder = "Voices"
	b.Game.SchemaVersion = 3
	b.Game.AddonFor = &AddonFor{Card: "Orbit"}
	pair := []*Card{a, b}
	a.Game.SchemaVersion = 3
	for _, target := range []string{"Other", "Voices"} {
		a.Game.AddonFor = &AddonFor{Card: target}
		if err := Validate(pair); err == nil {
			t.Fatal("chain or cycle", target)
		}
	}
	a.Game.SchemaVersion = 2
	a.Game.AddonFor = nil
	b.Game.LegacyKeys = []string{"OldVoices"}
	for _, link := range []struct {
		source *Card
		target string
	}{{a, "Voices"}, {a, "OldVoices"}, {b, "Orbit"}} {
		slot := &link.source.Game.Editions["main"].Releases["eu"].DiscSet.Discs[1]
		slot.Card = link.target
		if err := Validate(pair); err == nil || !strings.Contains(err.Error(), "addon_for") {
			t.Fatalf("companion bypass %q: %v", link.target, err)
		}
		slot.Card = ""
	}
}
