package exporter

import (
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
)

const editionGame = `schema_version: 2
title: Fighter
default_edition: original
editions:
  original:
    releases:
      usa: {title: Original, regions: [USA]}
  plus:
    title: Ultimate Fighter
    releases:
      usa: {title: Ultimate Fighter, regions: [USA], legacy_keys: [OldPlus]}
variants:
  translated:
    kind: translation
    languages: [ru]
    title: Localized
    based_on: {edition: plus, release: usa}
sources:
  launchbox:
    matches:
      - targets: [{edition: original, release: usa}]
        developer: Wrong
      - targets: [{edition: plus, release: usa}]
        developer: Right
`

func TestNativeEditionProofAndOwnership(t *testing.T) {
	for _, mode := range []string{"loose", "packed", "variant"} {
		t.Run(mode, func(t *testing.T) {
			o, path, data := fixture(t)
			put(t, filepath.Join(path, "game.yaml"), []byte(editionGame))
			target := "edition: plus\n   release: usa"
			if mode == "variant" {
				target = "variant: translated"
			}
			put(t, filepath.Join(path, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n - %s\n   file: {name: Other.z64, size: %d, sha1: \"%x\"}\n - edition: original\n   release: usa\n   file: {name: Fighter.z64}\n", target, len(data), sha1.Sum(data))))
			put(t, filepath.Join(o.ROMRoot, "Fighter.z64"), data)
			const filename = "box-front.usa.launchbox.png"
			art, err := os.ReadFile(filepath.Join(path, "media", filename))
			if err != nil {
				t.Fatal(err)
			}
			for _, dir := range []string{"original", "plus", "OldPlus"} {
				put(t, filepath.Join(path, "media", dir, filename), art)
			}
			if mode == "packed" {
				catalogfstest.Pack(t, filepath.Dir(path))
			}
			for i := 0; i < 2; i++ {
				p, err := Build(o)
				if err != nil {
					t.Fatal(err)
				}
				if len(p.Records) != 1 {
					t.Fatal(p.Records)
				}
				r := p.Records[0]
				if r.MatchedBy != "hash" || r.Edition != "plus" || r.MetadataRelease != "usa" || r.Fields["developer"].Value != "Right" || !strings.Contains(r.Media["cover"].SourcePath, "/OldPlus/") {
					t.Fatalf("bad scoped selection: %+v media=%+v", r, r.Media)
				}
				if mode == "variant" && (r.Variant != "translated" || r.Release != "" || r.VariantInfo == nil || strings.Join(r.VariantInfo.Languages, ",") != "ru") {
					t.Fatalf("variant: %+v", r)
				}
			}
		})
	}
}

func TestNativeFilenameNeedsReview(t *testing.T) {
	for _, test := range []struct {
		name, extra string
		want        int
	}{
		{"duplicate", "", 2}, {"size", ", size: 2", 0}, {"conflict", ", size: 49, sha1: '0000000000000000000000000000000000000000'", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			o, path, data := fixture(t)
			put(t, filepath.Join(path, "game.yaml"), []byte(editionGame))
			file := fmt.Sprintf("{name: Hint.z64%s}", strings.ReplaceAll(test.extra, "size: 49", fmt.Sprintf("size: %d", len(data))))
			put(t, filepath.Join(path, "fingerprints.yaml"), []byte("schema_version: 2\nitems:\n - edition: plus\n   release: usa\n   file: "+file+"\n - variant: translated\n   file: "+strings.ReplaceAll(file, "00000000", "11111111")+"\n"))
			put(t, filepath.Join(o.ROMRoot, "Hint.z64"), data)
			p, err := Build(o)
			if err != nil {
				t.Fatal(err)
			}
			r := p.Records[0]
			if r.Status == "matched" || r.MatchedBy != "" || r.Release != "" || r.Game != "" || len(r.Suggestions) != test.want {
				t.Fatalf("unverified: %+v", r)
			}
			if test.want == 0 {
				return
			}
			a, err := ReadManualTarget(p, r.Suggestions[0].Game)
			if err != nil {
				t.Fatal(err)
			}
			choice := ManualMatch{Game: a.Game, GameRevision: a.GameRevision, Release: "usa"}
			if _, err = BindManual(p, r, choice); err == nil {
				t.Fatal("unqualified duplicate accepted")
			}
			choice.Edition = "plus"
			selected, err := BindManual(p, r, choice)
			if err != nil || selected.MatchedBy != "manual" || selected.Edition != "plus" || selected.Fields["developer"].Value != "Right" {
				t.Fatalf("manual: %+v %v", selected, err)
			}
		})
	}
}

func TestNativeDiscSetOneLaunch(t *testing.T) {
	o, _, _ := fixture(t)
	card := addPlatform(t, o, "psx", "Demo", []byte("test"), "Demo.chd")
	o.Platform = "psx"
	put(t, filepath.Join(card, "game.yaml"), []byte(`schema_version: 2
title: Demo
editions:
  original:
    releases:
      pair:
        disc_set:
          discs:
            - {number: 1, disc: one}
            - {number: 2, disc: two, alternatives: [alt]}
discs:
  one: {aliases: ['Demo (Disc I)']}
  two: {aliases: ['Demo (Disc II)']}
  alt: {aliases: ['Demo (Disc II) (Rev 1)']}
`))
	put(t, filepath.Join(card, "fingerprints.yaml"), []byte("schema_version: 2\nitems: []\n"))
	dir := filepath.Join(o.ROMRoot, "Demo.m3u")
	for _, file := range []string{"Demo (Disc I).chd", "Demo (Disc II).chd", "Demo (Disc II) (Rev 1).chd"} {
		put(t, filepath.Join(dir, file), []byte("test"))
	}
	for i, members := range []string{"Demo (Disc I).chd\nDemo (Disc II) (Rev 1).chd\n", "Demo (Disc II).chd\nDemo (Disc II) (Rev 1).chd\n", "Demo (Disc I).chd\n"} {
		put(t, filepath.Join(dir, "Demo.m3u"), []byte(members))
		p, err := Build(o)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Records) != 1 {
			t.Fatal(p.Records)
		}
		r := p.Records[0]
		if i == 0 && (r.MatchedBy != "playlist-name" || r.Edition != "original" || r.Release != "" || r.MetadataRelease != "pair" || len(r.Playlist) != 2) || i > 0 && r.Status == "matched" {
			t.Fatalf("case %d: %+v", i, r)
		}
	}
	for _, pair := range [][2]string{{"I", "II"}, {"A", "B"}, {"00", "01"}} {
		first := "Demo (Disc " + pair[0] + ").chd"
		second := "Demo (Disc " + pair[1] + ").chd"
		if sorted := orderedMembers([]string{second, first}); len(sorted) != 2 || sorted[0] != first {
			t.Fatalf("order %v: %v", pair, sorted)
		}
	}
}

func TestNativeSetProof(t *testing.T) {
	for _, variant := range []bool{false, true} {
		o, _, _ := fixture(t)
		card := addPlatform(t, o, "psx", "Demo", []byte("test"), "Demo.chd")
		o.Platform = "psx"
		dir := filepath.Join(o.ROMRoot, "Demo.m3u")
		game := "schema_version: 2\ntitle: Demo\neditions:\n  original:\n    releases:\n      pair:"
		if variant {
			game += " {}\nvariants:\n  Localized:\n    kind: translation\n    based_on: {edition: original, release: pair}\n    languages: [ru]"
		}
		space := "        "
		if variant {
			space = "    "
		}
		game += "\n" + space + "disc_set: {discs: [{number: 1, disc: one}, {number: 2, disc: two}]}\ndiscs: {one: {}, two: {}}\n"
		fps := "schema_version: 2\nitems:\n"
		playlist := ""
		for i, k := range []string{"one", "two"} {
			data := []byte("ISO" + k)
			name := k + ".iso"
			proof := fmt.Sprintf("size: %d, sha1: \"%x\"", len(data), sha1.Sum(data))
			if variant {
				data = syntheticCHD()
				data[84] = byte(i + 1)
				name = k + ".chd"
				proof = fmt.Sprintf("kind: chd-combined-sha1, sha1: \"%x\"", data[84:104])
			}
			fps += fmt.Sprintf(" - {disc: %s, file: {name: %s, %s}}\n", k, name, proof)
			put(t, filepath.Join(dir, name), data)
			playlist += name + "\n"
		}
		put(t, filepath.Join(card, "game.yaml"), []byte(game))
		put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fps))
		put(t, filepath.Join(dir, "Demo.m3u"), []byte(playlist))
		plan, err := Build(o)
		if err != nil {
			t.Fatal(err)
		}
		r := plan.Records[0]
		if r.Status != "matched" || r.Edition != "original" || len(r.Playlist) != 2 || variant && (r.MatchedBy != "playlist-chd-header" || r.Variant != "Localized") || !variant && (r.MatchedBy != "playlist-hash" || r.Release != "pair") {
			t.Fatalf("set proof: %+v", r)
		}
		if !variant {
			put(t, filepath.Join(dir, "one.iso"), []byte("broken"))
			plan, err = Build(o)
			if err != nil || plan.Matched != 0 {
				t.Fatalf("mismatch downgraded: %+v %v", plan, err)
			}
		}
	}
}
