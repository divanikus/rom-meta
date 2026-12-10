package romm

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"rommeta/internal/exporter"
)

func TestNativeMetadataOnlyProjection(t *testing.T) {
	game := []byte(`schema_version: 2
title: Example
editions:
  base:
    releases:
      Example (Europe): {}
  updated:
    title: Example Plus
    releases:
      Example Plus (USA): {}
      set-a:
        authority: {source: mame, entry_name: set_a}
        mame: {snapshot: sample}
sources:
  igdb:
    matches:
      - {targets: [{edition: updated, release: Example Plus (USA)}], igdb_id: 23}
`)
	r := exporter.Record{Game: "platforms/Example/Example", Edition: "updated", Release: "Example Plus (USA)", MetadataRelease: "Example Plus (USA)", Status: "matched", MatchedBy: "catalog-name", Size: 1}
	for _, tc := range []struct {
		name, key, snapshot string
		ok                  bool
	}{
		{"Example Plus (USA).zip", "Example Plus (USA)", "", true},
		{"Example (Europe).zip", "Example Plus (USA)", "", false},
		{"set_a.zip", "set-a", "sample", true},
		{"set-a.zip", "set-a", "sample", false},
		{"set_a.zip", "set-a", "other", false},
	} {
		r.ROM, r.Release, r.MetadataRelease, r.ArcadeSnapshot = tc.name, tc.key, tc.key, tc.snapshot
		r.Catalog = &exporter.CatalogObservation{Kind: "name-stat-v1", Files: []exporter.CatalogFile{{Name: tc.name, Size: 1, MtimeNS: 1}}}
		ev, _, err := ProjectSnapshot(r, game, nil, VerificationProof{}, nil)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if err == nil && (!emptyProof(ev.Verification) || tc.snapshot == "" && ev.Slots["igdb"].ID != 23) {
			t.Fatal(ev)
		}
	}
}

func TestNativeRegionalReleaseName(t *testing.T) {
	game := []byte(`schema_version: 2
title: Shared
editions:
  retail:
    releases:
      Contra III - The Alien Wars (USA): {title: Contra III - The Alien Wars, regions: [USA]}
      Example, The - Story (USA): {title: "Example, The - Story", regions: [USA]}
      Contra Spirits (Japan): {title: Contra Spirits, regions: [Japan]}
      Super Probotector - Alien Rebels (Europe): {title: Super Probotector - Alien Rebels, regions: [Europe]}
  rangers:
    releases:
      Mighty Morphin Power Rangers (USA): {title: Mighty Morphin Power Rangers, regions: [USA]}
      Power Rangers (Europe): {title: Power Rangers, regions: [Europe]}
`)
	for _, tc := range []struct{ edition, key, selected, want string }{
		{"retail", "Contra III - The Alien Wars (USA)", "Super Probotector", "Contra III: The Alien Wars"},
		{"retail", "Example, The - Story (USA)", "Other", "The Example: Story"},
		{"retail", "Contra Spirits (Japan)", "Contra III", "Contra Spirits"},
		{"retail", "Super Probotector - Alien Rebels (Europe)", "Super Probotector: Alien Rebels", "Super Probotector: Alien Rebels"},
		{"rangers", "Mighty Morphin Power Rangers (USA)", "Power Rangers", "Mighty Morphin Power Rangers"},
		{"rangers", "Power Rangers (Europe)", "Mighty Morphin Power Rangers", "Power Rangers"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			name := tc.key + ".zip"
			r := exporter.Record{ROM: name, Game: "platforms/SNES/Example", Edition: tc.edition, Release: tc.key, MetadataRelease: tc.key, Status: "matched", MatchedBy: "catalog-name", Size: 1,
				Fields:  map[string]exporter.Value{"title": {Value: tc.selected, Source: "igdb"}},
				Catalog: &exporter.CatalogObservation{Kind: "name-stat-v1", Files: []exporter.CatalogFile{{Name: name, Size: 1, MtimeNS: 1}}}}
			raw := func(s string) json.RawMessage { b, _ := json.Marshal(s); return b }
			for _, initial := range []string{"", name, tc.want} {
				before := map[string]json.RawMessage{"name": raw(initial), "fs_name": raw(name), "fs_name_no_tags": raw(tc.want)}
				for pass := 0; pass < 2; pass++ {
					_, form, err := ProjectSnapshot(r, game, nil, VerificationProof{}, before)
					if err != nil {
						t.Fatal(err)
					}
					if next, changed := form["name"]; changed {
						if pass == 1 || initial == tc.want {
							t.Fatalf("unnecessary name change: %q", next)
						}
						before["name"] = raw(next)
					}
					if got := rawString(before, "name"); got != tc.want {
						t.Fatalf("pass %d: got %q, want %q", pass+1, got, tc.want)
					}
				}
			}
			for _, before := range []map[string]json.RawMessage{
				{"name": raw("My title")},
				{"name": raw(name), "fs_name": raw(name), "locked_fields": json.RawMessage(`["name"]`)},
			} {
				_, form, err := ProjectSnapshot(r, game, nil, VerificationProof{}, before)
				if err != nil || form["name"] != "" {
					t.Fatalf("protected name: %v, %v", form, err)
				}
			}
			if got := r.Fields["title"].Value; got != tc.selected {
				t.Fatalf("source title mutated: %s", got)
			}
		})
	}
}

func TestNativeEditionAPISnapshot(t *testing.T) {
	for _, variant := range []bool{false, true} {
		root, roms := derivativeFixture(t)
		dir := filepath.Join(root, "platforms", "Sega - Game Gear", "Game")
		data := []byte("synthetic translated payload")
		game := `schema_version: 2
title: Common
editions:
  old: {releases: {usa: {}}}
  plus: {title: Original, releases: {usa: {title: Original}}}
variants:
  Fixed: {title: Patched, kind: translation, languages: [en], based_on: {edition: plus, release: usa}}
sources:
  igdb:
    matches:
      - {targets: [{edition: old, release: usa}], igdb_id: 10, developer: Wrong}
      - {targets: [{edition: plus, release: usa}], igdb_id: 20, developer: Right}
`
		target := "edition: plus\n   release: usa"
		if variant {
			target = "variant: Fixed"
		}
		fps := fmt.Sprintf("schema_version: 2\nitems:\n - %s\n   source: {kind: dat, name: No-Intro}\n   file: {name: synthetic.gg, size: %d, sha1: \"%x\"}\n - edition: old\n   release: usa\n   file: {name: synthetic.gg}\n", target, len(data), sha1.Sum(data))
		for name, s := range map[string]string{"game.yaml": game, "fingerprints.yaml": fps} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s := derivativeSelection(t, root, roms, "gamegear", "Sega - Game Gear", "translations/Completely renamed.gg", false)
		item := s.Inputs[0]
		r := item.Record
		if r.Edition != "plus" || r.MetadataRelease != "usa" {
			t.Fatal(r)
		}
		c := s.Cards[r.Game]
		p := item.Payload
		proof := VerificationProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}
		before := map[string]json.RawMessage{"name": json.RawMessage(`"Owner title"`), "locked_fields": json.RawMessage(`["name"]`)}
		ev, form, err := ProjectSnapshot(r, []byte(c.Game.YAML), []byte(c.Fingerprints.YAML), proof, before)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Slots["igdb"].ID != 20 || (ev.Derivative != nil) != variant || ev.Verification.Flags["nointro_match"] == variant || form["name"] != "Owner title" {
			t.Fatalf("evidence: %+v, form: %v", ev, form)
		}
		r.Edition = "old"
		if _, _, err = ProjectSnapshot(r, []byte(game), []byte(fps), proof, nil); err == nil {
			t.Fatal("cross-edition proof accepted")
		}
	}
}
