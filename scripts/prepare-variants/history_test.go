package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/cataloghistory"
)

func TestVariantHistoryCreation(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint(packed), func(t *testing.T) {
			o, _, game := testFixture(t)
			if packed {
				catalogfstest.Pack(t, filepath.Dir(game))
			}
			before := tree(t, o.Catalog)
			o.History = true
			preview, err := run(o)
			if err != nil || len(preview.History) != 1 || preview.History[0].Published || preview.History[0].Cost.StageBytes == 0 {
				t.Fatal(preview, err)
			}
			if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
				t.Fatal("preview wrote output", err)
			}
			o.Apply = true
			result, err := run(o)
			if err != nil || len(result.History) != 1 || !result.History[0].Published {
				t.Fatal(result, err)
			}
			id := result.History[0].ID
			staged := tree(t, o.Out)
			unchanged := func() {
				t.Helper()
				repeat, err := run(o)
				if err != nil || repeat.Status != "unchanged" || len(repeat.History) != 1 || repeat.History[0].ID != id {
					t.Fatal(repeat, err)
				}
			}
			unchanged()
			if !reflect.DeepEqual(staged, tree(t, o.Out)) {
				t.Fatal("repeat rewrote staging")
			}
			reverse := func(id, action string) string {
				t.Helper()
				p, err := catalogfold.PreviewReverse(t.Context(), o.Out, id)
				if err != nil || !p.Eligible || p.Action != action {
					t.Fatal(p, err)
				}
				out, err := catalogfold.ApplyReverse(t.Context(), o.Out, id, action, p.Revision, "cli", false)
				if err != nil || !out.Published {
					t.Fatal(out, err)
				}
				return out.ID
			}
			undo := reverse(id, "undo")
			if _, err := os.Stat(filepath.Join(o.Out, "platforms", oPlatform())); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if _, err := run(o); err == nil {
				t.Fatal("undone stage treated as current")
			}
			reverse(undo, "redo")
			unchanged()
			if got := tree(t, o.Out); got[receiptName] != staged[receiptName] || got["source-policies.yaml"] != staged["source-policies.yaml"] {
				t.Fatal("shared files changed")
			}
			if !reflect.DeepEqual(before, tree(t, o.Catalog)) {
				t.Fatal("source changed")
			}
			if rows, err := cataloghistory.Inspect(o.Out); err != nil || len(rows) != 3 {
				t.Fatal(rows, err)
			}
		})
	}
}

func TestVariantHistoryCannotRetrofit(t *testing.T) {
	o, _, _ := testFixture(t)
	o.Apply = true
	if _, err := run(o); err != nil {
		t.Fatal(err)
	}
	before := tree(t, o.Out)
	o.History = true
	if _, err := run(o); err == nil || !strings.Contains(err.Error(), "history receipt") {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, tree(t, o.Out)) {
		t.Fatal("existing output changed")
	}
}
