package exporter

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogyaml"
)

func TestDeferredDiscIsNotALaunchTarget(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed=%t", mixed), func(t *testing.T) {
			o, _, _ := fixture(t)
			o.Platform = "psx"
			card := addPlatform(t, o, "psx", "Demo", nil, "Demo.iso")
			held := []byte("unassigned second disc")
			game := `schema_version: 2
title: Demo
migration_review: {source: deferred-discs-v1, reasons: [unassigned]}
discs:
  extra: {hold: disc fragment without an accepted set, aliases: [Extra]}
`
			fps := fmt.Sprintf("schema_version: 2\nitems:\n  - {disc: extra, file: {name: Extra.iso, size: %d, sha1: '%x'}}\n", len(held), sha1.Sum(held))
			put(t, filepath.Join(o.ROMRoot, "Extra.iso"), held)
			if mixed {
				main := []byte("ordinary release")
				game += "editions: {base: {releases: {retail: {}}}}\n"
				fps += fmt.Sprintf("  - {edition: base, release: retail, file: {name: Main.iso, size: %d, sha1: '%x'}}\n", len(main), sha1.Sum(main))
				put(t, filepath.Join(o.ROMRoot, "Main.iso"), main)
			} else {
				game += "editions: {}\n"
			}
			put(t, filepath.Join(card, "game.yaml"), []byte(game))
			put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fps))
			if mixed {
				catalogfstest.Pack(t, filepath.Dir(card))
			}
			check := func(r Record) {
				t.Helper()
				if r.Status == "matched" || r.MatchedBy != "" || r.Release != "" || r.MetadataRelease != "" || r.Game != "" || len(r.Media) != 0 || len(r.Suggestions) != 0 {
					t.Fatalf("deferred disc became a launch target: %+v", r)
				}
			}
			p, err := Build(o)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Records) == 0 || len(p.Records) != p.Matched+1 || (mixed && p.Matched != 1) || (!mixed && p.Matched != 0) {
				t.Fatal(p.Records)
			}
			for _, r := range p.Records {
				if r.ROM == "Extra.iso" {
					check(r)
				} else if r.ROM != "Main.iso" || r.Release != "retail" || r.MatchedBy != "hash" {
					t.Fatal(r)
				}
			}
			obs, err := ObserveCatalogInput(o.ROMRoot, "Extra.iso")
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := NewLookupCatalog(o.DataRoot, "")
			if err != nil {
				t.Fatal(err)
			}
			resolver, err := catalog.Open(systems["psx"].Platform)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := resolver.ResolveBindings([]ObservedInput{obs}, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Records) != 1 {
				t.Fatal(plan.Records)
			}
			check(plan.Records[0])
		})
	}
}

func TestDeferredPhysicalDefaultDoesNotSelectAnotherRelease(t *testing.T) {
	o, path, _ := fixture(t)
	doc, err := catalogyaml.Parse([]byte(`schema_version: 2
title: Demo
migration_review: {source: deferred-discs-v1, reasons: [unassigned], default_release: extra}
discs:
  extra: {hold: disc fragment without an accepted set}
editions:
  base:
    releases:
      retail: {developer: Retail}
`))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := loadProfile(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "retail"} {
		preview, err := PreviewCatalog(t.Context(), o.DataRoot, path, doc.Root(), profile, key, "")
		if err != nil {
			t.Fatal(err)
		}
		if preview.Release != key || (preview.Fields["developer"].Value == "Retail") != (key != "") {
			t.Fatal(preview)
		}
		// Manual game-only bindings share the export projection with explicit releases.
		g := &game{native: true, path: path, root: doc.Root(), context: t.Context(), media: &mediaInventory{}}
		var r Record
		if err := attachFingerprintRecord(o.DataRoot, fingerprint{game: g, edition: "base", release: key}, &r, profile, ""); err != nil {
			t.Fatal(err)
		}
		if r.MetadataRelease != key || (r.Fields["developer"].Value == "Retail") != (key != "") {
			t.Fatal(r)
		}
	}
}
