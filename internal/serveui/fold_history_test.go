package serveui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogbackup"
	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
)

func TestFoldHistoryIndependentOfBackup(t *testing.T) {
	for _, tc := range []struct {
		name            string
		history, backup bool
	}{
		{"neither", false, false}, {"history only", true, false}, {"backup only", false, true}, {"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, h := batchFoldFixture(t)
			plan := buildFoldBatch(t, h)
			if tc.history {
				req := foldApplyRequest{Plan: plan.ID, History: true, Decisions: []catalogfold.Decision{{ID: 0, Revision: 1, Action: "merge"}}}
				cost, _ := catalogCall(t, h, "/api/catalog/fold-history", req)
				var result struct{ Estimates []catalogfold.MutationResult }
				if cost.Code != 200 || json.Unmarshal(cost.Body.Bytes(), &result) != nil || len(result.Estimates) != 1 || result.Estimates[0].Cost.NewBytes == 0 || result.Estimates[0].Published {
					t.Fatal(cost.Code, cost.Body.String())
				}
				if paths, err := filepath.Glob(filepath.Join(root, ".rommeta-preview-*")); err != nil || len(paths) != 0 {
					t.Fatal(paths, err)
				}
			}
			if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
				t.Fatal("preview created history", err)
			}
			w, _ := catalogCall(t, h, "/api/catalog/fold-apply", foldApplyRequest{
				Plan: plan.ID, History: tc.history, KeepBackup: tc.backup,
				Decisions: []catalogfold.Decision{{ID: 0, Revision: 1, Action: "merge"}},
			})
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			var response struct{ Result foldBatchResult }
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Result.Published) != 1 {
				t.Fatalf("missing publication: %+v", response.Result)
			}
			rows, err := cataloghistory.Inspect(root)
			if err != nil {
				t.Fatal(err)
			}
			if tc.history {
				if len(rows) != 1 || rows[0].ID != response.Result.Published[0].TransactionID || rows[0].State != "committed" || rows[0].Platform != "Console" {
					t.Fatalf("unexpected history: %+v", rows)
				}
			} else if len(rows) != 0 {
				t.Fatalf("recorded by default: %+v", rows)
			}
			backups, err := catalogbackup.List(root)
			if err != nil || len(backups) > 1 || (len(backups) == 1) != tc.backup {
				t.Fatalf("unexpected backups: %+v, %v", backups, err)
			}
		})
	}
}

func TestFoldHistoryPreflightsAllSelectedPlatforms(t *testing.T) {
	root, _ := batchFoldFixture(t)
	batch := &foldBatch{}
	defer batch.Close()
	for _, platform := range []string{"Console", "Other"} {
		plan, err := catalogfold.BuildPlan(catalogfold.Options{DataRoot: root, Platform: platform}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Groups) != 1 {
			t.Fatal(plan.Groups)
		}
		// Mark only the last group as binding-aware. Validation must reject
		// the batch before it can publish the ordinary first platform.
		if platform == "Other" {
			plan.Groups[0].Group.NativeDigest = "synthetic-mame"
		}
		batch.add(plan)
	}
	result, err := batch.Apply(t.Context(), []catalogfold.Decision{{ID: 0, Revision: 1, Action: "merge"}, {ID: 1, Revision: 1, Action: "merge"}}, false, true)
	if err == nil || !strings.Contains(err.Error(), "MAME") || len(result.Published) != 0 {
		t.Fatal(result, err)
	}
	for _, folder := range []string{"One", "Two"} {
		if _, err := os.Stat(filepath.Join(root, "platforms", "Console", folder, "game.yaml")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
		t.Fatal("failed batch created history", err)
	}
}

func TestFoldHistoryBrowserChoice(t *testing.T) {
	for _, s := range []string{"catalogHistoryChoice(decisions)", `id="catalog-history">`, "g.group.NativeDigest", "MAME binding changes", "keep_backup:keepBackup,history"} {
		if !strings.Contains(catalogFoldJS, s) {
			t.Errorf("missing fold history control %q", s)
		}
	}
}
