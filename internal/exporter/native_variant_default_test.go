package exporter

import (
	"context"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
)

func TestMigratedVariantDisplayDefault(t *testing.T) {
	for _, mode := range []string{"direct", "chained packed", "no default", "multiple editions", "native game", "new variant"} {
		t.Run(mode, func(t *testing.T) {
			o, path, _ := variantFixture(t)
			target := "English"
			if mode == "chained packed" {
				target = "Fixed"
			}
			const game = `title: Original
default_release: us
developer: Game developer
releases:
  us:
    title: Original
    regions: [USA]
    developer: Release developer
    publisher: Release publisher
  jp: {title: Original, regions: [Japan]}
variants:
  English: {kind: translation, title: Translation, languages: [en]}
  Fixed: {kind: bugfix, based_on: English, publisher: Child publisher}
sources:
  launchbox:
    matches:
      - release: us
        descriptions: {en: Game description}
        players: '2'
      - release: jp
        players: '3'
`
			fp, err := os.ReadFile(filepath.Join(path, "fingerprints.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			old, err := cm.Decode(filepath.Base(path), []byte(game), []byte(strings.Replace(string(fp), "variant: Fixed", "variant: "+target, 1)))
			if err != nil {
				t.Fatal(err)
			}
			c, err := cm.PreviewV2(old, nil)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "no default":
				c.Game.Editions["base"].DefaultRelease = ""
			case "multiple editions":
				c.Game.Editions["other"] = &cm.Edition{Releases: map[string]*cm.Release{"other": {Title: "Other"}}}
			case "native game":
				c.Game.LegacyKeys = nil
			case "new variant":
				c.Game.Variants[target].LegacyKeys = nil
			}
			doc, files, err := cm.EncodeV2(c)
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(path, "game.yaml"), doc)
			put(t, filepath.Join(path, "fingerprints.yaml"), files)
			media := filepath.Join(path, "media")
			const screenshot = "screenshot.world.launchbox.png"
			put(t, filepath.Join(media, "us", "box-front.usa.local.png"), []byte("default cover"))
			if err := os.Rename(filepath.Join(media, screenshot), filepath.Join(media, "us", screenshot)); err != nil {
				t.Fatal(err)
			}
			if target == "Fixed" {
				put(t, filepath.Join(media, "English", "box-front.world.local.png"), []byte("parent cover"))
				put(t, filepath.Join(media, "English", "box-front.usa.local.png"), []byte("regional parent cover"))
				catalogfstest.Pack(t, filepath.Dir(path))
			}
			p, err := Build(o)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Records) != 1 {
				t.Fatal(p.Records)
			}
			check := func(r Record) {
				t.Helper()
				if r.Edition != "" || r.Release != "" || r.MetadataRelease != "" || r.Variant != target || r.VariantInfo == nil || r.TitleContext == nil || len(r.TitleContext.Regions) != 0 {
					t.Fatalf("invented basis: %+v", r)
				}
				if target == "English" && r.VariantInfo.BasedOn != "" || target == "Fixed" && (r.VariantInfo.BasedOn != "English" || len(r.VariantInfo.Ancestors) != 1 || r.VariantInfo.Ancestors[0].BasedOn != "") {
					t.Fatalf("ancestry: %+v", r.VariantInfo)
				}
				if v := r.Fields["developer"]; v.Value != "Game developer" || v.FromRelease != "" {
					t.Fatalf("game override: %+v", v)
				}
				if mode != "direct" && mode != "chained packed" {
					if r.Fields["players"].Value != "" || r.Media["screenshot"].SourcePath != "" {
						t.Fatalf("unexpected default: %+v", r)
					}
					return
				}
				if r.Fields["players"].Value != "2" || r.Fields["description"].Value != "Game description" || r.Fields["description"].FromRelease != "us" || r.Fields["description"].Selection != "game" {
					t.Fatalf("lost metadata: %+v", r)
				}
				if art := r.Media["screenshot"]; art.Selection != "game" || art.FromRelease != "us" || !strings.Contains(art.SourcePath, "/us/") {
					t.Fatalf("lost art: %+v", art)
				}
				if target == "Fixed" {
					if r.Fields["publisher"].FromVariant != "Fixed" || r.Media["cover"].FromVariant != "English" || !strings.HasSuffix(r.Media["cover"].SourcePath, "/English/box-front.usa.local.png") {
						t.Fatalf("variant overrides: %+v", r)
					}
				} else if art := r.Media["cover"]; !strings.HasSuffix(art.SourcePath, "/media/box-front.usa.launchbox.png") || art.FromRelease != "" {
					t.Fatalf("game cover: %+v", art)
				}
			}
			check(p.Records[0])
			r := p.Records[0]
			want := r.Media["screenshot"].SourcePath
			// A selected screenshot must not authorize its neighbouring cover.
			checkMediaInventory(t, o.DataRoot, r, "us", want)
			r.Media = map[string]Media{"cover": {Selection: "game", FromRelease: "jp", SourcePath: r.Game + "/media/us/box-front.usa.local.png"}}
			checkMediaInventory(t, o.DataRoot, r, "us", "")
			node, err := catalogyaml.Parse(doc)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := PreviewCatalog(context.Background(), o.DataRoot, path, node.Root(), p.Profile, "", target)
			if err != nil {
				t.Fatal(err)
			}
			if preview.Release != "" || preview.Edition != "" || preview.Variant != target {
				t.Fatalf("preview claimed a release: %+v", preview)
			}
			check(preview.record)
		})
	}
}

func TestNativeVariantDiscDisplayKeepsIdentity(t *testing.T) {
	o, path, payload := variantFixture(t)
	doc := []byte(`schema_version: 2
title: Orbit
legacy_keys: [Example]
default_edition: base
editions:
  base:
    default_release: pair
    releases:
      pair:
        players: '4'
        disc_set:
          discs: [{number: 1, disc: first}, {number: 2, disc: second}]
discs:
  first: {regions: [USA], developer: Disc developer}
  second: {regions: [Japan], developer: Wrong developer}
variants:
  English: {kind: translation, title: Translation, based_on: {disc: first}}
  Fixed: {kind: bugfix, legacy_keys: [Fixed], based_on: {variant: English}}
sources:
  launchbox:
    matches:
      - targets: [{disc: second}]
        publisher: Wrong publisher
      - targets: [{disc: first}]
        publisher: Disc publisher
`)
	put(t, filepath.Join(path, "game.yaml"), doc)
	put(t, filepath.Join(path, "fingerprints.yaml"), []byte(fmt.Sprintf("schema_version: 2\nitems:\n  - variant: Fixed\n    file: {name: Translated.z64, size: %d, sha1: '%x'}\n", len(payload), sha1.Sum(payload))))
	put(t, filepath.Join(path, "media", "first", "box-front.usa.launchbox.png"), []byte("selected disc"))
	put(t, filepath.Join(path, "media", "second", "box-front.world.local.png"), []byte("other disc"))
	p, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Records) != 1 {
		t.Fatal(p.Records)
	}
	r := p.Records[0]
	if r.Variant != "Fixed" || r.VariantInfo == nil || r.VariantInfo.BasedOn != "English" || r.Edition != "" || r.Release != "" || r.MetadataRelease != "" || r.Fields["players"].Value != "" {
		t.Fatalf("claimed an official set: %+v", r)
	}
	if r.Fields["developer"].Value != "Disc developer" || r.Fields["publisher"].Value != "Disc publisher" {
		t.Fatalf("wrong disc metadata: %+v", r.Fields)
	}
	if a := r.Media["cover"]; !strings.Contains(a.SourcePath, "/first/") || a.FromVariant != "" || a.FromRelease != "" {
		t.Fatalf("wrong disc media: %+v", a)
	}

	put(t, filepath.Join(path, "media", "first", "manual.world.local.pdf"), []byte("unselected"))
	checkMediaInventory(t, o.DataRoot, r, "first", r.Media["cover"].SourcePath)
	r.Media = map[string]Media{"cover": {SourcePath: r.Game + "/media/second/box-front.world.local.png", Selection: "game"}}
	checkMediaInventory(t, o.DataRoot, r, "second", "")
	// This same disc is visible for the complete official set, by exact path only.
	r.Edition, r.Release, r.MetadataRelease, r.Variant = "base", "pair", "pair", ""
	r.Media = map[string]Media{"cover": {SourcePath: r.Game + "/media/first/box-front.usa.launchbox.png"}}
	checkMediaInventory(t, o.DataRoot, r, "first", r.Media["cover"].SourcePath)
	checkMediaInventory(t, o.DataRoot, r, "second", "")
	for _, path := range []string{"../first/box-front.usa.launchbox.png", "other/../first/box-front.usa.launchbox.png", "first/./box-front.usa.launchbox.png"} {
		r.Media = map[string]Media{"cover": {SourcePath: r.Game + "/media/" + path}}
		checkMediaInventory(t, o.DataRoot, r, "first", "")
	}
}

func checkMediaInventory(t *testing.T, root string, r Record, folder, want string) {
	t.Helper()
	assets, err := InventoryMedia(root, []Record{r})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range assets {
		if strings.HasPrefix(a.Path, r.Game+"/media/"+folder+"/") {
			got = append(got, a.Path)
		}
	}
	if strings.Join(got, ",") != want {
		t.Fatalf("inventory for %s: got %v, want only %q", folder, got, want)
	}
}
