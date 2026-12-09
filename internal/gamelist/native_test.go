package gamelist_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalog"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/exporter"
	"rommeta/internal/gamelist"
)

const nativeGame = `schema_version: 2
title: Owner title
default_edition: original
x-owner: {literal: true}
editions:
  original:
    releases:
      us:
        aliases: [Original retail]
  plus:
    releases:
      us:
        legacy_keys: [Example Plus (USA)]
        authority: {source: no-intro, entry_name: Authority Plus (USA)}
discs:
  component: {}
variants:
  Patch: {kind: translation, based_on: {edition: plus, release: us}}
sources:
  gamelist.sample:
    matches:
      - source_file: gamelist.xml
        source_path: Example Plus (USA).zip
        targets: [{edition: original, release: us}]
        owner_note: keep
  launchbox:
    matches:
      - targets: [{edition: original, release: us}]
        descriptions: {en: Owner provider text}
`

const nativeFingerprints = `schema_version: 2
items:
  - edition: plus
    release: us
    file: {size: 4, md5: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'}
  - disc: component
    file: {size: 4, md5: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'}
  - variant: Patch
    file: {size: 4, md5: 'cccccccccccccccccccccccccccccccc', sha1: '1111111111111111111111111111111111111111'}
`

func nativeFixture(t *testing.T, packed bool, entries string) (gamelist.Options, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "catalog")
	platform := filepath.Join(root, "platforms", "Nintendo - Nintendo 64")
	game := filepath.Join(platform, "Example")
	put(t, filepath.Join(game, "game.yaml"), nativeGame)
	put(t, filepath.Join(game, "fingerprints.yaml"), nativeFingerprints)
	if packed {
		catalogfstest.Pack(t, platform)
	}
	input := filepath.Join(base, "input", "gamelist.xml")
	put(t, input, "<gameList><provider><system>n64</system></provider>"+entries+"</gameList>")
	put(t, filepath.Join(filepath.Dir(input), "cover.png"), "synthetic cover")
	return gamelist.Options{DataRoot: root, Input: input, Collection: "sample", Language: "en"}, game
}

func readCatalogTestFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := catalogfs.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNativeImportPreservesQualifiedCurationAndMedia(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(map[bool]string{false: "loose", true: "packed"}[packed], func(t *testing.T) {
			entries := `<game><path>./Example Plus (USA).zip</path><desc>Imported edition prose</desc><thumbnail>./cover.png</thumbnail></game>
<game><path>./us.zip</path><desc>Ambiguous prose</desc></game>
<game><path>./Original retail.zip</path><desc>Imported original prose</desc><thumbnail>./cover.png</thumbnail></game>`
			o, game := nativeFixture(t, packed, entries)
			plan, err := gamelist.Import(o)
			if err != nil || plan.Matched != 2 || plan.Ambiguous != 1 || plan.MediaAdded != 1 || plan.MissingMedia != 1 {
				t.Fatalf("plan %+v: %v", plan, err)
			}
			if plan.Observations[0].Edition != "plus" || plan.Observations[0].Release != "us" ||
				!strings.Contains(strings.Join(plan.Warnings, "\n"), "original/us") {
				t.Fatalf("qualification or media review missing: %+v", plan)
			}
			if _, err := os.Stat(filepath.Join(o.DataRoot, ".rommeta")); !os.IsNotExist(err) {
				t.Fatal("dry run wrote runtime state")
			}
			o.Apply = true
			applied, err := gamelist.Import(o)
			if err != nil || applied.Updated != 1 || applied.MediaRenamed != 0 || applied.Backup == "" {
				t.Fatalf("apply %+v: %v", applied, err)
			}
			backup := filepath.Join(applied.Backup, "backups", "platforms", "Nintendo - Nintendo 64", "Example", "game.yaml")
			if content := readCatalogTestFile(t, backup); string(content) != nativeGame {
				t.Fatal("missing original card backup")
			}
			if policy := readCatalogTestFile(t, filepath.Join(o.DataRoot, "source-policies.yaml")); !bytes.Contains(policy, []byte("redistribution: private")) {
				t.Fatal("private policy missing")
			}
			body := readCatalogTestFile(t, filepath.Join(game, "game.yaml"))
			fp := readCatalogTestFile(t, filepath.Join(game, "fingerprints.yaml"))
			c, err := catalogmodel.Decode(filepath.Base(game), body, fp)
			if err != nil || c.Game.Title != "Owner title" || !bytes.Contains(body, []byte("literal: true")) || string(fp) != nativeFingerprints {
				t.Fatalf("catalog fields lost: %v\n%s", err, body)
			}
			matches := c.Game.Sources["gamelist.sample"].Matches
			if len(matches) != 3 || matches[0].Extra["owner_note"].Value != "keep" ||
				matches[1].Targets[0] != (catalogmodel.Target{Edition: "plus", Release: "us"}) {
				t.Fatalf("observations %+v", matches)
			}
			issues, err := catalog.Validate(o.DataRoot)
			if err != nil || len(issues) != 0 {
				t.Fatalf("validate: %+v %v", issues, err)
			}
			doc, err := catalogyaml.Parse(body)
			if err != nil {
				t.Fatal(err)
			}
			profile, err := exporter.ExportProfile(o.DataRoot, `schema_version: 1
target: es-de
selection:
  description: {languages: [en], sources: [gamelist.sample]}
  media:
    cover: {sources: [gamelist.sample]}
`)
			if err != nil {
				t.Fatal(err)
			}
			for edition, description := range map[string]string{"plus": "Imported edition prose", "original": "Imported original prose"} {
				preview, err := exporter.PreviewCatalogEdition(context.Background(), o.DataRoot, game, doc.Root(), profile, edition, "us", "")
				cover := preview.Media["cover"]
				if err != nil || preview.Fields["description"].Value != description ||
					(edition == "plus") != (cover.Source == "gamelist.sample") {
					t.Fatalf("%s preview %+v: %v", edition, preview, err)
				}
				if edition == "plus" && !strings.HasSuffix(cover.SourcePath, "/Example Plus (USA)/box-front.gamelist.sample.png") {
					t.Fatalf("unexpected cover path: %s", cover.SourcePath)
				}
			}
			repeat, err := gamelist.Import(o)
			if err != nil || repeat.Updated != 0 || repeat.MediaAdded != 0 || repeat.Backup != "" {
				t.Fatalf("repeat %+v: %v", repeat, err)
			}
			if again := readCatalogTestFile(t, filepath.Join(game, "game.yaml")); !bytes.Equal(again, body) {
				t.Fatal("repeat changed YAML")
			}
			put(t, filepath.Join(filepath.Dir(o.Input), "cover.png"), "new synthetic cover")
			changed, err := gamelist.Import(o)
			if err != nil || changed.MediaAdded != 1 || changed.MediaRenamed != 0 {
				t.Fatalf("replacement %+v: %v", changed, err)
			}
			media := filepath.Join(game, "media", "Example Plus (USA)")
			if string(readCatalogTestFile(t, filepath.Join(media, "box-front.gamelist.sample.png"))) != "synthetic cover" ||
				string(readCatalogTestFile(t, filepath.Join(media, "box-front-02.gamelist.sample.png"))) != "new synthetic cover" {
				t.Fatal("old cover changed or new cover missing")
			}
			assets, err := exporter.InventoryMedia(o.DataRoot, []exporter.Record{{Game: plan.Observations[0].Game, Edition: "plus", Release: "us"}})
			if err != nil || len(assets) != 1 || !strings.HasSuffix(assets[0].Path, "/box-front-02.gamelist.sample.png") {
				t.Fatalf("active assets %+v: %v", assets, err)
			}
		})
	}
}

func TestNativeImportQualifiesReportedMD5AndHoldsUnsafeBindings(t *testing.T) {
	entries := `<game><path>./us.zip</path><md5>aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</md5></game>
<game><path>./Original retail.zip</path><md5>aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</md5></game>
<game><path>./component-hash.zip</path><md5>bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb</md5></game>
<game><path>./derivative-hash.zip</path><md5>cccccccccccccccccccccccccccccccc</md5></game>
<game><path>./component.chd</path></game>
<game><path>./Patch.zip</path></game>
<game><path>./mods/Example Plus (USA).zip</path></game>`
	o, game := nativeFixture(t, false, entries)
	o.MatchMD5, o.Apply = true, true
	result, err := gamelist.Import(o)
	if err != nil || result.Matched != 1 || result.HashMatched != 1 || result.HashReview != 2 || result.Observations[0].Edition != "plus" {
		t.Fatalf("import %+v: %v", result, err)
	}
	want := []string{"matched", "name-conflict", "unmatched", "variant-needs-review", "target-needs-review", "target-needs-review", "target-needs-review"}
	for i, status := range want {
		if got := result.Observations[i].Status; got != status {
			t.Fatalf("%s status %q, want %q", result.Observations[i].Path, got, status)
		}
	}
	other := filepath.Join(filepath.Dir(game), "Another")
	put(t, filepath.Join(other, "game.yaml"), "schema_version: 2\ntitle: Another\neditions: {base: {releases: {us: {}}}}\n")
	put(t, filepath.Join(other, "fingerprints.yaml"), "schema_version: 2\nitems: [{edition: base, release: us, file: {size: 4, md5: 'dddddddddddddddddddddddddddddddd'}}]\n")
	put(t, o.Input, "<gameList><provider><system>n64</system></provider><game><path>./us.zip</path><md5>dddddddddddddddddddddddddddddddd</md5></game></gameList>")
	held, err := gamelist.Import(o)
	if err != nil || held.Observations[0].Status != "binding-needs-review" || held.Updated != 0 || held.Backup != "" {
		t.Fatalf("changed binding %+v: %v", held, err)
	}
}

func TestNativeImportRejectsMixedPlatformAndPublicationDrift(t *testing.T) {
	for _, mode := range []string{"mixed", "fingerprint drift", "media collision"} {
		t.Run(mode, func(t *testing.T) {
			o, game := nativeFixture(t, false, `<game><path>./Authority Plus (USA).zip</path><thumbnail>./cover.png</thumbnail></game>`)
			o.Apply = true
			switch mode {
			case "mixed":
				put(t, filepath.Join(filepath.Dir(game), "Legacy", "game.yaml"), "title: Existing v1\nreleases: {other: {}}\n")
			case "fingerprint drift":
				o.Progress = func(stage string, _, _ int) {
					if strings.HasPrefix(stage, "staging ") {
						put(t, filepath.Join(game, "fingerprints.yaml"), nativeFingerprints+"# updated outside the import\n")
					}
				}
			case "media collision":
				o.Progress = func(stage string, _, _ int) {
					if strings.HasPrefix(stage, "staging ") {
						put(t, filepath.Join(game, "media", "Example Plus (USA)", "box-front.gamelist.sample.png"), "owner-created file")
					}
				}
			}
			if _, err := gamelist.Import(o); err == nil {
				t.Fatal("accepted unsafe publication")
			}
			if got := readCatalogTestFile(t, filepath.Join(game, "game.yaml")); string(got) != nativeGame {
				t.Fatal("unsafe publication changed card")
			}
			if _, err := os.Stat(filepath.Join(o.DataRoot, "source-policies.yaml")); !os.IsNotExist(err) {
				t.Fatal("unsafe publication changed source policy")
			}
		})
	}
}
