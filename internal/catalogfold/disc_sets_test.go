package catalogfold

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogyaml"
)

func TestDiscReferenceScanUnderscoreCard(t *testing.T) {
	dir := t.TempDir()
	writeFoldFile(t, filepath.Join(dir, "_service", "notes.txt"), "service")
	writeFoldFile(t, filepath.Join(dir, "_Companion", "game.yaml"), "title: Companion\n")
	refs := discReferences{path: dir}
	if err := refs.load(); err != nil || len(refs.folders) != 1 || !refs.folders["_Companion"] {
		t.Fatalf("folders=%v err=%v", refs.folders, err)
	}
	writeFoldFile(t, filepath.Join(dir, "_Incomplete", "fingerprints.yaml"), "items: []\n")
	refs = discReferences{path: dir}
	if err := refs.load(); !os.IsNotExist(err) {
		t.Fatalf("expected missing card document, got %v", err)
	}
}

func TestFoldPreservesExternalCompanionAndHoldsConflicts(t *testing.T) {
	const platform = "Sega - Saturn"
	const usa, europe, companion = "Signal (USA)", "Signal (Europe)", "Signal Supplement"
	const declaration = "disc_sets:\n  Complete signal:\n    discs:\n      - number: 1\n        preferred: "
	for _, conflict := range []bool{false, true} {
		name := "external companion"
		if conflict {
			name = "conflicting declarations"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFoldGame(t, root, platform, usa, usa, "Signal", "10")
			writeFoldGame(t, root, platform, europe, europe, "Signal", "10")
			writeFoldGame(t, root, platform, companion, companion, companion, "20")
			add := func(folder string) {
				path := filepath.Join(root, "platforms", platform, folder, "game.yaml")
				writeFoldFile(t, path, readFoldFile(t, path)+declaration+folder+
					"\n      - number: 2\n        card: "+companion+"\n        preferred: "+companion+"\n")
			}
			add(usa)
			if conflict {
				add(europe)
			}
			result, err := Fold(Options{DataRoot: root, Platform: platform, Apply: true})
			if err != nil {
				t.Fatal(err)
			}
			if conflict {
				if result.HeldGroupCount != 1 || result.AppliedGroupCount != 0 || !strings.Contains(result.Groups[0].HoldReason, "disc_sets") {
					t.Fatalf("conflicting declarations were not held: %+v", result)
				}
				return
			}
			if result.AppliedGroupCount != 1 {
				t.Fatalf("valid outgoing companion blocked fold: %+v", result)
			}
			path := filepath.Join(root, "platforms", platform, result.Groups[0].Keep.Folder, "game.yaml")
			doc, err := catalogyaml.Parse([]byte(readFoldFile(t, path)))
			if err != nil {
				t.Fatal(err)
			}
			sets, err := catalogyaml.DiscSets(doc.Root())
			if err != nil || len(sets) != 1 || sets[0].Discs[1].Card != companion {
				t.Fatalf("lost surviving exact companion: %+v %v", sets, err)
			}
		})
	}
}

func TestFoldResolvesDiscSetCompanions(t *testing.T) {
	const platform = "Sega - Mega CD & Sega CD"
	const first = "Example (USA) (Disc 1)"
	const second = "Example (USA) (Disc 2)"
	for _, test := range []struct {
		name  string
		owner string
		third bool
	}{
		{"retained declaration", first, false},
		{"absorbed declaration", second, false},
		{"third card references absorbed card", "Unrelated", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeFoldGame(t, root, platform, first, first, "Example", "100")
			writeFoldGame(t, root, platform, second, second, "Example", "100")
			if test.third {
				writeFoldGame(t, root, platform, test.owner, "Unrelated disc", "Unrelated", "200")
			}
			local, companion := first, second
			if test.owner == second {
				local, companion = second, first
			}
			if test.third {
				local = "Unrelated disc"
			}
			path := filepath.Join(root, "platforms", platform, test.owner, "game.yaml")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, []byte("disc_sets:\n  Complete:\n    discs:\n      - number: 1\n        preferred: "+local+"\n      - number: 2\n        card: "+companion+"\n        preferred: "+companion+"\n        note: preserve me\n")...)
			writeFoldFile(t, path, string(data))
			if !test.third {
				// The alternative shares the exact companion card and must move
				// with the preferred member. Keep the card's other evidence.
				target := filepath.Join(root, "platforms", platform, companion, "game.yaml")
				raw := readContentMap(t, target)
				raw["releases"].(map[string]any)["Alternate exact dump"] = map[string]any{"source": "redump", "note": "authority note"}
				writeContentMap(t, target, raw)
				writeFoldFile(t, path, string(data)+"        alternatives: [Alternate exact dump]\n")
			}
			preview, err := BuildPlan(Options{DataRoot: root, Platform: platform, Context: context.Background()}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer preview.Close()
			if len(preview.Groups) != 1 {
				t.Fatalf("browser preview: %+v", preview.Groups)
			}
			group := preview.Groups[0]
			if test.third && (group.Status != "blocked" || !strings.Contains(group.Reason, test.owner)) ||
				!test.third && (group.Status != "ready" || len(group.Group.DiscSetChanges) != 1) {
				t.Fatalf("missing browser reference preview: %+v", group)
			}
			result, err := Fold(Options{DataRoot: root, Platform: platform, Apply: true})
			if err != nil {
				t.Fatal(err)
			}
			if test.third {
				if result.HeldGroupCount != 1 || result.AppliedGroupCount != 0 || !strings.Contains(result.Groups[0].HoldReason, test.owner) {
					t.Fatalf("expected actionable hold, got %+v", result)
				}
				if _, err := os.Stat(filepath.Join(root, "platforms", platform, second, "game.yaml")); err != nil {
					t.Fatal(err)
				}
				return
			}
			if result.AppliedGroupCount != 1 {
				t.Fatalf("expected fold, got %+v", result)
			}
			path = filepath.Join(root, "platforms", platform, result.Groups[0].Keep.Folder, "game.yaml")
			data, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := catalogyaml.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			sets, err := catalogyaml.DiscSets(doc.Root())
			if err != nil || len(sets) != 1 {
				t.Fatalf("disc sets: %+v, %v", sets, err)
			}
			slot := sets[0].Discs[1]
			if slot.Card != "" || slot.Preferred != companion || !reflect.DeepEqual(slot.Alternatives, []string{"Alternate exact dump"}) || !strings.Contains(string(data), "note: preserve me") {
				t.Fatalf("expected local exact release and preserved field, got %+v\n%s", slot, data)
			}
		})
	}
}
