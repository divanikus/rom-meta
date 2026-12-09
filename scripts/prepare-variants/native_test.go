package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"strings"
	"testing"
)

func nativeFixture(t *testing.T) (options, manifest, string) {
	t.Helper()
	o, m, game := testFixture(t)
	g := []byte("# owner\nschema_version: 2\ntitle: Original\neditions:\n  base:\n    releases:\n      'Original (Japan)': {}\n  plus:\n    releases:\n      'Original (Japan)': {}\nmanual: {note: keep}\n")
	fp := []byte("schema_version: 2\nitems:\n - {edition: base, release: 'Original (Japan)', file: {name: original.nes, size: 17, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}}\n - {edition: plus,release: 'Original (Japan)', file: {name: other.nes}}\n")
	put(t, filepath.Join(game, "game.yaml"), g)
	put(t, filepath.Join(game, "fingerprints.yaml"), fp)
	for _, n := range []string{"_platform.yaml", "_catalog.yaml"} {
		put(t, filepath.Join(filepath.Dir(game), n), []byte("schema_version: 2\nname: "+m.Entries[0].Platform+"\n"))
	}
	m.Entries[0].Expected = map[string]string{"game.yaml": digest(g), "fingerprints.yaml": digest(fp)}
	saveLinks(t, o, m)
	return o, m, game
}

func TestNativeVariantPortableCard(t *testing.T) {
	o, m, game := nativeFixture(t)
	for _, p := range []string{filepath.Join(game, "fingerprints.yaml"), filepath.Join(filepath.Dir(game), "_platform.yaml"), filepath.Join(filepath.Dir(game), "_catalog.yaml")} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	e := &m.Entries[0]
	e.Expected["fingerprints.yaml"] = ""
	e.Variant.Edition = "base"
	if err := nativeKeys(o, &m); err != nil {
		t.Fatal(err)
	}
	if e.Variant.Key == "" || strings.Contains(e.Variant.Key, e.File.SHA1) {
		t.Fatalf("expected readable variant key, got %q", e.Variant.Key)
	}
	saveLinks(t, o, m)
	o.Apply = true
	r, err := run(o)
	if err != nil {
		t.Fatalf("apply: %v / %+v", err, r)
	}
	cards, err := cm.ReadNativePlatform(filepath.Join(o.Out, "platforms", e.Platform))
	if err != nil || len(cards) != 1 || len(cards[0].Fingerprints.Items) != 1 || cards[0].Fingerprints.Items[0].Variant != e.Variant.Key {
		t.Fatalf("unexpected native cards: %+v / %v", cards, err)
	}
	put(t, filepath.Join(game, "fingerprints.yaml"), []byte("schema_version: 2\nitems: []\n"))
	if _, err := run(o); err == nil {
		t.Fatal("unexpected fingerprint document ignored")
	}
}

func TestNativeVariantBases(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint("packed-", packed), func(t *testing.T) {
			o, m, game := nativeFixture(t)
			if packed {
				catalogfstest.Pack(t, filepath.Dir(game))
			}
			before := tree(t, o.Catalog)
			if r, err := run(o); err == nil || !strings.Contains(fmt.Sprint(r.Errors), "exactly one owner") {
				t.Fatalf("unqualified base: %v, %v", r, err)
			}
			e := &m.Entries[0]
			e.Variant.Edition = "plus"
			e.Evidence.Relationship = "source-base-hash"
			e.Evidence.Links[0]["base"] = map[string]any{"sha1": strings.Repeat("a", 40)}
			saveLinks(t, o, m)
			if _, err := run(o); err == nil {
				t.Fatal("used the other edition's hash")
			}
			e.Evidence.Relationship = "source-release-name"
			delete(e.Evidence.Links[0], "base")
			saveLinks(t, o, m)
			o.History = true
			if r, err := run(o); err != nil {
				t.Fatalf("preview: %v / %+v", err, r)
			}
			o.Apply = true
			r, err := run(o)
			if err != nil || len(r.History) != 1 || !r.History[0].Published {
				t.Fatalf("apply: %v / %+v", err, r)
			}
			dir := filepath.Join(o.Out, "platforms", e.Platform)
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 1 {
				t.Fatalf("graph: %v / %+v", err, cards)
			}
			c := cards[0]
			v := c.Game.Variants[e.Variant.Key]
			if v == nil || v.BasedOn == nil || v.BasedOn.Edition != "plus" || v.BasedOn.Release != e.Variant.BasedOn || len(c.Fingerprints.Items) != 3 || !c.Fingerprints.Items[1].FilenameHint() {
				t.Fatalf("wrong owner: %+v / %+v", v, c.Fingerprints)
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Game, "game.yaml"))
			if err != nil || !bytes.Contains(raw, []byte("# owner")) || !bytes.Contains(raw, []byte("note: keep")) {
				t.Fatalf("lost owner data: %v / %s", err, raw)
			}
			if _, err := run(o); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, tree(t, o.Catalog)) {
				t.Fatal("source changed")
			}
		})
	}
}
