package catalogmodel

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	cy "rommeta/internal/catalogyaml"
)

func TestMigrateSourcesPreservesScopedEvidence(t *testing.T) {
	raw := `title: Orbit
default_release: retail
releases: {retail: {}, plus: {}}
sources:
  openvgdb:
    checked: true
    matches:
      - title: Shared
        region: Global
        release: retail
        releases:
          - release: retail
            region: US
            openvgdb_rom: {serial: "0008", nested: [a, b]}
            media: {cover: [{url: "https://example.invalid/art"}]}
          - release: plus
            region: JP
            release_date: "1986"
          - {release: plus, region: JP, release_date: "1986"}
      - {release: plus, releases: [retail, plus, retail], rank: 7}
      - {title: Game}
  empty: {status: missing}
`
	old := legacyCard(t, raw, "")
	sources, err := MigrateSources(old)
	if err != nil {
		t.Fatal(err)
	}
	src := sources["openvgdb"]
	m := src.Matches
	if len(m) != 4 || src.Extra["checked"].Value != "true" || sources["empty"].Extra["status"].Value != "missing" {
		t.Fatal(sources)
	}
	if !slices.Equal(m[2].Targets, []Target{{Edition: "base", Release: "plus"}, {Edition: "base", Release: "retail"}}) || m[2].Extra["rank"].Value != "7" || m[3].Targets != nil {
		t.Fatal(m)
	}
	for i, key := range []string{"retail", "plus"} {
		if !slices.Equal(m[i].Targets, []Target{{Edition: "base", Release: key}}) || m[i].Extra["region"].Value != "Global" || len(m[i].Extra) != 2 || m[i].TargetEvidence["region"].Value != []string{"US", "JP"}[i] {
			t.Fatal(m[i])
		}
	}
	// Exercise the real preview, including re-encoding, re-reading and the
	// edition-specific projection used by enrichment and export.
	next, err := PreviewV2(old, []EditionPlacement{{From: old.Folder, Game: old.Folder, Edition: "new", Releases: []string{"plus"}}})
	if err != nil {
		t.Fatal(err)
	}
	for i, ed := range []string{"base", "new"} {
		root, err := Projection(next, ed, "")
		if err != nil {
			t.Fatal(err)
		}
		provider := cy.Value(cy.Value(root, "sources"), "openvgdb")
		matches := cy.Value(provider, "matches")
		if matches == nil || len(matches.Content) != 3 {
			t.Fatal(provider)
		}
		obs := matches.Content[0]
		key := []string{"retail", "plus"}[i]
		if !cy.MatchIncludesRelease(obs, key) || cy.MatchIncludesRelease(obs, "unrelated") || cy.Scalar(cy.Value(obs, "region")) != "Global" || cy.Value(obs, "target_evidence") != nil {
			t.Fatal(obs)
		}
		list := cy.Value(obs, "releases")
		if list == nil || len(list.Content) != 1 {
			t.Fatal(obs)
		}
		child := list.Content[0]
		if cy.Scalar(cy.Value(child, "release")) != key || cy.Scalar(cy.Value(child, "region")) != []string{"US", "JP"}[i] {
			t.Fatal(child)
		}
		if i == 0 {
			serial := cy.Value(cy.Value(child, "openvgdb_rom"), "serial")
			if serial == nil || serial.Tag != "!!str" || serial.Value != "0008" || cy.Value(child, "media") == nil {
				t.Fatal(child)
			}
		} else if cy.Value(child, "media") != nil || cy.Scalar(cy.Value(child, "release_date")) != "1986" {
			t.Fatal(child)
		}
		again, err := ProviderSource(ed, provider)
		if err != nil || len(again.Matches) != 3 || len(again.Matches[0].Targets) != 1 || again.Matches[0].TargetEvidence["region"].Value != []string{"US", "JP"}[i] {
			t.Fatal(err, again)
		}
	}
	before, _ := old.OriginalDocuments()
	if string(before) != raw || old.Game.Sources["openvgdb"].Matches[0].Extra["releases"].Kind != yaml.SequenceNode || old.Game.Sources["openvgdb"].Matches[0].Targets[1].Edition != "base" {
		t.Fatal("modified original card")
	}
}

func TestMigrateSourcesRefusesInvalidScopes(t *testing.T) {
	for _, scope := range []string{
		"releases: []", "releases: [a, missing]", "releases: [null, a]", "releases: [a, {region: US}]", "release: {release: a}",
		"releases: [{release: a, code: one}, {release: a, code: two}]",
		"releases: [{release: a, code: 123}, {release: a, code: '123'}]",
		"targets: [{edition: base}]", "target_evidence: {foo: true}",
	} {
		c := legacyCard(t, "title: Orbit\nreleases: {a: {}}\nsources: {manual: {matches: [{"+scope+"}]}}\n", "")
		if _, err := MigrateSources(c); err == nil || !strings.Contains(err.Error(), "sources.manual.matches[0]") {
			t.Fatal(scope, err)
		}
	}
	for _, scope := range []string{"", "targets: [{edition: base}]", "targets: [{edition: base, release: a}, {edition: base, release: b}]"} {
		raw := "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {a: {}, b: {}}}}\nsources:\n  provider:\n    matches:\n      - target_evidence: {region: JP}\n        " + scope + "\n"
		if _, err := Decode("Orbit", []byte(raw), nil); err == nil || !strings.Contains(err.Error(), "target_evidence") {
			t.Fatal(scope, err)
		}
	}
}

func TestProviderSourceRejectsInvalidScopes(t *testing.T) {
	for _, scope := range []string{
		"release: a, releases: [b]", "release: a, releases: []", "releases: a",
		"releases: [a, {release: b, region: JP, region: US}]", "targets: []",
	} {
		doc, err := cy.Parse([]byte("matches: [{" + scope + "}]"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ProviderSource("base", doc.Root()); err == nil {
			t.Fatal(scope)
		}
	}
}

func TestMigrateSourceCompanionAndSharedDisc(t *testing.T) {
	c := legacyCard(t, `title: Extras
releases: {bonus: {}, retail: {}}
default_release: retail
sources:
  provider:
    matches: [{releases: [{release: bonus, custom: "data"}]}]
`, "")
	resolveLegacyCompanion(c, "bonus")
	s, err := MigrateSources(c)
	if err != nil {
		t.Fatal(err)
	}
	m := s["provider"].Matches[0]
	if !slices.Equal(m.Targets, []Target{{Disc: "bonus"}}) || m.TargetEvidence["custom"].Value != "data" {
		t.Fatal(m)
	}
	c = validationFixture()
	m.Targets[0].Disc = "intro"
	c.Game.Editions["main"].Releases["eu"].Sources = s
	if err := ValidateLocal(c); err != nil {
		t.Fatal(err)
	}
	root, err := Projection(c, "main", "")
	if err != nil {
		t.Fatal(err)
	}
	p := cy.Value(cy.Value(root, "sources"), "provider")
	obs := cy.Value(p, "matches")
	if obs == nil || len(obs.Content) != 1 || cy.Scalar(cy.Value(obs.Content[0], "release")) != "eu" {
		t.Fatal(p)
	}
	raw, err := yaml.Marshal(obs)
	if err != nil || !bytes.Contains(raw, []byte("custom: \"data\"")) {
		t.Fatal(string(raw), err)
	}
}
