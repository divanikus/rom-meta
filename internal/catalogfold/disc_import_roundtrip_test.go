package catalogfold

import (
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/dat"
	"rommeta/internal/exporter"
)

func TestDiscSetsSurviveImportFoldAndRefresh(t *testing.T) {
	const platform = "Sony - PlayStation 2"
	const first = "Distant Signal (USA) (Disc 1)"
	const second = "Distant Signal (USA) (Disc 2)"
	for _, importedFirst := range []bool{false, true} {
		name := "fold first"
		if importedFirst {
			name = "import first"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			platformPath := filepath.Join(root, "platforms", platform)
			input := contentDAT(t, first, second)
			if importedFirst {
				report, err := dat.Import(input, dat.ImportOptions{DataRoot: root, Apply: true})
				if err != nil || report.DiscSets.Added != 1 {
					t.Fatalf("import: %+v %v", report, err)
				}
				card := filepath.Join(platformPath, "Distant Signal", "game.yaml")
				data := readFoldFile(t, card)
				writeFoldFile(t, card, data+"\nsources:\n  launchbox:\n    matches:\n      - release: "+first+"\n        database_id: '777'\n        title: Distant Signal\n")
				writeFoldGame(t, root, platform, "Distant Signal Europe", "Distant Signal (Europe)", "Distant Signal", "777")
			} else {
				for _, release := range []string{first, second} {
					writeFoldGame(t, root, platform, release, release, "Distant Signal", "777")
					game := filepath.Join(platformPath, release, "game.yaml")
					data := readFoldFile(t, game)
					writeFoldFile(t, game, strings.Replace(data, "    source: \"redump\"\n", "    authority:\n      source: redump\n      entry_name: "+release+"\n", 1))
				}
			}
			catalogfstest.Pack(t, platformPath)
			folded, err := Fold(Options{DataRoot: root, Platform: platform, Apply: true})
			if err != nil || folded.AppliedGroupCount != 1 {
				t.Fatalf("fold: %+v %v", folded, err)
			}
			kept := filepath.Join(platformPath, folded.Groups[0].Keep.Folder)
			refresh, err := dat.Import(input, dat.ImportOptions{DataRoot: root, Apply: true})
			if err != nil {
				t.Fatalf("refresh: %+v %v", refresh, err)
			}
			data, err := catalogfs.ReadFile(filepath.Join(kept, "game.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := catalogyaml.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			sets, err := catalogyaml.DiscSets(doc.Root())
			if err != nil || len(sets) != 1 || sets[0].Discs[0].Preferred != first || sets[0].Discs[1].Preferred != second || sets[0].Discs[1].Card != "" {
				t.Fatalf("fold/refresh lost exact slots: %+v %v, refresh %+v\n%s", sets, err, refresh.DiscSets, data)
			}
			roms := t.TempDir()
			for _, key := range []string{first, second} {
				writeFoldFile(t, filepath.Join(roms, "Package", key+".iso"), "synthetic")
			}
			observed, err := exporter.ObserveCatalogInput(roms, "Package")
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := exporter.NewLookupCatalog(root, "")
			if err != nil {
				t.Fatal(err)
			}
			resolver, err := catalog.Open(platform)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := resolver.ResolveBindings([]exporter.ObservedInput{observed}, true)
			if err != nil || !strings.Contains(plan.Records[0].Reason, "declared disc set") {
				t.Fatalf("folded declaration did not bind package: %+v %v", plan, err)
			}
		})
	}
}
