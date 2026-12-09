package catalogmodel

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
)

func TestNamesakeDiscMediaStaysWithStandaloneRelease(t *testing.T) {
	const doc = `schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    releases:
      game: {disc_set: {discs: [{number: 1, disc: game}]}}
  deluxe:
    releases:
      bundle: {disc_set: {discs: [{number: 1, disc: game}, {number: 2, disc: extra}]}}
discs:
  game: {legacy_keys: [game, physical]}
  extra: {}
`
	card, err := Decode("Orbit", []byte(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &card.Game
	if _, ok := g.ResolveTarget("game"); ok {
		t.Fatal("unqualified non-media reference must remain ambiguous")
	}
	if !g.MediaDirectories()["game"] || g.MediaOwners("base", "")["game"] != "game" ||
		!slices.Equal(g.MediaKeys("game"), []string{"game"}) {
		t.Fatal("standalone release lost its artwork")
	}
	if _, ok := g.MediaOwners("deluxe", "")["game"]; ok {
		t.Fatal("other edition inherited standalone artwork")
	}
	owners := g.DiscMediaOwners("deluxe", "bundle", "")
	if _, ok := owners["game"]; ok || owners["physical"] != "game" ||
		!slices.Equal(g.MediaKeys("physical"), []string{"physical"}) {
		t.Fatal("disc alias must not expose release artwork", owners)
	}
	for name, change := range map[string]func(*Game, *Disc){
		"different":   func(_ *Game, d *Disc) { d.Disc = "extra" },
		"optional":    func(_ *Game, d *Disc) { d.Optional = true },
		"foreign":     func(_ *Game, d *Disc) { d.Card = "Other" },
		"alternative": func(_ *Game, d *Disc) { d.Alternatives = []string{"extra"} },
		"held":        func(g *Game, _ *Disc) { g.Discs["game"].Hold = "review" },
		"other owner": func(g *Game, _ *Disc) { g.Editions["deluxe"].Releases["game"] = &Release{} },
		"other alias": func(g *Game, _ *Disc) { g.Discs["extra"].LegacyKeys = []string{"game"} },
		"variant":     func(g *Game, _ *Disc) { g.Variants = map[string]*Variant{"game": {}} },
		"multi": func(g *Game, _ *Disc) {
			set := g.Editions["base"].Releases["game"].DiscSet
			set.Discs = append(set.Discs, Disc{Number: 2, Disc: "extra"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Decode("Orbit", []byte(doc), nil)
			if err != nil {
				t.Fatal(err)
			}
			change(&c.Game, &c.Game.Editions["base"].Releases["game"].DiscSet.Discs[0])
			if c.Game.MediaDirectories()["game"] || len(c.Game.MediaKeys("game")) > 0 {
				t.Fatal("ambiguous artwork accepted")
			}
		})
	}
}

const portableGame = `schema_version: 2
title: Orbit
description: Shared
publisher: Team
default_edition: plus
x-card: {private_note: keep, labels: [one, two]}
editions:
  original:
    releases:
      europe:
        disc_set:
          boot: 1
          discs:
            - {number: 0, label: "00", role: opening, disc: opening}
            - {number: 1, label: "I", disc: game, alternatives: [alt]}
          inferred: {source: reviewed}
  plus:
    title: Orbit Plus
    description: Plus only
    default_release: usa
    sources:
      manual:
        matches: [{targets: [{edition: plus, release: usa}], title: Owner}]
    releases:
      usa:
        publisher: Studio
        regions: [USA]
        legacy_keys: [Orbit Plus (USA)]
        authority: {source: example, entry_name: Orbit Plus (USA), serial: '0001'}
discs:
  opening: {}
  game: {}
  alt: {}
variants:
  fan:
    kind: translation
    author: Community
    based_on: {edition: plus, release: usa}
    patch: {sha1: "1234567890123456789012345678901234567890"}
`
const portableFP = `schema_version: 2
items:
  - id: source
    edition: plus
    release: usa
    file: {size: 120, sha1: '1111111111111111111111111111111111111111'}
    evidence: {scope: file}
  - variant: fan
    file: {size: 122, sha1: '2222222222222222222222222222222222222222'}
  - disc: opening
    file: {name: opening.cue, size: 64, sha1: '3333333333333333333333333333333333333333'}
  - disc: opening
    file: {name: opening.bin, size: 456, sha1: '4444444444444444444444444444444444444444'}
`

func TestPortableDecodeAndDefaults(t *testing.T) {
	c, err := Decode("Orbit", []byte(portableGame), []byte(portableFP))
	if err != nil {
		t.Fatal(err)
	}
	if ed, r, ok := c.Default(); !ok || ed != "plus" || r != "usa" {
		t.Fatal(ed, r, ok)
	}
	for _, tc := range [][4]string{{"original", "europe", "title", "Orbit"}, {"plus", "usa", "title", "Orbit Plus"}, {"plus", "usa", "publisher", "Studio"}, {"plus", "usa", "description", "Plus only"}, {"original", "europe", "description", "Shared"}} {
		if value, ok := c.Game.Metadata(tc[0], tc[1], tc[2]); !ok || value != tc[3] {
			t.Fatal(tc, value, ok)
		}
	}
	if got := c.Game.MediaKeys("Orbit Plus (USA)"); !slices.Equal(got, []string{"usa", "Orbit Plus (USA)"}) {
		t.Fatal(got)
	}
	if key, ok := c.Game.ResolveTarget("Orbit Plus (USA)"); !ok || key != (Target{Edition: "plus", Release: "usa"}) {
		t.Fatal(key)
	}
	c.Game.DefaultEdition = ""
	if _, _, ok := c.Default(); ok {
		t.Fatal("ambiguous default")
	}
	r := c.Game.Editions["plus"].Releases["usa"]
	r.LegacyKeys = append(r.LegacyKeys, "../escape", "C:\\outside", "../")
	if len(c.Game.MediaKeys("usa")) != 2 {
		t.Fatal("unsafe media keys")
	}
}

func TestPortableDecodeRejectsMalformed(t *testing.T) {
	for _, tc := range [][2]string{
		{"schema_version: 2", "schema_version: 3"}, {"schema_version: 2", "schema_version: '2'"}, {"schema_version: 2", "schema_version: 2\nschema_version: 2"},
		{"schema_version: 2", ""}, {"title: Orbit\n", "title: Orbit\nreleases: {}\n"}, {"title: Orbit\n", "title: Orbit\ntitle: Other\n"},
		{"label: \"00\"", "label: 00"}, {"number: 0, ", ""}, {"number: 0", "number: null"}, {"disc: opening}", "disc: null}"}, {"based_on: {edition: plus, release: usa}", "based_on: null"},
		{"alt: {}", "alt: null"}, {"alt: {}", "alt: {authority: []}"}, {"targets: [{edition: plus, release: usa}]", "targets: []"},
		{"discs:\n  opening:", "entries:\n  opening:"}, {"publisher: Studio", "rom: {entry: cart}"},
		{"title: Orbit\n", "title: Orbit\n---\nother: doc\n"}, {"x-card:", "x-card: {a: 1, a: 2}\nother:"},
	} {
		data := strings.Replace(portableGame, tc[0], tc[1], 1)
		if data == portableGame {
			t.Fatal(tc)
		}
		if _, err := Decode("Orbit", []byte(data), nil); err == nil {
			t.Errorf("accepted %q => %q", tc[0], tc[1])
		}
	}
	for _, fp := range []string{"items: null", "schema_version: 1\nitems: []", "schema_version: 9\nitems: []", "items: [{release: cart}]", "items: [{entry: cart, variant: fan}]", "items: [{entry: nowhere}]"} {
		if _, err := Decode("Orbit", []byte(portableGame), []byte(fp)); err == nil {
			t.Errorf("accepted %s", fp)
		}
	}
	c, err := Decode("Orbit", []byte(portableGame), nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Game.SchemaVersion = 3
	if _, _, err = EncodeV2(c); err == nil {
		t.Fatal("encoded future schema")
	}
}

func placeCard(t *testing.T, platform, folder string, packed bool, game, fp []byte) {
	t.Helper()
	dir := filepath.Join(platform, folder)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"game.yaml": game}
	if fp != nil {
		files["fingerprints.yaml"] = fp
	}
	if !packed {
		for name, b := range files {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	if err := os.WriteFile(filepath.Join(platform, catalogfs.Marker), []byte(catalogfs.MarkerContent), 0644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, b := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.zip"), buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}

func physicalFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Windows directory enumeration may return a stale timestamp for a
		// just-created child. Query the path directly for both snapshots.
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		out[path] = fmt.Sprintf("%d %v", st.ModTime().UnixNano(), st.Mode())
		if !d.IsDir() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			out[path] += string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPortableRoundTrip(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprintf("packed=%v", packed), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "platforms", "Console")
			old := []byte("# user note\ntitle: Classic\nreleases:\n  Classic: {unknown: yes}\n")
			placeCard(t, dir, "Old", packed, old, nil)
			placeCard(t, dir, "Orbit", packed, []byte(portableGame), []byte(portableFP))
			before := physicalFiles(t, dir)
			cards, err := ReadPlatform(dir)
			if err != nil || len(cards) != 2 {
				t.Fatal(len(cards), err)
			}
			if after := physicalFiles(t, dir); !reflect.DeepEqual(before, after) {
				for key, b := range before {
					a := after[key]
					if a != b {
						t.Logf("diff %s %.42q -> %.42q lengths %d/%d", key, b, a, len(b), len(a))
					}
				}
				for key := range after {
					if _, ok := before[key]; !ok {
						t.Logf("created %s", key)
					}
				}
				t.Fatal("inspection changed platform")
			}
			if cards[0].Version != 1 || cards[1].Version != 2 {
				t.Fatal("version mismatch")
			}
			a, b := cards[0].OriginalDocuments()
			if string(a) != string(old) || b != nil {
				t.Fatal("legacy source lost")
			}
			if _, _, err = EncodeV2(cards[0]); err == nil {
				t.Fatal("implicit upgrade")
			}
			c := cards[1]
			a, b = c.OriginalDocuments()
			if string(a) != portableGame || string(b) != portableFP {
				t.Fatal("source mismatch")
			}
			a[0] = '!'
			c.Game.Editions["plus"].Title = "Retitled"
			game, fp, err := EncodeV2(c)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{"private_note: keep", "serial: '0001'", "source: reviewed", "author: Community", "patch:", "title: Owner"} {
				if !bytes.Contains(game, []byte(text)) {
					t.Fatalf("lost %s: %s", text, game)
				}
			}
			if !bytes.Contains(fp, []byte("scope: file")) {
				t.Fatal("lost evidence")
			}
			dest := filepath.Join(t.TempDir(), "platforms", "Other")
			placeCard(t, dest, "Retitled", !packed, game, fp)
			placeCard(t, dest, "New name", !packed, old, nil)
			again, err := ReadPlatform(dest)
			if err != nil || len(again) != 2 {
				t.Fatal(err)
			}
			one, two, err := EncodeV2(again[1])
			if err != nil || !bytes.Equal(one, game) || !bytes.Equal(two, fp) || again[1].Game.Editions["plus"].Title != "Retitled" {
				t.Fatal("unstable v2 roundtrip", err)
			}
			a, _ = c.OriginalDocuments()
			if string(a) != portableGame {
				t.Fatal("aliased bytes")
			}
		})
	}
}

func TestPortableCompanionCopy(t *testing.T) {
	owner := strings.Replace(portableGame, "disc: game, alternatives: [alt]", "card: Bonus, disc: bonus", 1)
	partner := "schema_version: 2\ntitle: Bonus\nlegacy_keys: [Bonus]\neditions: {}\ndiscs:\n  bonus: {}\n"
	for _, packed := range []bool{true, false} {
		source := filepath.Join(t.TempDir(), "platforms", "Demo")
		placeCard(t, source, "Owner", packed, []byte(owner), []byte(portableFP))
		placeCard(t, source, "Bonus", packed, []byte(partner), nil)
		media := filepath.Join(source, "Owner", "media", "Orbit Plus (USA)")
		if err := catalogfs.MkdirAll(media, 0755); err != nil {
			t.Fatal(err)
		}
		if err := catalogfs.WriteFile(filepath.Join(media, "box.png"), []byte("synthetic"), 0644); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(t.TempDir(), "platforms", "Demo")
		if err := os.CopyFS(dest, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(dest, "Bonus"), filepath.Join(dest, "Companion renamed")); err != nil {
			t.Fatal(err)
		}
		before := physicalFiles(t, dest)
		copied, err := catalogfs.ReadFile(filepath.Join(dest, "Owner", "media", "Orbit Plus (USA)", "box.png"))
		if err != nil || string(copied) != "synthetic" {
			t.Fatal("copied media missing", err)
		}
		cards, err := ReadPlatform(dest)
		if err != nil || len(cards) != 2 || !reflect.DeepEqual(before, physicalFiles(t, dest)) {
			t.Fatal("copy failed", err)
		}
		if err := os.Rename(filepath.Join(dest, "Companion renamed"), filepath.Join(filepath.Dir(dest), "Removed")); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadPlatform(dest); err == nil || !strings.Contains(err.Error(), "Bonus") {
			t.Fatal("missing dependency", err)
		}
	}
}

// No technical registry or artificial key is needed for a single image.
// A repeated local name is safe only when its edition travels with it.
func TestPortableDirectOwners(t *testing.T) {
	const game = `schema_version: 2
title: Sample
editions:
  original:
    releases:
      usa:
        authority: {source: example, entry_id: "0008"}
        legacy_keys: [Earlier name]
  expanded:
    releases:
      usa: {}
variants:
  translation:
    kind: translation
    based_on: {edition: original, release: usa}
`
	const fp = `items:
  - {edition: original, release: usa, file: {name: a.bin}}
  - {edition: expanded, release: usa, file: {name: b.bin}}
  - {edition: expanded, release: usa, file: {name: c.bin}}
`
	c, err := Decode("Sample", []byte(game), []byte(fp))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Game.ResolveTarget("usa"); ok || len(c.Game.MediaKeys("usa")) != 0 {
		t.Fatal("ambiguous media")
	}
	if got := c.Game.MediaKeys("Earlier name"); !slices.Equal(got, []string{"Earlier name"}) {
		t.Fatal(got)
	}
	if len(c.Game.Discs) != 0 || len(c.Fingerprints.Items) != 3 {
		t.Fatal("unexpected inventory")
	}
	original := c.Game.Editions["original"].Releases["usa"]
	if n := original.Authority["entry_id"]; n.Value != "0008" || n.Tag != "!!str" {
		t.Fatal(n)
	}
	a, b, err := EncodeV2(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"entries:", "discs:", "rom:", " id:", "\nid:", "entry:"} {
		if bytes.Contains(a, []byte(key)) || bytes.Contains(b, []byte(key)) {
			t.Fatalf("unexpected %s in %s %s", key, a, b)
		}
	}
	if !strings.Contains(string(b), "edition: expanded") || !strings.Contains(string(a), "entry_id: \"0008\"") {
		t.Fatal(string(a), string(b))
	}
	for _, target := range []string{"edition: original", "release: usa", "edition: original, release: unknown", "edition: original, release: usa, variant: translation", "edition: expanded, release: usa, disc: unknown", "edition: original, release: usa, entry: usa", "edition: original, release: usa, card: Other", "edition: missing, release: usa"} {
		if _, err := Decode("Sample", []byte(game), []byte("items: [{"+target+"}]")); err == nil {
			t.Errorf("accepted %q", target)
		}
	}
}

func TestPortableFingerprintDiscOwnership(t *testing.T) {
	for _, target := range []string{"edition: original, release: europe", "disc: missing", "disc: opening, variant: fan", "disc: opening, release: usa", "disc: opening, edition: plus", "disc: opening, card: Other"} {
		if _, err := Decode("Orbit", []byte(portableGame), []byte("items: [{"+target+"}]")); err == nil {
			t.Errorf("accepted %q", target)
		}
	}
	for _, doc := range []string{"title: Old\nreleases: {usa: {}}", "schema_version: 1\ntitle: Old\nreleases: {usa: {}}"} {
		for _, row := range []string{"edition: original, release: usa", "disc: usa"} {
			if _, err := Decode("Old", []byte(doc), []byte("items: [{"+row+"}]")); err == nil {
				t.Fatalf("downgraded %q", row)
			}
		}
	}
}

func TestReadPlatformUnderscoreCards(t *testing.T) {
	for _, packed := range []bool{false, true} {
		dir := t.TempDir()
		placeCard(t, dir, "_Orbit", packed, []byte(portableGame), nil)
		if err := os.Mkdir(filepath.Join(dir, "_service"), 0755); err != nil {
			t.Fatal(err)
		}
		cards, err := ReadPlatform(dir)
		if err != nil || len(cards) != 1 || cards[0].Folder != "_Orbit" {
			t.Fatalf("packed %t: cards %v, error %v", packed, cards, err)
		}
		placeCard(t, dir, "_Broken", packed, []byte("title: ["), nil)
		if _, err := ReadPlatform(dir); err == nil || !strings.Contains(err.Error(), "_Broken") {
			t.Fatalf("ignored malformed card: %v", err)
		}
	}
}
