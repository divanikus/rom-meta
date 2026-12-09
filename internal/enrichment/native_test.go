package enrichment

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/launchbox"
	"rommeta/internal/sourceassets"
	"rommeta/internal/sourceyaml"
	"rommeta/internal/store"
	"rommeta/internal/taskprogress"
	"strings"
	"testing"
)

func nativeFixture(t *testing.T, packed bool) (Options, string) {
	t.Helper()
	o := Options{DataRoot: t.TempDir(), Platform: "Console", Edition: "plus"}
	dir := filepath.Join(o.DataRoot, "platforms", o.Platform)
	card := filepath.Join(dir, "Game")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	for path, s := range map[string]string{
		filepath.Join(dir, "_platform.yaml"):     "schema_version: 2\nname: Console\n",
		filepath.Join(card, "game.yaml"):         "# owner\nschema_version: 2\ntitle: Game\ndefault_edition: base\neditions:\n  base:\n    releases: {original: {}}\n  plus:\n    title: Game Plus\n    releases: {regional: {}}\nvariants:\n  patch: {kind: hack}\nmanual: {note: keep}\n",
		filepath.Join(card, "fingerprints.yaml"): "schema_version: 2\nitems:\n  - {edition: base, release: original, file: {name: original.nes}}\n  - {edition: plus, release: regional, file: {name: guess.nes}}\n  - {edition: plus, release: regional, file: {name: known.nes, size: 1, sha1: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}}\n  - {variant: patch, file: {name: patch.nes}}\n",
	} {
		if err := os.WriteFile(path, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if packed {
		catalogfstest.Pack(t, dir)
	}
	return o, card
}

func testView(t *testing.T, o Options) string {
	t.Helper()
	dir := filepath.Join(o.CatalogRoot, "platforms", o.Platform)
	dirs, err := os.ReadDir(dir)
	if err != nil || len(dirs) != 1 {
		t.Fatalf("unexpected editions: %v / %v", dirs, err)
	}
	folder := filepath.Join(dir, dirs[0].Name())
	data, err := os.ReadFile(filepath.Join(folder, "game.yaml"))
	if err != nil || !bytes.Contains(data, []byte("Game Plus")) || bytes.Contains(data, []byte("original")) || bytes.Contains(data, []byte("patch")) {
		t.Fatalf("wrong edition: %s (%v)", data, err)
	}
	data, err = os.ReadFile(filepath.Join(folder, "fingerprints.yaml"))
	if err != nil || !bytes.Contains(data, []byte("known.nes")) || bytes.Contains(data, []byte("guess.nes")) || bytes.Contains(data, []byte("patch.nes")) || bytes.Contains(data, []byte("original.nes")) {
		t.Fatalf("wrong evidence: %s (%v)", data, err)
	}
	return folder
}

func TestNativeFetchEdition(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint("packed-", packed), func(t *testing.T) {
			o, card := nativeFixture(t, packed)
			path := filepath.Join(card, "game.yaml")
			before, err := catalogfs.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			job := Job{Type: "metadata", Source: "launchbox"}
			config := store.SourcesConfig{}
			claim := "regional"
			fake := func(j Job, opts Options, _ store.SourcesConfig, _ taskprogress.Func) (any, error) {
				folder := testView(t, opts)
				return nil, sourceyaml.WriteSourceMetadata(filepath.Join(folder, "game.yaml"), j.Source, "    status: matched\n    matches:\n      - title: Shared\n        releases:\n          - release: "+claim+"\n            title: Regional\n")
			}
			if _, err := runNative(job, o, config, nil, fake); err != nil {
				t.Fatal(err)
			}
			o.Apply = true
			claim = "original"
			if _, err := runNative(job, o, config, nil, fake); err == nil {
				t.Fatal("cross-edition target published")
			}
			if raw, err := catalogfs.ReadFile(path); err != nil || !bytes.Equal(raw, before) {
				t.Fatalf("changed after preview or rejected job: %s (%v)", raw, err)
			}
			claim = "regional"
			run := func(j Job, opts Options, c store.SourcesConfig, p taskprogress.Func) (any, error) {
				return runNative(j, opts, c, p, fake)
			}
			_, r, err := RunRecorded(job, o, config, nil, "cli", run)
			if err != nil || !r.Published {
				t.Fatalf("apply: %v / %+v", err, r)
			}
			cards, err := cm.ReadNativePlatform(filepath.Dir(card))
			if err != nil || len(cards) != 1 {
				t.Fatalf("graph: %+v / %v", cards, err)
			}
			g := cards[0].Game
			m := g.Editions["plus"].Sources[job.Source].Matches
			if len(g.Sources) != 0 || len(g.Editions["base"].Sources) != 0 || len(m) != 1 || len(m[0].Targets) != 1 || m[0].Targets[0] != (cm.Target{Edition: "plus", Release: "regional"}) || m[0].Extra["title"].Value != "Shared" || m[0].TargetEvidence["title"].Value != "Regional" {
				t.Fatalf("wrong source: %+v", g)
			}
			if raw, err := catalogfs.ReadFile(path); err != nil || !bytes.Contains(raw, []byte("# owner")) || !bytes.Contains(raw, []byte("note: keep")) {
				t.Fatalf("lost metadata: %s (%v)", raw, err)
			}
		})
	}
}
func TestNativeMediaEdition(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint("packed-", packed), func(t *testing.T) {
			o, card := nativeFixture(t, packed)
			o.Apply = true
			const filename = "box-front.world.launchbox.png"
			fake := func(_ Job, opts Options, _ store.SourcesConfig, _ taskprogress.Func) (any, error) {
				dir := filepath.Join(testView(t, opts), "media")
				if err := os.MkdirAll(dir, 0755); err != nil {
					return nil, err
				}
				return nil, os.WriteFile(filepath.Join(dir, filename), []byte("art"), 0644)
			}
			if _, err := runNative(Job{Type: "artwork", Source: "launchbox"}, o, store.SourcesConfig{}, nil, fake); err != nil {
				t.Fatal(err)
			}
			if raw, err := catalogfs.ReadFile(filepath.Join(card, "media", "plus", filename)); err != nil || string(raw) != "art" {
				t.Fatalf("wrong media: %v / %v", raw, err)
			}
			if _, err := catalogfs.ReadFile(filepath.Join(card, "media", filename)); !os.IsNotExist(err) {
				t.Fatalf("wrote shared media: %v", err)
			}
		})
	}
}

func TestNativeLaunchBoxHeaderless(t *testing.T) {
	root := t.TempDir()
	o := Options{DataRoot: root, Platform: "Nintendo - Nintendo 64", Edition: "plus", Apply: true}
	dir := filepath.Join(root, "platforms", o.Platform)
	card := filepath.Join(dir, "Game")
	if err := os.MkdirAll(card, 0755); err != nil {
		t.Fatal(err)
	}
	game := []byte("schema_version: 2\ntitle: Game\neditions:\n  base:\n    releases: {Other: {}}\n  plus:\n    title: Game Plus\n    releases:\n      Game Plus (USA): {title: Game Plus}\n")
	if err := os.WriteFile(filepath.Join(card, "game.yaml"), game, 0644); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(root, "Metadata.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create("Metadata.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("<LaunchBox><Game><DatabaseID>42</DatabaseID><Name>Game Plus</Name><Platform>Nintendo 64</Platform></Game></LaunchBox>")); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if native, err := nativeScope(o); !native || err != nil {
		t.Fatal(native, err)
	}
	runner := func(j Job, opts Options, config store.SourcesConfig, p taskprogress.Func) (any, error) {
		return runNative(j, opts, config, p, func(_ Job, view Options, _ store.SourcesConfig, _ taskprogress.Func) (any, error) {
			return launchbox.Import(launchbox.ImportOptions{DataRoot: view.DataRoot, CatalogRoot: view.CatalogRoot, Platform: view.Platform, ZipPath: zipPath, Apply: true})
		})
	}
	for i := 0; i < 2; i++ {
		result, r, err := RunRecorded(Job{Type: "metadata", Source: "launchbox"}, o, store.SourcesConfig{}, nil, "cli", runner)
		if err != nil || r.Published != (i == 0) {
			t.Fatalf("pass %d: %v / %+v / %+v", i, err, r, result)
		}
	}
	cards, err := cm.ReadNativePlatform(dir)
	if err != nil || len(cards) != 1 {
		t.Fatal(err)
	}
	g := cards[0].Game
	matches := g.Editions["plus"].Sources["launchbox"].Matches
	if len(g.Editions["base"].Sources) != 0 || len(matches) != 1 || matches[0].Extra["database_id"].Value != "42" {
		t.Fatalf("unexpected matches: %+v", matches)
	}
}

func TestNativeMediaPlans(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint("packed-", packed), func(t *testing.T) {
			o, card := nativeFixture(t, false)
			o.Edition = ""
			game := filepath.Join(card, "game.yaml")
			before := []byte(`schema_version: 2
title: Game
editions:
  base:
    releases: {original: {}}
    sources:
      igdb:
        matches:
          - media:
              box_front:
                - url: https://example.org/base.jpg
  plus:
    title: Game Plus
    releases: {regional: {}}
    sources:
      igdb:
        matches:
          - targets: [{edition: plus, release: regional}]
            media:
              box_front:
                - url: https://example.org/plus.jpg
variants:
  patch: {kind: hack}
`)
			if err := os.WriteFile(game, before, 0644); err != nil {
				t.Fatal(err)
			}
			if packed {
				catalogfstest.Pack(t, filepath.Dir(card))
			}
			job := Job{Type: "artwork", Source: "igdb"}
			plan := func(format string, count int) string {
				t.Helper()
				o.PlanPath = filepath.Join(o.DataRoot, "plan."+format)
				got, err := Run(job, o, store.SourcesConfig{}, nil)
				if err != nil || got.(sourceassets.Result).PlanItemCount != count {
					t.Fatalf("%s: %+v / %v", format, got, err)
				}
				raw, err := os.ReadFile(o.PlanPath)
				if err != nil || bytes.Contains(raw, []byte("edition-")) || bytes.Contains(raw, []byte("rommeta-provider-")) {
					t.Fatalf("plan: %s / %v", raw, err)
				}
				return string(raw)
			}
			rows := strings.Split(strings.TrimSpace(plan("jsonl", 2)), "\n")
			for i, edition := range []string{"base", "plus"} {
				var row map[string]string
				err := json.Unmarshal([]byte(rows[i]), &row)
				owner := []string{"base", "regional"}[i]
				if err != nil || row["game"] != "Game" || row["edition"] != edition ||
					!strings.HasPrefix(row["target"], "platforms/Console/Game/media/"+owner+"/") {
					t.Fatalf("%s: %v / %v", edition, row, err)
				}
				if !packed && i == 0 {
					dst := filepath.Join(o.DataRoot, filepath.FromSlash(row["target"]))
					if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(dst, []byte("existing"), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !packed {
				plan("jsonl", 1)
			}
			o.Edition = "plus"
			if raw := plan("aria2", 1); !strings.Contains(raw, "https://example.org/plus.jpg\n  dir=platforms/Console/Game/media/regional\n  out=") {
				t.Fatal(raw)
			}
			if raw, err := catalogfs.ReadFile(game); err != nil || !bytes.Equal(raw, before) {
				t.Fatalf("changed catalog: %s / %v", raw, err)
			}
		})
	}
}

func TestNativeMediaPlanRejectsAmbiguousOwner(t *testing.T) {
	o, card := nativeFixture(t, false)
	game := filepath.Join(card, "game.yaml")
	data := `schema_version: 2
title: Game
editions:
  base:
    releases: {original: {}, plus: {}}
  plus:
    releases: {regional: {}}
    sources:
      igdb:
        matches:
          - media:
              box_front:
                - url: https://example.org/plus.jpg
variants:
  patch: {kind: hack}
`
	if err := os.WriteFile(game, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	o.PlanPath = filepath.Join(o.DataRoot, "plan.jsonl")
	if err := os.WriteFile(o.PlanPath, []byte("prior plan"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Run(Job{Type: "artwork", Source: "igdb"}, o, store.SourcesConfig{}, nil)
	if err == nil || !strings.Contains(err.Error(), "ambiguous provider media target") {
		t.Fatalf("expected ambiguous media owner, got %v", err)
	}
	if raw, err := os.ReadFile(o.PlanPath); err != nil || string(raw) != "prior plan" {
		t.Fatalf("replaced existing plan: %s (%v)", raw, err)
	}
}

func TestNativeMediaReport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("image")) }))
	defer server.Close()
	o, card := nativeFixture(t, false)
	path := filepath.Join(card, "game.yaml")
	game, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := "    sources:\n      igdb:\n        matches:\n          - targets: [{edition: plus, release: regional}]\n            media:\n              box_front:\n                - url: " + server.URL + "/front.jpg\n"
	if err = os.WriteFile(path, bytes.Replace(game, []byte("variants:\n"), []byte(src+"variants:\n"), 1), 0644); err != nil {
		t.Fatal(err)
	}
	o.Apply = true
	result, err := Run(Job{Type: "artwork", Source: "igdb"}, o, store.SourcesConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := result.(sourceassets.Result)
	if got.DownloadedFileCount != 1 {
		t.Fatalf("download: %+v", got)
	}
	raw, err := os.ReadFile(got.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]string
	if err = json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	if row["game"] != "Game" || row["edition"] != "plus" || !strings.HasPrefix(row["target"], "platforms/Console/Game/media/regional/") {
		t.Fatal(row)
	}
	if data, err := os.ReadFile(filepath.Join(o.DataRoot, filepath.FromSlash(row["target"]))); err != nil || string(data) != "image" {
		t.Fatalf("manifest %v / %v", row, err)
	}
}

func TestNativeVideoAppendsOnlyNewMatches(t *testing.T) {
	o, card := nativeFixture(t, false)
	path := filepath.Join(card, "game.yaml")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("sources:\n  emumovies:\n    matches:\n      - matched_path: inherited.mp4\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	o.Apply = true
	fake := func(j Job, opts Options, _ store.SourcesConfig, _ taskprogress.Func) (any, error) {
		folder := testView(t, opts)
		return nil, sourceyaml.WriteSourceMetadata(filepath.Join(folder, "game.yaml"), j.Source, "    matches:\n      - matched_path: inherited.mp4\n      - release: regional\n        matched_path: new.mp4\n")
	}
	if _, err := runNative(Job{Type: "video", Source: "emumovies"}, o, store.SourcesConfig{}, nil, fake); err != nil {
		t.Fatal(err)
	}
	cards, err := cm.ReadNativePlatform(filepath.Dir(card))
	if err != nil {
		t.Fatal(err)
	}
	g := cards[0].Game
	matches := g.Editions["plus"].Sources["emumovies"].Matches
	if len(matches) != 1 || matches[0].Extra["matched_path"].Value != "new.mp4" || len(g.Sources["emumovies"].Matches) != 1 {
		t.Fatalf("unexpected video matches: %+v", matches)
	}
}
