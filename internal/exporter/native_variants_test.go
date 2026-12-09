package exporter

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

func TestNativeVariantNamespacedAncestry(t *testing.T) {
	o, path, data := fixture(t)
	game := `schema_version: 2
title: Fighter
editions:
  main:
    default_release: other
    releases:
      other: {}
      Fan: {}
      Fixed: {}
variants:
  Fan: {kind: translation, title: Localized, languages: [ru], based_on: {edition: main, release: Fan}}
  Fixed: {kind: fix, based_on: {variant: Fan}}
`
	put(t, filepath.Join(path, "game.yaml"), []byte(game))
	put(t, filepath.Join(path, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n  - variant: Fixed\n    file: {name: Fixed.z64, size: %d, sha1: '%x'}\n", len(data), sha1.Sum(data))))
	put(t, filepath.Join(o.ROMRoot, "Fighter.z64"), data)
	p, err := Build(o)
	if err != nil || len(p.Records) != 1 {
		t.Fatal(err, p)
	}
	r := p.Records[0]
	if r.MatchedBy != "hash" || r.Edition != "main" || r.MetadataRelease != "Fan" || r.Variant != "Fixed" || r.Release != "" || r.VariantInfo == nil || !slices.Equal(r.VariantInfo.Chain, []string{"Fixed", "Fan"}) || !slices.Equal(r.VariantInfo.Languages, []string{"ru"}) {
		t.Fatalf("%+v", r)
	}
}
