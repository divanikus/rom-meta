package catalogapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/exporter"
)

func TestNativeSkippedSuggestionsAndProviderClaims(t *testing.T) {
	s, q, game, _ := lookupFixture(t)
	raw := `schema_version: 2
title: Demo
editions:
  base:
    sources: {igdb: {matches: [{igdb_id: 42}]}}
    releases:
      demo: {sources: {igdb: {matches: [{igdb_id: 42}]}}}
  plus: {releases: {demo: {}}}
`
	fp := `schema_version: 2
items:
 - {edition: base, release: demo, file: {name: Example.gg}}
 - {edition: plus, release: demo, file: {name: Example.gg}}
`
	for name, body := range map[string]string{"game.yaml": raw, "fingerprints.yaml": fp} {
		if err := os.WriteFile(filepath.Join(game, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	q.GameBinding = true
	res := lookupRequest(s, "POST", "/v1/lookup", strings.Repeat("s", 32), q)
	var selection Selection
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &selection) != nil || len(selection.Inputs) != 0 || len(selection.Coverage.Skipped) != 1 || len(selection.Coverage.Skipped[0].Suggestions) != 2 {
		t.Fatal(res.Code, res.Body.String())
	}
	rival := filepath.Join(filepath.Dir(game), "Other")
	if err := os.Mkdir(rival, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rival, "game.yaml"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	ownership, err := collectProviderOwnership(context.Background(), filepath.Dir(filepath.Dir(filepath.Dir(game))), "v", []string{q.Platform})
	if err != nil {
		t.Fatal(err)
	}
	rows := ownership.Collisions[q.Platform]
	if len(rows) != 1 || rows[0].ID != 42 || len(rows[0].Direct) != 2 || rows[0].Owner != nil {
		t.Fatalf("claims: %+v", rows)
	}
}

func TestNativeSetWithoutFingerprintFile(t *testing.T) {
	s, q, game, _ := lookupFixture(t)
	raw := `schema_version: 2
title: Demo
editions:
  base:
    releases:
      pair:
        disc_set:
          discs: [{number: 1, disc: first}, {number: 2, disc: second}]
discs: {first: {}, second: {}}
`
	if err := os.WriteFile(filepath.Join(game, "game.yaml"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(game, "fingerprints.yaml")); err != nil {
		t.Fatal(err)
	}
	q.GameBinding = true
	q.Inputs = []exporter.ObservedInput{{ROM: "Demo", Outer: exporter.FileDigest{Size: 5}, Catalog: &exporter.CatalogObservation{Kind: "name-stat-v1", Directory: true, Files: []exporter.CatalogFile{{Name: "first.iso", Size: 2, MtimeNS: 1}, {Name: "second.iso", Size: 3, MtimeNS: 1}}}}}
	snap, err := s.lookup(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.selection.Inputs) != 1 {
		t.Fatal(snap.selection.Coverage)
	}
	r := snap.selection.Inputs[0].Record
	if r.Edition != "base" || r.MetadataRelease != "pair" || r.Release != "" || r.MatchedBy != "game-name" {
		t.Fatalf("set: %+v", r)
	}
	if err = os.WriteFile(filepath.Join(game, "fingerprints.yaml"), []byte("items: []"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = snap.checks[len(snap.checks)-1].verify(); err == nil {
		t.Fatal("unobserved fingerprint file appeared")
	}
}
