package exporter

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestOptionalSetPlaylist(t *testing.T) {
	o, _, _ := fixture(t)
	o.Platform = "psx"
	card := addPlatform(t, o, "psx", "Demo", []byte("demo"), "Demo.iso")
	dir := filepath.Join(o.ROMRoot, "Demo.m3u")
	const game = `schema_version: 2
title: Demo
editions:
  original:
    releases:
      demo:
        disc_set:
          discs:
            - {number: 0, disc: game}
            - {number: 1, disc: bonus, role: video, optional: true, alternatives: [alt]}
            - {number: 2, disc: final}
discs: {game: {}, bonus: {}, alt: {}, final: {}}
`
	fps := "schema_version: 2\nitems:\n"
	for _, k := range []string{"game", "bonus", "alt", "final", "unknown"} {
		data := []byte("ISO " + k)
		put(t, filepath.Join(dir, k+".iso"), data)
		if k != "unknown" {
			fps += fmt.Sprintf(" - {disc: %s, file: {name: %s.iso, size: %d, sha1: '%x'}}\n", k, k, len(data), sha1.Sum(data))
		}
	}
	write := func(doc, files string) {
		put(t, filepath.Join(card, "game.yaml"), []byte(doc))
		put(t, filepath.Join(card, "fingerprints.yaml"), []byte(files))
	}
	read := func(names string, matched bool) Record {
		t.Helper()
		put(t, filepath.Join(dir, "Demo.m3u"), []byte(strings.ReplaceAll(names, " ", ".iso\n")+".iso\n"))
		plan, err := Build(o)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Records) != 1 {
			t.Fatal(plan.Records)
		}
		r := plan.Records[0]
		if matched && (r.MatchedBy != "playlist-hash" || r.Status != "matched" || r.Release != "demo" || r.DiscCoverage == nil || len(r.Playlist) != len(strings.Fields(names))) ||
			!matched && (r.Status != "ambiguous" || r.Release != "" || r.Game != "" || len(r.Playlist) != 0) {
			t.Fatalf("%s: %+v", names, r)
		}
		return r
	}
	write(game, fps)
	r := read("final game", true)
	c := r.DiscCoverage
	if len(c.Present) != 2 || c.Present[0].Number != 2 || c.Present[1].Number != 0 || len(c.Missing) != 1 || c.Missing[0] != (DiscPosition{Number: 1, Optional: true, Role: "video"}) || !strings.HasSuffix(r.Playlist[0].ROM, "final.iso") {
		t.Fatalf("reordered inputs or missing middle slot: %+v", c)
	}
	r = read("game alt final", true)
	if len(r.DiscCoverage.Missing) != 0 || r.DiscCoverage.Present[1].Disc != "alt" {
		t.Fatal(r.DiscCoverage)
	}
	for _, names := range []string{"game bonus alt final", "game unknown final", "game alt", "bonus game final", "alt"} {
		read(names, false)
	}
	put(t, filepath.Join(dir, "bonus.iso"), []byte("ISO bogus"))
	read("game bonus final", false)

	pair := strings.Replace(game, "            - {number: 2, disc: final}\n", "", 1)
	pair = strings.Replace(pair, ", final: {}", "", 1)
	pairFiles := fps[:strings.Index(fps, " - {disc: final")]
	write(pair, pairFiles)
	r = read("game", true)
	if len(r.DiscCoverage.Present) != 1 || r.DiscCoverage.Present[0].Number != 0 || len(r.DiscCoverage.Missing) != 1 {
		t.Fatal(r.DiscCoverage)
	}
	r = read("alt", false)
	if r.DiscCoverage == nil || len(r.DiscCoverage.Missing) != 1 || r.DiscCoverage.Missing[0].Optional {
		t.Fatal(r.DiscCoverage)
	}

	// A direct owner or another set with identical core media must stay ambiguous.
	other := strings.Replace(pair, "      demo:", "      single: {}\n      demo:", 1)
	data := []byte("ISO game")
	write(other, pairFiles+fmt.Sprintf(" - {edition: original, release: single, file: {name: single.iso, size: %d, sha1: '%x'}}\n", len(data), sha1.Sum(data)))
	read("game", false)
	write(strings.Replace(pair, "      demo:", "      second:\n        disc_set: {discs: [{number: 0, disc: game}, {number: 1, disc: bonus, optional: true}]}\n      demo:", 1), pairFiles)
	read("game", false)
	write(pair, "schema_version: 2\nitems: []\n")
	read("game", false)
}

func TestOptionalSetIndexVersion(t *testing.T) {
	dir := t.TempDir()
	open := func() *lookupDisk {
		d := openLookupDisk(dir, "example", "console")
		if d == nil {
			t.Fatal("missing test cache")
		}
		t.Cleanup(func() { d.db.Close() })
		return d
	}
	old := lookupRow{entry: lookupEntry{SchemaVersion: 5}}
	now := lookupRow{entry: lookupEntry{SchemaVersion: lookupSchemaVersion, Native: &nativeSummary{Owners: []nativeOwner{{Slots: []nativeSlot{{Number: 0}, {Number: 1, Optional: true, Role: "bonus"}}}}}}}
	if err := open().save(map[string]lookupRow{"old": old, "now": now}, nil); err != nil {
		t.Fatal(err)
	}
	rows := open().rows
	if _, ok := rows["old"]; ok || rows["now"].entry.Native == nil {
		t.Fatal(rows)
	}
	s := rows["now"].entry.Native.Owners[0].Slots[1]
	if s.Number != 1 || !s.Optional || s.Role != "bonus" {
		t.Fatal(s)
	}
}

func TestDiscHeaderAndContainerMustAgree(t *testing.T) {
	chd := syntheticCHD()
	chd[84] = 42
	h := nativeFile{Name: "game.chd", Proof: lookupFingerprint{Kind: "chd-combined-sha1", SHA1: fmt.Sprintf("%x", chd[84:104])}}
	p := nativeFile{Name: "game.chd", Proof: lookupFingerprint{Size: int64(len(chd)), SHA1: fmt.Sprintf("%x", sha1.Sum(chd))}}
	for _, files := range [][]nativeFile{{h, p}, {p, h}} {
		d := discEvidence{name: "renamed.chd", header: fmt.Sprintf("%x", chd[:124]), size: p.Proof.Size}
		if d.match(nil, files) != 2 {
			t.Fatal("header alone should retain its proof level")
		}
		d.payload = &PayloadProof{Size: p.Proof.Size, SHA1: p.Proof.SHA1}
		if d.match(nil, files) != 3 {
			t.Fatal("agreeing observations lost full proof")
		}
		d.payload.SHA1 = strings.Repeat("3", 40)
		if d.match(nil, files) != -1 {
			t.Fatal("container mismatch ignored")
		}
		d.payload.SHA1 = p.Proof.SHA1
		d.header = strings.Repeat("0", 248)
		if d.match(nil, files) != -1 {
			t.Fatal("header mismatch ignored")
		}
	}
}
