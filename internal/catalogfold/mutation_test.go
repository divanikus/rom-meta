package catalogfold

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
)

func TestRecordedMAMEBindingFailure(t *testing.T) {
	root, old := mameFixture(t, false, nil)
	live := filepath.Join(root, "platforms", "Arcade")
	before := arcadePayload(t, live)
	binding := filepath.Join("bindings", "romsets", "mame", old.Snapshot, "catalog.yaml")
	original := readFoldFile(t, filepath.Join(root, binding))
	plan, err := prepareMAMEFold(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	tx, err := startPlatformTransaction(t.Context(), root, "Arcade", "cli", catalogtxn.NewID())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.abort()
	tx.history = true
	if err = tx.stageMAME(plan, nil); err != nil {
		t.Fatal(err)
	}
	observed := false
	tx.rename = func(from, to string) error {
		if err := renameFoldDirectory(from, to); err != nil {
			return err
		}
		if from == tx.stagePath {
			rows, err := cataloghistory.Inspect(root)
			if err != nil || len(rows) != 1 || rows[0].State != "uncertain" {
				t.Fatal(rows, err)
			}
			if err = cataloghistory.Reconcile(t.Context(), root, "Arcade"); err == nil {
				t.Fatal("accepted mixed publication")
			}
			observed = true
			if err = os.Remove(filepath.Join(tx.stageRoot, binding)); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	if err = tx.commit(false); err == nil || tx.published || !observed {
		t.Fatal(observed, tx.published, err)
	}
	rows, err := cataloghistory.Inspect(root)
	if err != nil || len(rows) != 1 || rows[0].State != "aborted" || readFoldFile(t, filepath.Join(root, binding)) != original || !reflect.DeepEqual(before, arcadePayload(t, live)) {
		t.Fatal(rows, err)
	}
}

func TestMutationMediaCost(t *testing.T) {
	for _, n := range []int{1, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			root := t.TempDir()
			writeFoldGame(t, root, "Console", "Orbit", "orbit", "Orbit", "991")
			media := func(base string, i int) string {
				return filepath.Join(base, "platforms", "Console", "Orbit", "media", fmt.Sprintf("%03d.png", i))
			}
			const size = 4096
			for i := 0; i < n; i++ {
				writeFoldFile(t, media(root, i), strings.Repeat("a", size))
			}
			mutate := func(stage string) error {
				for i := 0; i < n; i++ {
					path := media(stage, i)
					old, err := os.Stat(path)
					if err != nil {
						return err
					}
					if err = os.WriteFile(path, []byte(strings.Repeat("b", size)), 0644); err != nil {
						return err
					}
					if err = os.Chtimes(path, old.ModTime(), old.ModTime()); err != nil {
						return err
					}
				}
				return nil
			}
			canceled := errors.New("simulated failed provider")
			if _, err := RecordMutation(t.Context(), root, "Console", "cli", "media", func(stage string) error {
				if err := mutate(stage); err != nil {
					return err
				}
				return canceled
			}); !errors.Is(err, canceled) {
				t.Fatal(err)
			}
			preview, err := PreviewMutation(t.Context(), root, "Console", "cli", "media", mutate)
			if err != nil || preview.ID != "" || preview.Published {
				t.Fatal(preview, err)
			}
			if rows, err := cataloghistory.Inspect(root); err != nil || len(rows) != 0 || readFoldFile(t, media(root, 0)) != strings.Repeat("a", size) {
				t.Fatal(rows, err)
			}
			// Sample logical file lengths at the prepared and activated checkpoints
			// in a second, equivalent transaction. Include manifests and directories' files.
			checkpoint := t.TempDir()
			if err := copyMutationTree(t.Context(), filepath.Join(root, "platforms"), filepath.Join(checkpoint, "platforms")); err != nil {
				t.Fatal(err)
			}
			bytesOnDisk := func() int64 {
				var total int64
				if err := filepath.WalkDir(checkpoint, func(_ string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					info, err := d.Info()
					if err == nil {
						total += info.Size()
					}
					return err
				}); err != nil {
					t.Fatal(err)
				}
				return total
			}
			baseline := bytesOnDisk()
			tx, err := stageMutation(t.Context(), checkpoint, "Console", "cli", false, true, false)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.abort()
			if err := mutate(tx.stageRoot); err != nil {
				t.Fatal(err)
			}
			tx.changes.Actions = []catalogtxn.Action{{Kind: "media", Inputs: []string{"Orbit"}, Targets: []string{"Orbit"}}}
			var peak int64
			tx.rename = func(from, to string) error {
				peak = max(peak, bytesOnDisk()-baseline)
				err := renameFoldDirectory(from, to)
				peak = max(peak, bytesOnDisk()-baseline)
				return err
			}
			if err = tx.commit(false); err != nil || peak < preview.Cost.PeakBytes {
				t.Fatal(peak, preview.Cost, err)
			}
			t.Logf("sampled extra logical bytes at swaps (with manifest) %d", peak)
			applied, err := RecordMutation(t.Context(), root, "Console", "cli", "media", mutate)
			if err != nil || !applied.Published {
				t.Fatal(applied, err)
			}
			for _, c := range []MutationCost{preview.Cost, applied.Cost} {
				if c.Paths != n || c.ChangedBytes != int64(n*size) || c.NewBytes != size || c.ReusedBytes != int64((n-1)*size) || c.PeakBytes != c.StageBytes+size {
					t.Fatalf("unexpected cost %+v", c)
				}
			}
			t.Logf("preview %+v apply %+v", preview.Cost, applied.Cost)
			reverseOnce(t, root, applied.ID, "undo")
			for i := 0; i < n; i++ {
				if readFoldFile(t, media(root, i)) != strings.Repeat("a", size) {
					t.Fatal(i)
				}
			}
		})
	}
}
