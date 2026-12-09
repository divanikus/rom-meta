package catalogfold

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRecordedMAME(t *testing.T) {
	for _, mode := range []string{"cli", "web", "binding conflict", "history retention", "ordinary and native"} {
		t.Run(mode, func(t *testing.T) {
			root, old := mameFixture(t, false, nil)
			if mode == "ordinary and native" {
				writeFoldGame(t, root, "Arcade", "Orbit USA", "orbit_us", "Orbit", "991")
				writeFoldGame(t, root, "Arcade", "Orbit Japan", "orbit_jp", "Orbit", "991")
			}
			dir := filepath.Join(root, "platforms", "Arcade")
			path := filepath.Join(root, "bindings", "romsets", "mame", old.Snapshot, "catalog.yaml")
			before := arcadePayload(t, dir)
			binding := readFoldFile(t, path)
			var id string
			if mode == "web" {
				p, err := BuildPlan(Options{Platform: "Arcade", DataRoot: root}, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer p.Close()
				g := p.Groups[0]
				res, err := p.ApplyOperationWithHistory(t.Context(), []Decision{{ID: g.ID, Revision: g.Revision, Action: "merge"}}, false, "recorded", true)
				if err != nil || res.Applied != 1 {
					t.Fatal(res, err)
				}
				id = res.TransactionID
			} else {
				res, err := Fold(Options{DataRoot: root, Platform: "Arcade", Apply: true, History: true, KeepBackup: mode == "history retention"})
				if err != nil || res.AppliedGroupCount < 1 {
					t.Fatal(res.AppliedGroupCount, err)
				}
				id = res.PlatformResults[0].TransactionID
				if mode == "history retention" {
					if len(res.Backups) != 1 || readFoldFile(t, filepath.Join(res.Backups[0], "bindings", "romsets", "mame", old.Snapshot, "catalog.yaml")) != binding {
						t.Fatal("missing original binding")
					}
				}
			}
			after := arcadePayload(t, dir)
			newBinding := readFoldFile(t, path)
			if newBinding == binding || id == "" {
				t.Fatal("not recorded")
			}
			if mode == "binding conflict" {
				preview, err := PreviewReverse(t.Context(), root, id)
				if err != nil || !preview.Eligible {
					t.Fatal(err, preview.Hold)
				}
				if err := os.WriteFile(path, []byte(newBinding+"\n# manual change\n"), 0644); err != nil {
					t.Fatal(err)
				}
				out, err := ApplyReverse(t.Context(), root, id, "undo", preview.Revision, "web", false)
				if err == nil || out.Published || !strings.Contains(err.Error(), "binding") || !reflect.DeepEqual(after, arcadePayload(t, dir)) {
					t.Fatal(out, err)
				}
				return
			}
			undo := reverseOnce(t, root, id, "undo")
			if !reflect.DeepEqual(before, arcadePayload(t, dir)) || readFoldFile(t, path) != binding {
				t.Fatal("incomplete MAME undo")
			}
			reverseOnce(t, root, undo, "redo")
			if !reflect.DeepEqual(after, arcadePayload(t, dir)) || readFoldFile(t, path) != newBinding {
				t.Fatal("incomplete MAME redo")
			}
		})
	}
}

func arcadePayload(t *testing.T, dir string) map[string]string {
	tree := physicalTree(t, dir)
	delete(tree, "_index.sqlite")
	delete(tree, "_catalog-revision")
	return tree
}

func TestRecordedMAMENeverFallsBack(t *testing.T) {
	root, old := mameFixture(t, false, nil)
	plan, err := prepareMAMEFold(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	path := filepath.Join(root, "bindings", "romsets", "mame", old.Snapshot, "catalog.yaml")
	before := readFoldFile(t, path)
	if err = plan.finish(root, Options{History: true, Apply: true}, &PlatformResult{}, &[]Group{}); err == nil || readFoldFile(t, path) != before {
		t.Fatal("missing recorded publication must stop before ordinary apply", err)
	}
}
