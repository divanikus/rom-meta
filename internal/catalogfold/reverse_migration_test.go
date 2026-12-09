package catalogfold

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogtxn"
)

const migrationInverseV1 = "# retain original spelling\ntitle: Orbit\ndefault_release: retail\nreleases: {retail: {}}\n"
const migrationInverseV2 = "schema_version: 2\ntitle: Orbit\neditions: {base: {releases: {retail: {}}}}\n"

func migrationInverseFixture(t *testing.T, packed bool) (string, *platformTransaction) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "platforms", "Console")
	writeFoldFile(t, filepath.Join(dir, "_catalog.yaml"), "schema_version: 0\n")
	writeFoldFile(t, filepath.Join(dir, "_platform.yaml"), "schema_version: 1\nname: Console\n")
	writeFoldFile(t, filepath.Join(dir, "_Orbit", "game.yaml"), migrationInverseV1)
	writeFoldFile(t, filepath.Join(dir, "_Orbit", "media", "box-front.launchbox.jpg"), "cover")
	if packed {
		catalogfstest.Pack(t, dir)
	}
	tx, err := stageMutation(t.Context(), root, "Console", "cli", false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tx.abort)
	tx.changes.BeforeSchema, tx.changes.CatalogSchema = 1, 2
	tx.changes.Actions = []catalogtxn.Action{{Kind: "migrate", Inputs: []string{"_Orbit"}, Targets: []string{"_Orbit"}}}
	writeFoldFile(t, filepath.Join(tx.stagePath, "_catalog.yaml"), "schema_version: 2\n")
	writeFoldFile(t, filepath.Join(tx.stagePath, "_platform.yaml"), "schema_version: 2\nname: Console\n")
	if err := catalogfs.WriteFile(filepath.Join(tx.stagePath, "_Orbit", "game.yaml"), []byte(migrationInverseV2), 0644); err != nil {
		t.Fatal(err)
	}
	return root, tx
}

func TestReverseMigrationExact(t *testing.T) {
	for _, layout := range []string{"loose", "packed"} {
		t.Run(layout, func(t *testing.T) {
			root, tx := migrationInverseFixture(t, layout == "packed")
			tree := func() map[string]string {
				v := physicalTree(t, tx.originalPath)
				delete(v, "_index.sqlite")
				delete(v, "_catalog-revision")
				return v
			}
			before := tree()
			if err := tx.commit(false); err != nil {
				t.Fatal(err)
			}
			tx.abort()
			after := tree()
			writeFoldFile(t, filepath.Join(tx.originalPath, "_catalog-revision"), "updated")
			undo := reverseOnce(t, root, tx.changes.ID, "undo")
			if !reflect.DeepEqual(tree(), before) {
				t.Fatalf("incorrect v1 restore %v", tree())
			}
			detail, err := HistoryDetail(t.Context(), root, undo)
			if err != nil || !detail.Eligible || detail.BeforeSchema != 2 || detail.CatalogSchema != 1 {
				t.Fatal(err, detail)
			}
			reverseOnce(t, root, undo, "redo")
			if !reflect.DeepEqual(tree(), after) {
				t.Fatalf("incorrect v2 restore %v", tree())
			}
		})
	}
}

func TestMigrationRejectsPartialAndDrift(t *testing.T) {
	for _, issue := range []string{"mixed source", "mixed target", "omitted card", "header", "unrecorded", "stage changed", "media drift", "new card"} {
		t.Run(issue, func(t *testing.T) {
			root, tx := migrationInverseFixture(t, false)
			before := physicalTree(t, tx.originalPath)
			switch issue {
			case "mixed source", "mixed target", "omitted card":
				v1, v2 := migrationInverseV1, migrationInverseV2
				if issue == "mixed source" {
					v1 = v2
				}
				if issue == "mixed target" {
					v2 = v1
				}
				writeFoldFile(t, filepath.Join(tx.originalPath, "Extra", "game.yaml"), v1)
				writeFoldFile(t, filepath.Join(tx.stagePath, "Extra", "game.yaml"), v2)
				if issue != "omitted card" {
					tx.changes.Actions[0].Inputs = []string{"Extra", "_Orbit"}
					tx.changes.Actions[0].Targets = tx.changes.Actions[0].Inputs
				}
				if err := tx.checkSchemas(nil); err == nil {
					t.Fatal("accepted inconsistent migration graphs")
				}
				return
			case "header":
				writeFoldFile(t, filepath.Join(tx.stagePath, "_catalog.yaml"), "schema_version: 0\n")
			case "unrecorded":
				tx.history = false
			case "stage changed":
				tx.verifyReverse = func() error {
					writeFoldFile(t, filepath.Join(tx.stagePath, "_Orbit", "media", "box-front.launchbox.jpg"), "other")
					return nil
				}
			case "media drift", "new card":
				if err := tx.commit(false); err != nil {
					t.Fatal(err)
				}
				tx.abort()
				if issue == "media drift" {
					p := filepath.Join(tx.originalPath, "_Orbit", "media", "box-front.launchbox.jpg")
					info, err := os.Stat(p)
					if err != nil {
						t.Fatal(err)
					}
					writeFoldFile(t, p, "other")
					if err := os.Chtimes(p, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				} else {
					writeFoldFile(t, filepath.Join(tx.originalPath, "More", "game.yaml"), migrationInverseV2)
				}
				e, err := PreviewReverse(t.Context(), root, tx.changes.ID)
				if err != nil || e.Eligible || !strings.Contains(e.Hold, "contents changed") {
					t.Fatal(e, err)
				}
				return
			}
			err := tx.commit(false)
			if err == nil || tx.published || !reflect.DeepEqual(before, physicalTree(t, tx.originalPath)) {
				t.Fatal("unsafe publication", err)
			}
			if issue == "stage changed" && !strings.Contains(err.Error(), "stage changed") {
				t.Fatal(err)
			}
		})
	}
}
