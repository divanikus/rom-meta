package exportclient

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"rommeta/internal/exporter"
	"strings"
	"testing"
)

func TestRemoteAddonInventory(t *testing.T) {
	root, roms := t.TempDir(), t.TempDir()
	platform(t, root, "psx")
	dir := filepath.Join(root, "platforms", "psx")
	game := `schema_version: 3
title: Voices
addon_for: {card: Orbit}
default_edition: base
editions:
  base:
    default_release: first
    releases: {first: {}, second: {}, third: {}}
`
	put(t, filepath.Join(dir, "Voices", "game.yaml"), []byte(game))
	fps := "schema_version: 2\nitems:\n"
	for i, key := range []string{"first", "second", "third"} {
		data := []byte("synthetic voice data " + key)
		fps += fmt.Sprintf("  - {edition: base, release: %s, file: {name: 'Voices (Disc %d).iso', size: %d, sha1: '%x'}}\n", key, i+1, len(data), sha1.Sum(data))
		put(t, filepath.Join(roms, key+".iso"), data)
	}
	put(t, filepath.Join(dir, "Voices", "fingerprints.yaml"), []byte(fps))
	for _, linked := range []bool{false, true} {
		if linked {
			put(t, filepath.Join(dir, "Orbit", "game.yaml"), []byte("schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {jp: {}}}}\n"))
			put(t, filepath.Join(dir, "Orbit", "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems: [{edition: base, release: jp, file: {name: main.iso, size: 4, sha1: '%x'}}]\n", sha1.Sum([]byte("main")))))
			put(t, filepath.Join(roms, "main.iso"), []byte("main"))
		}
		srv := server(t, root, nil)
		assertLocalParity(t, root, roms, "psx", srv.URL)
		srv.Close()
		plan, err := exporter.Build(exporter.Options{DataRoot: root, ROMRoot: roms, Platform: "psx", Out: filepath.Join(t.TempDir(), "out")})
		if err != nil {
			t.Fatal(err)
		}
		if plan.Unsupported != 3 || (plan.Matched == 1) != linked {
			t.Fatal(plan.Records)
		}
		for _, r := range plan.Records {
			if r.ROM == "main.iso" {
				if r.Addon != nil || r.Release != "jp" {
					t.Fatal(r)
				}
				continue
			}
			if r.Status != "unsupported" || r.AddonFor != "Orbit" || r.Addon == nil || r.Addon.Card != "Voices" || r.Addon.Release != strings.TrimSuffix(r.ROM, ".iso") || r.Game != "" || r.Release != "" || len(r.Media) > 0 {
				t.Fatal(r)
			}
		}
		if _, err := exporter.ReadManualTarget(plan, "platforms/psx/Voices"); err == nil {
			t.Fatal("manual add-on game binding")
		}
	}
}
func TestRejectAddonLaunch(t *testing.T) {
	r := exporter.Record{ROM: "a.iso", Status: "matched", MatchedBy: "hash", Game: "platforms/psx/Voices", AddonFor: "Orbit"}
	if err := validateRecord(exporter.ExportInput{ROM: "a.iso", Kind: "payload"}, &r, "psx", nil); err == nil || !strings.Contains(err.Error(), "add-on") {
		t.Fatal(err)
	}
}
