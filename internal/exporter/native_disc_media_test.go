package exporter

import (
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogyaml"
)

func TestNativeSetMediaStaysWithSelectedDiscs(t *testing.T) {
	o, path, _ := fixture(t)
	doc, err := catalogyaml.Parse([]byte(`schema_version: 2
title: Demo
default_edition: original
editions:
  original:
    default_release: pair
    releases:
      pair:
        disc_set:
          discs:
            - {number: 1, disc: front}
            - {number: 2, disc: back, alternatives: [alt]}
      single: {regions: [USA]}
  plus:
    releases:
      other:
        disc_set:
          discs:
            - {number: 1, disc: foreign}
            - {number: 2, disc: extra}
discs:
  front: {regions: [USA]}
  back: {regions: [USA]}
  alt: {regions: [USA], legacy_keys: [Pressing]}
  foreign: {regions: [USA]}
  extra: {regions: [USA]}
variants:
  mod: {kind: hack, based_on: {edition: original, release: pair}}
`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := loadProfile(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	rule := p.Selection.Media["cover"]
	rule.Scope, rule.Regions = "release", []string{"$release"}
	p.Selection.Media = map[string]Rule{"cover": rule}
	art := func(folder string) {
		put(t, filepath.Join(path, "media", folder, "box-front.usa.launchbox.png"), []byte("art"))
	}
	for _, f := range []string{"Pressing", "foreign", "unknown", "_fold", "mod/Pressing"} {
		art(f)
	}
	check := func(release, variant, want string) CatalogPreview {
		t.Helper()
		v, err := PreviewCatalogEdition(t.Context(), o.DataRoot, path, doc.Root(), p, "original", release, variant)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(v.Media["cover"].SourcePath, "/media/"+want+"box-front.usa.launchbox.png") {
			t.Fatalf("%s / %s: %+v", release, variant, v.Media)
		}
		return v
	}
	v := check("", "", "Pressing/")
	if !strings.Contains(strings.Join(v.MediaReasons["cover"].Details, " "), "disc alt") {
		t.Fatal(v.MediaReasons)
	}
	check("single", "", "")
	v = check("", "mod", "Pressing/")
	if v.Media["cover"].FromVariant != "" {
		t.Fatal("disc incorrectly credited to variant")
	}
	art("pair")
	check("pair", "", "pair/")
	art("mod")
	check("", "mod", "mod/")
}

func TestMigratedCompanionDisplay(t *testing.T) {
	o, path, _ := fixture(t)
	profile, err := loadProfile(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(path, "media", "side", "box-front.usa.launchbox.png"), []byte("art"))
	for _, key := range []string{"side", "other"} {
		doc, err := catalogyaml.Parse([]byte(`schema_version: 2
title: Companion
legacy_keys: [Example]
legacy_default_release: ` + key + `
editions: {}
discs:
  side: {legacy_keys: [side], regions: [USA]}
sources:
  launchbox:
    matches:
      - targets: [{disc: side}]
        developer: Makers
        id: "123"
`))
		if err != nil {
			t.Fatal(err)
		}
		p, err := PreviewCatalog(t.Context(), o.DataRoot, path, doc.Root(), profile, "", "")
		if err != nil {
			t.Fatal(err)
		}
		want := key == "side"
		if p.Release != "" || p.Edition != "" || p.Variant != "" || (p.Fields["developer"].Value == "Makers") != want || strings.Contains(p.Media["cover"].SourcePath, "/side/") != want {
			t.Fatal(p)
		}
	}
}
