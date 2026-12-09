package catalogmodel

import (
	"bytes"
	"maps"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
	cy "rommeta/internal/catalogyaml"
)

func discProjectionCard(t *testing.T) *Card {
	t.Helper()
	c, err := Decode("Orbit", []byte(`schema_version: 2
title: Orbit
default_edition: main
editions:
  main:
    default_release: set
    releases:
      set:
        disc_set:
          discs:
            - {number: 0, disc: intro}
            - {number: 1, disc: play, alternatives: [alt]}
      other:
        disc_set:
          discs:
            - {number: 1, disc: intro}
            - {number: 2, disc: bonus}
      single: {}
  plus:
    releases: {play: {}}
discs:
  intro: {regions: Japan, legacy_keys: [opening, main, single, "../outside", .hidden]}
  play: {regions: [Japan], legacy_keys: [data]}
  alt: {regions: [Japan], legacy_keys: [fan]}
  bonus: {regions: [USA]}
  patched: {regions: [Europe]}
  extra: {regions: [Europe]}
variants:
  fan: {kind: translation, based_on: {disc: intro}}
  child: {kind: fix, based_on: {variant: fan}}
  game: {kind: hack}
  retail: {kind: hack, based_on: {edition: main, release: set}}
  pair:
    kind: hack
    based_on: {disc: intro}
    disc_set:
      discs:
        - {number: 1, disc: patched}
        - {number: 2, disc: extra}
`), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDiscMediaOwnersStayWithSelectedTarget(t *testing.T) {
	c := discProjectionCard(t)
	intro := map[string]string{"intro": "intro", "opening": "intro"}
	for _, tc := range []struct {
		ed, release, variant string
		want                 map[string]string
	}{
		{"main", "set", "", map[string]string{"intro": "intro", "opening": "intro", "data": "play", "alt": "alt"}},
		{"main", "other", "", map[string]string{"intro": "intro", "opening": "intro", "bonus": "bonus"}},
		{"main", "single", "", nil},
		{"plus", "set", "", nil},
		{"", "", "fan", intro},
		{"", "", "child", intro},
		{"", "", "game", nil},
		{"", "", "pair", map[string]string{"patched": "patched", "extra": "extra"}},
		{"main", "", "retail", nil},
		{"main", "set", "child", nil},
		{"main", "", "child", nil},
	} {
		if got := c.Game.DiscMediaOwners(tc.ed, tc.release, tc.variant); !maps.Equal(got, tc.want) {
			t.Errorf("%s/%s/%s: %v, want %v", tc.ed, tc.release, tc.variant, got, tc.want)
		}
	}
	c.Game.Editions["main"].Releases["set"].DiscSet.Discs[1].Card = "Elsewhere"
	if got := c.Game.DiscMediaOwners("main", "set", ""); !maps.Equal(got, intro) {
		t.Fatal(got)
	}
}

func TestDisplaySetRegionsRequireUnanimousLocalEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Card, *Release)
		want []string
	}{
		{"agreed", func(*Card, *Release) {}, []string{"Japan"}},
		{"absent", func(c *Card, _ *Release) { delete(c.Game.Discs["play"].Extra, "regions") }, nil},
		{"missing alternative", func(c *Card, _ *Release) { delete(c.Game.Discs, "alt") }, nil},
		{"held", func(c *Card, _ *Release) { c.Game.Discs["alt"].Hold = "review" }, nil},
		{"foreign", func(_ *Card, r *Release) { r.DiscSet.Discs[1].Card = "Companion" }, nil},
		{"alternative disagrees", func(c *Card, _ *Release) { c.Game.Discs["alt"].Extra = c.Game.Discs["bonus"].Extra }, nil},
		{"malformed", func(c *Card, _ *Release) {
			var n yaml.Node
			if err := n.Encode([]any{"Japan", nil}); err != nil {
				t.Fatal(err)
			}
			c.Game.Discs["play"].Extra["regions"] = n
		}, nil},
		{"explicit", func(_ *Card, r *Release) { r.Regions = []string{"USA"} }, []string{"USA"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := discProjectionCard(t)
			r := c.Game.Editions["main"].Releases["set"]
			tc.edit(c, r)
			before := slices.Clone(r.Regions)
			root, err := DisplayProjection(c, "main", "")
			if err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string][]string{"set": tc.want, "other": nil, "single": nil} {
				if got := cy.Strings(cy.Value(cy.Value(cy.Value(root, "releases"), key), "regions")); !slices.Equal(got, want) {
					t.Fatalf("%s: %v, want %v", key, got, want)
				}
			}
			if !slices.Equal(before, r.Regions) {
				t.Fatal("display changed the release")
			}
			plain, err := Projection(c, "main", "")
			if err != nil || !slices.Equal(cy.Strings(cy.Value(cy.Value(cy.Value(plain, "releases"), "set"), "regions")), before) {
				t.Fatal("inferred regions escaped into provider view", err)
			}
		})
	}
}

func TestDisplayVariantSetRegions(t *testing.T) {
	c := discProjectionCard(t)
	check := func(key string, want []string) {
		t.Helper()
		root, err := DisplayProjection(c, "", key)
		if err != nil {
			t.Fatal(err)
		}
		if got := cy.Strings(cy.Value(cy.Value(cy.Value(root, "variants"), key), "regions")); !slices.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", key, got, want)
		}
	}
	check("game", nil)
	check("child", []string{"Japan"})
	check("pair", []string{"Europe"})
	c.Game.Discs["extra"].Extra = c.Game.Discs["intro"].Extra
	check("pair", nil)
	c.Game.Variants["pair"].Extra = Extras{"regions": c.Game.Discs["bonus"].Extra["regions"]}
	check("pair", []string{"USA"})
	if c.Game.Variants["child"].Extra != nil || c.Game.Variants["fan"].Extra != nil {
		t.Fatal("display rewrote ancestry")
	}
}

func TestDisplayVariantDiscFallbackPreservesClaims(t *testing.T) {
	c, err := PreviewV2(legacyCard(t, `title: Orbit
default_release: first
releases:
  first: {regions: [Japan], developer: Local, authority: {source: redump, entry_id: "001"}}
  second: {regions: [Japan]}
disc_sets:
  pair:
    discs: [{number: 1, preferred: first}, {number: 2, preferred: second}]
variants:
  fan: {kind: translation, based_on: first}
  fix: {kind: hack, based_on: fan}
  game: {kind: translation}
sources:
  provider:
    matches:
      - {publisher: General}
      - {release: second, publisher: Sibling}
      - releases: [{release: first, publisher: Exact, signature: unsafe}]
        publisher: Shared
        descriptions: {en: Text}
        genres: [Adventure]
        players: "2"
        release_date: "1998-01-01"
        igdb_id: 12345
`, ""), nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := yaml.Marshal(c.Game)
	if err != nil {
		t.Fatal(err)
	}
	root, err := DisplayProjection(c, "", "fix")
	if err != nil {
		t.Fatal(err)
	}
	chain, base, _, err := SelectedVariants(root, "fix", true)
	if err != nil || !slices.Equal(chain, []string{"fix", "fan"}) || base != "" || cy.DefaultRelease(root) != "" || len(cy.Value(root, "releases").Content) != 0 {
		t.Fatal(chain, base, err)
	}
	matches := cy.Value(cy.Value(cy.Value(root, "sources"), "provider"), "matches")
	if matches == nil || len(matches.Content) != 2 || cy.Scalar(cy.Value(matches.Content[0], "publisher")) != "Exact" || cy.Scalar(cy.Value(matches.Content[1], "publisher")) != "General" || cy.Scalar(cy.Value(root, "developer")) != "Local" {
		t.Fatal(matches)
	}
	for _, field := range []string{"descriptions", "genres", "players", "release_date"} {
		if cy.Value(matches.Content[0], field) == nil {
			t.Error(field)
		}
	}
	raw, err := yaml.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Sibling", "igdb_id", "signature", "entry_id", "authority", "default_release"} {
		if bytes.Contains(raw, []byte(text)) {
			t.Fatal(text, string(raw))
		}
	}
	for _, key := range []string{"fix", "game"} {
		plain, err := Projection(c, "", key)
		if err != nil {
			t.Fatal(err)
		}
		if key == "game" {
			plain, err = DisplayProjection(c, "", key)
			if err != nil {
				t.Fatal(err)
			}
		}
		raw, err := yaml.Marshal(plain)
		if err != nil || bytes.Contains(raw, []byte("Exact")) || bytes.Contains(raw, []byte("Local")) {
			t.Fatal(string(raw), err)
		}
	}
	after, err := yaml.Marshal(c.Game)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("display changed the source evidence", err)
	}
}
