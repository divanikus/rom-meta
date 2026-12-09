package catalogfold

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/cataloghistory"
)

// Kill a real writer without running its defers. The parent only gives it
// the unique test root and a boundary at which to stop.
func TestHistoryInterruptedWriter(t *testing.T) {
	if os.Getenv("ROMMETA_TEST_T2_CHILD") != "1" {
		return
	}
	root := os.Getenv("ROMMETA_TEST_T2_ROOT")
	point := os.Getenv("ROMMETA_TEST_T2_AT")
	tx := historyEdit(t, root)
	count := 0
	tx.rename = func(from, to string) error {
		count++
		if count == 1 && point == "prepared" {
			os.Exit(79)
		}
		err := renameFoldDirectory(from, to)
		if err == nil && (count == 1 && point == "renamed" || count == 2 && point == "activated") {
			os.Exit(79)
		}
		return err
	}
	tx.removeOriginal = func(string) error { os.Exit(79); return nil }
	t.Fatal("writer missed interruption", tx.commit(false))
}

func historyEdit(t *testing.T, root string) *platformTransaction {
	t.Helper()
	tx, err := startPlatformTransaction(t.Context(), root, "Console", "cli", "testbatch")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tx.abort)
	tx.history = true
	tx.describeFold(Group{Ignored: true, Keep: GameRef{Folder: "Other"}, Merge: []GameRef{{Folder: "Game"}}})
	writeFoldFile(t, filepath.Join(tx.stagePath, "Game", "game.yaml"), "title: Updated\n")
	return tx
}

func inspectOne(t *testing.T, root, state string) cataloghistory.Status {
	t.Helper()
	rows, err := cataloghistory.Inspect(root)
	if err != nil || len(rows) != 1 || rows[0].State != state {
		t.Fatalf("want %s, got %+v %v", state, rows, err)
	}
	again, err := cataloghistory.Inspect(root)
	if err != nil || !reflect.DeepEqual(rows, again) {
		t.Fatal("inspection changed state", again, err)
	}
	return rows[0]
}

func TestHistoryProcessRestart(t *testing.T) {
	for _, tc := range []struct{ point, observed, resolved string }{
		{"prepared", "unapplied", "aborted"},
		{"renamed", "recovery_required", "recovery_required"},
		{"activated", "published_unfinalized", "cleanup_pending"},
		{"committed", "cleanup_pending", "cleanup_pending"},
	} {
		t.Run(tc.point, func(t *testing.T) {
			root := t.TempDir()
			live := filepath.Join(root, "platforms", "Console", "Game", "game.yaml")
			writeFoldFile(t, live, "title: Original\n")
			cmd := exec.Command(os.Args[0], "-test.run=^TestHistoryInterruptedWriter$")
			cmd.Env = append(os.Environ(), "ROMMETA_TEST_T2_CHILD=1", "ROMMETA_TEST_T2_ROOT="+root, "ROMMETA_TEST_T2_AT="+tc.point)
			out, err := cmd.CombinedOutput()
			var exited *exec.ExitError
			if !errors.As(err, &exited) || exited.ExitCode() != 79 {
				t.Fatalf("child: %v %s", err, out)
			}
			s := inspectOne(t, root, tc.observed)
			if tc.point != "prepared" && s.Backup == "" {
				t.Fatal("missing recovery location")
			}
			if tc.point == "renamed" && s.Stage == "" {
				t.Fatal("missing stage")
			}
			for i := 0; i < 2; i++ {
				release, err := catalogedit.Lock(root)
				if tc.point == "renamed" {
					if err == nil {
						release()
						t.Fatal("write allowed during incomplete swap")
					}
					if _, err := os.Stat(live); !os.IsNotExist(err) {
						t.Fatal("writer replayed the swap")
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					release()
					want := "title: Updated\n"
					if tc.point == "prepared" {
						want = "title: Original\n"
					}
					if got := readFoldFile(t, live); got != want {
						t.Fatal("unexpected replay", got)
					}
				}
				resolved := inspectOne(t, root, tc.resolved)
				if tc.point == "prepared" && resolved.Stage == "" {
					t.Fatal("reconciliation hid an abandoned stage")
				}
			}
		})
	}
}

func TestHistoryFailureBoundaries(t *testing.T) {
	for _, scenario := range []string{"first rename", "activation", "rollback", "verification", "lost object", "record write", "cleanup", "out of space"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			original := filepath.Join(root, "platforms", "Console", "Game", "game.yaml")
			writeFoldFile(t, original, "title: Original\n")
			tx := historyEdit(t, root)
			failure := errors.New("injected I/O failure")
			calls := 0
			var displaced string
			tx.rename = func(from, to string) error {
				calls++
				if calls == 1 && scenario == "first rename" || calls == 2 && scenario == "activation" || calls >= 2 && scenario == "rollback" {
					return failure
				}
				if err := renameFoldDirectory(from, to); err != nil {
					return err
				}
				if calls == 2 {
					switch scenario {
					case "verification":
						writeFoldFile(t, original, "title: External\n")
					case "lost object":
						paths, _ := filepath.Glob(filepath.Join(root, ".rommeta", "history", "objects", "*", "*"))
						if len(paths) != 1 {
							t.Fatal(paths)
						}
						if err := os.Remove(paths[0]); err != nil {
							t.Fatal(err)
						}
					case "record write":
						records := filepath.Join(root, ".rommeta", "history", "transactions")
						displaced = records + ".displaced"
						if err := os.Rename(records, displaced); err != nil {
							t.Fatal(err)
						}
						writeFoldFile(t, records, "blocked")
					}
				}
				return nil
			}
			if scenario == "cleanup" {
				tx.removeOriginal = func(string) error { return failure }
			}
			if scenario == "out of space" {
				// An unavailable object store must fail before either live rename.
				writeFoldFile(t, filepath.Join(root, ".rommeta", "history", "objects"), "occupied")
			}
			err := tx.commit(false)
			if err == nil {
				t.Fatal("expected failure")
			}
			tx.abort()
			switch scenario {
			case "first rename", "activation", "out of space":
				if tx.published || readFoldFile(t, original) != "title: Original\n" {
					t.Fatal(err)
				}
				if scenario == "out of space" {
					if calls != 0 {
						t.Fatal("publication despite storage failure")
					}
				} else {
					inspectOne(t, root, "aborted")
				}
			case "rollback":
				if !tx.preserveStage || !strings.Contains(err.Error(), tx.stageRoot) {
					t.Fatal(err)
				}
				inspectOne(t, root, "recovery_required")
			case "verification", "lost object":
				inspectOne(t, root, "uncertain")
				if unlock, e := catalogedit.Lock(root); e == nil {
					unlock()
					t.Fatal("unresolved publication allowed a writer")
				}
			case "record write":
				records := strings.TrimSuffix(displaced, ".displaced")
				if err := os.Remove(records); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(displaced, records); err != nil {
					t.Fatal(err)
				}
				inspectOne(t, root, "published_unfinalized")
			case "cleanup":
				inspectOne(t, root, "cleanup_pending")
			}
			if tx.published {
				if tx.backupPath == "" || readFoldFile(t, filepath.Join(tx.backupPath, "Game", "game.yaml")) != "title: Original\n" {
					t.Fatal("original lost", err)
				}
			}
		})
	}
}

func TestHistoryPackedAndLooseMerge(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprint(packed), func(t *testing.T) {
			root := t.TempDir()
			webPlanFixture(t, root)
			dir := filepath.Join(root, "platforms", "Console")
			writeFoldFile(t, filepath.Join(dir, "Two", "media", "box-front.launchbox.jpg"), "cover")
			if err := os.Mkdir(filepath.Join(dir, "Two", "empty"), 0755); err != nil {
				t.Fatal(err)
			}
			name := "game.yaml"
			if packed {
				catalogfstest.Pack(t, dir)
				name = "metadata.zip"
			}
			old := []byte(readFoldFile(t, filepath.Join(dir, "Two", name)))
			r, err := Fold(Options{DataRoot: root, Apply: true, History: true, KeepBackup: true})
			if err != nil || r.AppliedGroupCount != 1 {
				t.Fatal(err, r)
			}
			s := inspectOne(t, root, "committed")
			if s.Backup == "" || s.ID != r.PlatformResults[0].TransactionID || s.StoredBytes < int64(len(old)) {
				t.Fatal(s)
			}
			objects, _ := filepath.Glob(filepath.Join(root, ".rommeta", "history", "objects", "*", "*"))
			found := false
			for _, p := range objects {
				data, e := os.ReadFile(p)
				if e != nil {
					t.Fatal(e)
				}
				if bytes.Equal(data, old) {
					found = true
				}
			}
			if !found {
				t.Fatal("lost exact preimage")
			}
			if err := os.WriteFile(filepath.Join(r.Backups[0], "Two", name), []byte("mutated"), 0644); err != nil {
				t.Fatal(err)
			}
			inspectOne(t, root, "committed")
		})
	}
}

func TestHistorySplitAndKeepSeparate(t *testing.T) {
	root := t.TempDir()
	_, plan := splitFixture(t, root)
	result, err := Split(SplitOptions{DataRoot: root, Apply: true, History: true, ReviewPlan: plan})
	if err != nil {
		t.Fatal(err)
	}
	if s := inspectOne(t, root, "committed"); s.ID != result.TransactionID || s.Backup != "" {
		t.Fatal(s)
	}
	root = t.TempDir()
	webPlanFixture(t, root)
	p, err := BuildPlan(Options{Platform: "Console", DataRoot: root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	out, err := p.ApplyOperationWithHistory(context.Background(), []Decision{{ID: 0, Revision: p.Groups[0].Revision, Action: "separate"}}, false, "batch", true)
	if err != nil || out.KeptSeparate != 1 {
		t.Fatal(out, err)
	}
	if s := inspectOne(t, root, "committed"); s.OperationID != "batch" {
		t.Fatal(s)
	}
}
