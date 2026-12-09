package catalogfold

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	"rommeta/internal/taskprogress"
)

func beginPlatformTransaction(root, platform string) (*platformTransaction, error) {
	return startPlatformTransaction(context.Background(), root, platform, "cli", "test")
}

func TestGuardWholePlatformDuringFold(t *testing.T) {
	for _, mode := range []string{"same stat", "archive", "empty folder", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			webPlanFixture(t, root)
			path := filepath.Join(root, "platforms", "Console")
			writeFoldGame(t, root, "Console", "Neighbor", "Neighbor (USA)", "Neighbor", "42")
			neighbor := filepath.Join(path, "Neighbor", "game.yaml")
			if mode == "archive" {
				catalogfstest.Pack(t, path)
				neighbor = filepath.Join(path, "Neighbor", "metadata.zip")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var external []byte
			got, err := Fold(Options{Context: ctx, DataRoot: root, Apply: true, Progress: func(p taskprogress.Snapshot) {
				if p.Stage != "committing" {
					return
				}
				switch mode {
				case "cancel":
					cancel()
				case "empty folder":
					if err := os.Mkdir(filepath.Join(path, "External"), 0755); err != nil {
						t.Fatal(err)
					}
				default:
					// Replace bytes without relying on the timestamp resolution of a share.
					info, err := os.Stat(neighbor)
					if err != nil {
						t.Fatal(err)
					}
					external, err = os.ReadFile(neighbor)
					if err != nil {
						t.Fatal(err)
					}
					external[len(external)/2] ^= 1
					if err = os.WriteFile(neighbor, external, 0644); err != nil {
						t.Fatal(err)
					}
					if err = os.Chtimes(neighbor, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				}
			}})
			if err == nil || got.AppliedGroupCount != 0 || len(got.PlatformResults) != 0 {
				t.Fatalf("stale publication: %+v, %v", got, err)
			}
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			} else if !strings.Contains(err.Error(), "catalog changed") {
				t.Fatal(err)
			}
			for _, name := range []string{"One", "Two"} {
				if _, err := os.Stat(filepath.Join(path, name)); err != nil {
					t.Fatal(err)
				}
			}
			if external != nil {
				b, e := os.ReadFile(neighbor)
				if e != nil || !reflect.DeepEqual(b, external) {
					t.Fatal("lost unrelated edit", e)
				}
			}
			if mode == "empty folder" {
				if _, e := os.Stat(filepath.Join(path, "External")); e != nil {
					t.Fatal(e)
				}
			}
			assertNoHistory(t, root)
		})
	}
}

func TestGuardSplitDuringPublish(t *testing.T) {
	for _, cancelled := range []bool{true, false} {
		root := t.TempDir()
		_, plan := splitFixture(t, root)
		ctx, cancel := context.WithCancel(context.Background())
		opts := SplitOptions{Context: ctx, DataRoot: root, ReviewPlan: plan, Apply: true, Progress: func(p taskprogress.Snapshot) {
			if p.Stage == "committing split" {
				if cancelled {
					cancel()
				} else {
					writeFoldFile(t, filepath.Join(root, "platforms", "Console", "Outside", "game.yaml"), "title: External\n")
				}
			}
		}}
		got, err := Split(opts)
		cancel()
		if err == nil || got.TransactionID != "" || cancelled && !errors.Is(err, context.Canceled) || !cancelled && !strings.Contains(err.Error(), "catalog changed") {
			t.Fatalf("split publication: %+v, %v", got, err)
		}
		if _, e := os.Stat(filepath.Join(root, "platforms", "Console", "Orbit Demo")); !os.IsNotExist(e) {
			t.Fatalf("unexpected split: %v", e)
		}
		assertNoHistory(t, root)
	}
}

func assertNoHistory(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, ".rommeta", "history")); !os.IsNotExist(err) {
		t.Fatalf("history unexpectedly present: %v", err)
	}
	if paths, err := filepath.Glob(filepath.Join(root, ".rommeta", "fold-*")); err != nil || len(paths) != 0 {
		t.Fatalf("leftover stages: %v %v", paths, err)
	}
}

func TestTransactionDescribesIntentAndPhysicalDelta(t *testing.T) {
	root := t.TempDir()
	webPlanFixture(t, root)
	tx, err := startPlatformTransaction(t.Context(), root, "Console", "web", "batch-id")
	if err != nil {
		t.Fatal(err)
	}
	defer tx.abort()
	tx.describeFold(Group{Keep: GameRef{Folder: "One"}, Merge: []GameRef{{Folder: "Two"}}, FileChanges: []FileChange{{FromFolder: "Two", Path: "media/a", Target: "media/b", Action: "relocate"}}})
	tx.describeFold(Group{Keep: GameRef{Folder: "A"}, Merge: []GameRef{{Folder: "B"}}, Ignored: true})
	tx.describeSplit(SplitGroup{Folder: "X", Parts: []SplitPart{{Folder: "X"}, {Folder: "Y"}}, Files: []SplitFile{{Path: "media/c", Targets: []SplitTarget{{Folder: "Y", Path: "media/d"}}}}})
	if err := os.Remove(filepath.Join(tx.stagePath, "Two", "game.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFoldFile(t, filepath.Join(tx.stagePath, "One", "game.yaml"), "title: Updated\n")
	writeFoldFile(t, filepath.Join(tx.stagePath, "One", "notes.txt"), "new")
	if err := tx.commit(false); err != nil {
		t.Fatal(err)
	}
	c := tx.changes
	if !tx.published || c.ID == "" || c.ParentID != "batch-id" || c.Platform != "Console" || c.Origin != "web" || c.ExpectedRevision == "" || len(c.Actions) != 3 {
		t.Fatalf("missing scope: %+v", c)
	}
	a, b, d := c.Actions[0], c.Actions[1], c.Actions[2]
	if a.Kind != "merge" || a.Inputs[1] != "Two" || a.Transfers[0].From != "Two/media/a" || a.Transfers[0].To != "One/media/b" || b.Kind != "separate" || b.Targets[0] != "B" || d.Kind != "split" || d.Transfers[0].To != "Y/media/d" {
		t.Fatal(c.Actions)
	}
	f := c.Files
	if len(f) != 3 || f[0].Path != "One/game.yaml" || f[0].Before == nil || f[0].After == nil || f[0].Before.SHA256 == f[0].After.SHA256 || f[1].Path != "One/notes.txt" || f[1].Before != nil || f[2].Path != "Two/game.yaml" || f[2].After != nil {
		t.Fatal(f)
	}
}

func TestNoOpAndSkippedFoldCreateNoHistory(t *testing.T) {
	root := t.TempDir()
	webPlanFixture(t, root)
	for _, opts := range []Options{{DataRoot: root}, {DataRoot: root, Review: func(ReviewPrompt) (ReviewDecision, error) { return ReviewSkip, nil }}} {
		result, err := Fold(opts)
		if err != nil || result.AppliedGroupCount != 0 || len(result.PlatformResults) != 1 || result.PlatformResults[0].TransactionID != "" {
			t.Fatal(result, err)
		}
		assertNoHistory(t, root)
	}
	tx, err := beginPlatformTransaction(root, "Console")
	if err != nil {
		t.Fatal(err)
	}
	defer tx.abort()
	if err = tx.commit(true); err != nil || tx.published || tx.backupPath != "" {
		t.Fatal("unexpected no-op publication", err)
	}
	tx.abort()
	assertNoHistory(t, root)
}
