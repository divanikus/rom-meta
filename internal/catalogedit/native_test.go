package catalogedit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
)

const nativeEditorGame = `schema_version: 2
title: Orbit
default_edition: original
editions:
  original:
    releases:
      usa: {title: Orbit, legacy_keys: [Orbit USA]}
  plus:
    title: Orbit Plus
    sources:
      service:
        matches: [{title: Imported}]
    releases:
      usa: {title: Plus, custom: keep}
variants:
  fan:
    kind: translation
    based_on: {edition: plus, release: usa}
`

const nativeEditorFP = `schema_version: 2
items:
  - edition: plus
    release: usa
    file: {name: plus.sfc, note: keep}
`

func TestLegacyLibraryEditRejectsStructuredBase(t *testing.T) {
	game := "title: Orbit\nvariants:\n  fan: {kind: translation, based_on: {disc: one}}\n"
	if _, err := Apply([]byte(game), Patch{"title": "New"}); err == nil {
		t.Fatal("accepted structured based_on in a legacy card")
	}
}

func TestNativeRegisterAndScopedEdits(t *testing.T) {
	for _, packed := range []bool{false, true} {
		root := t.TempDir()
		dir := filepath.Join(root, "platforms", "Console", "Orbit")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		game := nativeEditorGame + "  patch: {kind: hack, based_on: {disc: one}}\ndiscs: {one: {}}\n"
		for name, data := range map[string]string{"game.yaml": game, "fingerprints.yaml": nativeEditorFP} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if packed {
			catalogfstest.Pack(t, filepath.Dir(dir))
		}
		card, err := Read(root, "Console", "Orbit")
		if err != nil {
			t.Fatal(err)
		}
		reg, err := ReadRegister(root, "Console", "Orbit", []byte(card.YAML))
		if err != nil || len(reg.Releases) != 2 || reg.SchemaVersion != 2 || reg.Releases[1].Edition != "plus" {
			t.Fatalf("register: %+v %v", reg, err)
		}
		records, _, err := Records([]byte(card.YAML))
		if err != nil || len(records) != 6 {
			t.Fatalf("records: %+v %v", records, err)
		}
		for _, bad := range []RegisterPatch{
			{Releases: []ReleaseEdit{{Original: "usa", Name: "usa", Fields: Patch{"title": "wrong"}}}},
			{Fingerprints: []FingerprintEdit{{Index: 0, Fields: Patch{"edition": "missing"}}}},
			{Fingerprints: []FingerprintEdit{{Index: 0, Fields: Patch{"file": map[string]any{"crc32": "bogus"}}}}},
		} {
			if _, err := SaveDocuments(root, "Console", "Orbit", card.Revision, nil, DocumentEdit{Revision: reg.Revision, Patch: bad}); err == nil {
				t.Fatalf("accepted %+v", bad)
			}
		}
		edition := "plus"
		change := DocumentEdit{Revision: reg.Revision, Patch: RegisterPatch{DefaultEdition: &edition, DefaultReleases: map[string]string{"plus": "usa"},
			Releases: []ReleaseEdit{{Edition: "plus", Original: "usa", Name: "usa", Fields: Patch{"title": "Corrected"}}},
			Fingerprints: []FingerprintEdit{
				{Index: 0, Fields: Patch{"file": map[string]any{"name": "new.sfc"}}},
				{Index: -1, Fields: Patch{"variant": "fan", "file": map[string]any{"name": "fan.sfc"}}},
			},
		}}
		edits := []Edit{
			{Target: Target{Kind: "library"}, Fields: Patch{"title": "New"}},
			{Target: Target{Kind: "metadata", Edition: "plus"}, Fields: Patch{"publisher": "Owner"}},
			{Target: Target{Kind: "source", Edition: "plus", Source: "service", Match: 0}, Fields: Patch{"title": "Curated"}},
		}
		draft, err := PreviewCardDocuments(root, "Console", "Orbit", card.Revision, edits, change)
		if err != nil || draft.Card.Fields["title"] != "New" {
			t.Fatalf("preview: %v %v", draft.Card.Fields, err)
		}
		p, err := SaveDocuments(root, "Console", "Orbit", card.Revision, edits, change)
		if err != nil {
			t.Fatal(err)
		}
		cards, err := cm.ReadNativePlatform(filepath.Dir(dir))
		if err != nil {
			t.Fatal(err)
		}
		g := cards[0].Game
		if g.Title != "New" || g.Variants["fan"].BasedOn.Edition != "plus" || g.Variants["fan"].BasedOn.Release != "usa" || g.Variants["patch"].BasedOn.Disc != "one" {
			t.Fatal(p.Card.YAML)
		}
		if g.Editions["original"].Releases["usa"].Title != "Orbit" || g.Editions["plus"].Releases["usa"].Title != "Corrected" || g.DefaultEdition != "plus" ||
			!strings.Contains(p.Card.YAML, "Curated") || !strings.Contains(p.Card.YAML, "custom: keep") || !strings.Contains(p.Register.YAML, "note: keep") || len(cards[0].Fingerprints.Items) != 2 || !cards[0].Fingerprints.Items[1].FilenameHint() {
			t.Fatal(p.Card.YAML, p.Register.YAML)
		}
		downgrade := "title: Downgrade\nreleases: {usa: {}}\n"
		if _, err = SaveEdits(root, "Console", "Orbit", p.Card.Revision, []Edit{{Target: Target{Kind: "raw"}, YAML: &downgrade}}); err == nil {
			t.Fatal("schema downgrade accepted")
		}
		if _, err = SaveDocuments(root, "Console", "Orbit", p.Card.Revision, nil, change); err == nil {
			t.Fatal("stale register accepted")
		}
		// A rename must update the typed base and fingerprint together.
		next := strings.ReplaceAll(p.Card.YAML, "usa", "ntsc")
		nextFP := strings.ReplaceAll(p.Register.YAML, "usa", "ntsc")
		raw := []Edit{{Target: Target{Kind: "raw"}, YAML: &next}}
		if _, err = SaveEdits(root, "Console", "Orbit", p.Card.Revision, raw); err == nil {
			t.Fatal("dangling release accepted")
		}
		if _, err = SaveDocuments(root, "Console", "Orbit", p.Card.Revision, raw, DocumentEdit{Revision: p.Register.Revision, YAML: &nextFP}); err != nil {
			t.Fatal(err)
		}
		saved, err := catalogfs.ReadFile(filepath.Join(dir, "game.yaml"))
		if err != nil || string(saved) != next {
			t.Fatalf("%v %s", err, saved)
		}
	}
}

func TestNativeEditorRejectsBrokenCompanion(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "platforms", "Console")
	for name, data := range map[string]string{
		"Owner": "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {usa: {disc_set: {discs: [{number: 1, disc: one}, {number: 2, card: Other, disc: two}]}}}}}\ndiscs: {one: {}}\n",
		"Other": "schema_version: 2\ntitle: Discs\neditions: {}\ndiscs: {two: {}}\n",
	} {
		if err := os.MkdirAll(filepath.Join(p, name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, name, "game.yaml"), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cm.ReadNativePlatform(p); err != nil {
		t.Fatal(err)
	}
	c, err := Read(root, "Console", "Other")
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(c.YAML, "two", "renamed", 1)
	_, err = SaveEdits(root, "Console", "Other", c.Revision, []Edit{{Target: Target{Kind: "raw"}, YAML: &next}})
	if err == nil {
		t.Fatal("companion was detached")
	}
	now, err := Read(root, "Console", "Other")
	if err != nil || now.YAML != c.YAML {
		t.Fatal("card changed", err)
	}
}

func TestLegacyRegisterRejectsNativeOwnerPatch(t *testing.T) {
	_, _, card, reg := registerFixture(t, false)
	patch := RegisterPatch{Fingerprints: []FingerprintEdit{{Index: 0, Fields: Patch{"edition": "plus"}}}}
	if _, _, err := ApplyRegister([]byte(card.YAML), []byte(reg.YAML), patch); err == nil {
		t.Fatal("native owner written into legacy file")
	}
}
