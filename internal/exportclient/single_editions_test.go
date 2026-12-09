package exportclient

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/exporter"
)

func TestSharedSingleDiscEditions(t *testing.T) {
	const card = `schema_version: 2
title: Orbit
default_edition: boxed
editions:
  base:
    releases:
      original:
        disc_set:
          discs: [{number: 1, disc: game}]
  boxed:
    releases:
      goty:
        disc_set:
          discs:
            - {number: 1, disc: game}
            - {number: 2, disc: installer}
discs:
  game: {regions: [USA]}
  installer: {}
`
	for _, tc := range []struct{ name, files, edition, release string }{
		{"single", "game.iso", "base", "original"},
		{"single CHD", "game.chd", "base", "original"},
		{"optional sibling", "game.iso", "base", "original"},
		{"complete", "game.iso installer.iso", "boxed", "goty"},
		{"installer alone", "installer.iso", "", ""},
		{"same name wrong hash", "game.iso", "", ""},
		{"two singletons", "game.iso", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, roms := t.TempDir(), t.TempDir()
			platform(t, root, "psx")
			dir := filepath.Join(root, "platforms", "psx", "Orbit")
			doc := card
			switch tc.name {
			case "optional sibling":
				doc = strings.Replace(doc, "disc: installer}", "disc: installer, optional: true}", 1)
			case "two singletons":
				doc = strings.Replace(doc, "      original:", "      duplicate: {disc_set: {discs: [{number: 1, disc: game}]}}\n      original:", 1)
			}
			put(t, filepath.Join(dir, "game.yaml"), []byte(doc))
			files := map[string][]byte{"game.iso": []byte("original"), "installer.iso": []byte("extras"), "game.chd": exportCHDBytes()}
			fp := "schema_version: 2\nitems:\n"
			for _, key := range []string{"game", "installer"} {
				b := files[key+".iso"]
				fp += fmt.Sprintf("  - {disc: %s, file: {name: %s.iso, size: %d, sha1: '%x'}}\n", key, key, len(b), sha1.Sum(b))
			}
			fp += fmt.Sprintf("  - {disc: game, file: {name: game.chd, kind: chd-combined-sha1, sha1: '%x'}}\n", files["game.chd"][84:104])
			put(t, filepath.Join(dir, "fingerprints.yaml"), []byte(fp))
			if tc.name == "same name wrong hash" {
				files["game.iso"] = []byte("altered!")
			}
			names := strings.Fields(tc.files)
			location := roms
			if len(names) > 1 {
				location = filepath.Join(roms, "Orbit.m3u")
				put(t, filepath.Join(location, "Orbit.m3u"), []byte(strings.Join(names, "\n")+"\n"))
			}
			for _, name := range names {
				put(t, filepath.Join(location, name), files[name])
			}
			srv := server(t, root, nil)
			assertLocalParity(t, root, roms, "psx", srv.URL)
			p, err := exporter.Build(exporter.Options{DataRoot: root, ROMRoot: roms, Platform: "psx", Out: filepath.Join(t.TempDir(), "check")})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Records) != 1 {
				t.Fatal(p.Records)
			}
			r := p.Records[0]
			xml, err := exporter.RenderGamelist(p)
			if err != nil {
				t.Fatal(err)
			}
			if r.Release != tc.release || r.Edition != tc.edition || (r.Status == "matched") != (tc.release != "") || bytes.Contains(xml, []byte("<game>")) != (tc.release != "") {
				t.Fatalf("binding: %+v", r)
			}
			if tc.release == "original" && (len(r.Playlist) != 0 || r.DiscCoverage == nil || len(r.DiscCoverage.Present) != 1 || len(r.DiscCoverage.Missing) != 0 || r.ROM != names[0]) {
				t.Fatalf("unexpected single: %+v", r)
			}
			if tc.name == "installer alone" && (r.DiscCoverage == nil || len(r.DiscCoverage.Missing) != 1 || r.DiscCoverage.Missing[0].Number != 1) {
				t.Fatalf("missing game: %+v", r)
			}
		})
	}
}
