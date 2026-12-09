package catalogcache

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogfstest"
)

func TestNativeCacheColdWarmAndDirect(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		dir := filepath.Join(root, "platforms", "Console", "Orbit")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		writeGameYAML(t, dir, `schema_version: 2
title: Orbit
default_edition: plus
editions:
  base:
    releases: {usa: {}}
  plus:
    title: Enhanced
    sources:
      sample:
        matches: [{title: Imported}]
    releases: {usa: {languages: [en]}}
variants:
  fan: {kind: translation, based_on: {edition: plus, release: usa}}
`)
		writeFingerprintsYAML(t, dir, "items: [{edition: plus, release: usa, file: {name: plus.bin}}, {variant: fan, file: {name: fan.bin}}]\n")
		if packed {
			catalogfstest.Pack(t, filepath.Dir(dir))
		}
		check := func(g Game) {
			t.Helper()
			if len(g.SourceStats) != 1 || g.SourceStats[0].MatchCount != 1 || g.DefaultEdition != "plus" || g.DefaultRelease != "usa" || g.SchemaVersion != 2 || len(g.Releases) != 2 || g.Releases[1].Edition != "plus" || g.Releases[1].Title != "Enhanced" ||
				len(g.Variants) != 1 || g.Variants[0].BasedOn != "plus / usa" || len(g.Fingerprints) != 2 || g.Fingerprints[0].Edition != "plus" || !g.Fingerprints[0].FilenameHint || !g.Fingerprints[1].FilenameHint {
				t.Fatalf("%+v", g)
			}
		}
		g, err := ReadGameBundle(root, "Console", "Orbit")
		if err != nil {
			t.Fatal(err)
		}
		check(g)
		for range 2 {
			games, _, err := ReadGames(root, nil)
			if err != nil || len(games) != 1 {
				t.Fatalf("%v %+v", err, games)
			}
			check(games[0])
		}
	}
}

func TestNativeCacheUpgradesVersionSeven(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console", "Orbit")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	writeGameYAML(t, dir, "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {usa: {}}}}\n")
	if _, _, err := ReadGames(root, nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", Path(root))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`ALTER TABLE catalog_games DROP COLUMN native_json;
 UPDATE catalog_games SET releases_json = 'null';
 UPDATE catalog_cache_meta SET schema_version=7;
 CREATE TABLE retained_snapshot(v INTEGER);
 INSERT INTO retained_snapshot VALUES(123);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	games, _, err := ReadGames(root, nil)
	if err != nil || len(games) != 1 || games[0].DefaultEdition != "base" || len(games[0].Releases) != 1 {
		t.Fatalf("%v %+v", err, games)
	}
	db, err = sql.Open("sqlite", Path(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err = db.QueryRow("SELECT v FROM retained_snapshot").Scan(&v); err != nil || v != 123 {
		t.Fatal(v, err)
	}
}
