package catalogfold

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
)

// Exit at a real publication boundary. In particular, do not release the
// process lock, abort the transaction or run the staging cleanup defers.
func TestMigrationInterruptedWriter(t *testing.T) {
	if os.Getenv("ROMMETA_M4_TEST_CHILD") != "1" {
		return
	}
	root, point := os.Getenv("ROMMETA_M4_TEST_ROOT"), os.Getenv("ROMMETA_M4_TEST_POINT")
	release, err := catalogedit.LockMigration(root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if point == "lock" {
		os.Exit(79)
	}
	platform := "Console"
	predecessor := os.Getenv("ROMMETA_M4_TEST_PREVIOUS")
	var r *cataloghistory.Record
	var e HistoryEntry
	if predecessor != "" {
		e, r, err = historyTarget(t.Context(), root, predecessor)
		if err != nil || !e.Eligible || r.Changes().BeforeSchema == 0 || len(r.Changes().Actions) != 1 {
			t.Fatal(err, e)
		}
		platform = r.Changes().Platform
	}
	tx, err := stageMutation(t.Context(), root, platform, "cli", false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.abort()
	cards := []string{"_Orbit"}
	tx.changes.BeforeSchema, tx.changes.CatalogSchema = 1, 2
	tx.changes.Actions = []catalogtxn.Action{{Kind: "migrate", Inputs: cards, Targets: cards}}
	if r != nil {
		tx.changes.BeforeSchema, tx.changes.CatalogSchema = r.Changes().InverseSchemas()
		tx.changes.Reverses = predecessor
		tx.changes.Actions[0] = r.Changes().Actions[0]
		tx.changes.Actions[0].Kind = e.Action
		if err := r.Restore(t.Context(), tx.stagePath); err != nil {
			t.Fatal(err)
		}
		tx.verifyReverse = func() error { return r.VerifyInverse(tx.changes) }
	} else {
		writeFoldFile(t, filepath.Join(tx.stagePath, "_catalog.yaml"), "schema_version: 2\n")
		writeFoldFile(t, filepath.Join(tx.stagePath, "_platform.yaml"), "schema_version: 2\nname: Console\n")
		writeFoldFile(t, filepath.Join(tx.stagePath, "_Orbit", "game.yaml"), migrationInverseV2)
	}
	count := 0
	tx.rename = func(from, to string) error {
		count++
		if count == 1 && point == "prepared" {
			os.Exit(79)
		}
		err := renameFoldDirectory(from, to)
		if err == nil && (count == 1 && point == "renamed" || count == 2 && (point == "published" || point == "keep")) {
			os.Exit(79)
		}
		return err
	}
	tx.removeOriginal = func(string) error { os.Exit(79); return nil }
	t.Fatal("missed migration crash boundary", tx.commit(point == "keep"))
}

func crashMigration(t *testing.T, root, point, previous string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestMigrationInterruptedWriter$")
	cmd.Env = append(os.Environ(), "ROMMETA_M4_TEST_CHILD=1", "ROMMETA_M4_TEST_ROOT="+root, "ROMMETA_M4_TEST_POINT="+point, "ROMMETA_M4_TEST_PREVIOUS="+previous)
	output, err := cmd.CombinedOutput()
	if status, ok := err.(*exec.ExitError); !ok || status.ExitCode() != 79 {
		t.Fatalf("writer did not stop at %s: %v %s", point, err, output)
	}
}

func TestMigrationRecoveryRestart(t *testing.T) {
	for _, tc := range []struct{ point, state, action, resolved string }{
		{"prepared", "unapplied", "abort", "aborted"},
		{"renamed", "recovery_required", "restore", "aborted"},
		{"published", "published_unfinalized", "finalize", "committed"},
		{"keep", "published_unfinalized", "finalize", "committed"},
		{"sealed", "cleanup_pending", "cleanup", "committed"},
	} {
		t.Run(tc.point, func(t *testing.T) {
			root, tx := migrationInverseFixture(t, false)
			tx.abort()
			crashMigration(t, root, tc.point, "")
			before := physicalTree(t, root)
			s := inspectOne(t, root, tc.state)
			ctx := t.Context()
			preview, err := RecoverMigration(ctx, root, s.ID, "", false)
			if err != nil || preview.Revision == "" || preview.Applied || preview.Action != tc.action || !reflect.DeepEqual(before, physicalTree(t, root)) {
				t.Fatal(preview, err)
			}
			{
				if release, err := catalogedit.LockMigration(root); err == nil {
					release()
					t.Fatal("writer silently resolved pending migration")
				} else if !strings.Contains(err.Error(), "--recover") {
					t.Fatal(err)
				}
				if release, err := catalogedit.Lock(root); err == nil {
					release()
					t.Fatal("ordinary writer bypassed recovery")
				}
			}
			if _, err := RecoverMigration(ctx, root, s.ID, "stale", true); err == nil {
				t.Fatal("accepted stale preview")
			}
			inspectOne(t, root, tc.state)
			applied, err := RecoverMigration(ctx, root, s.ID, preview.Revision, true)
			if err != nil || !applied.Applied {
				t.Fatal(applied, err)
			}
			done := inspectOne(t, root, tc.resolved)
			if done.Stage != "" || (done.Backup != "") != (tc.point == "keep") {
				t.Fatal("incorrect cleanup", done)
			}
			b, err := os.ReadFile(filepath.Join(tx.originalPath, "_Orbit", "game.yaml"))
			want := migrationInverseV1
			if tc.resolved == "committed" {
				want = migrationInverseV2
			}
			if err != nil || string(b) != want {
				t.Fatal(string(b), err)
			}
			if _, err := RecoverMigration(ctx, root, s.ID, preview.Revision, true); err == nil {
				t.Fatal("accepted a replay")
			}
			if tc.resolved == "committed" {
				if _, err := os.Stat(filepath.Join(tx.originalPath, "_index.sqlite")); err != nil {
					t.Fatal(err)
				}
				if e, err := PreviewReverse(ctx, root, s.ID); err != nil || !e.Eligible {
					t.Fatal(e, err)
				}
			}
		})
	}
}

func TestMigrationRecoveryBeforePrepare(t *testing.T) {
	root := t.TempDir()
	crashMigration(t, root, "lock", "")
	unlock, err := catalogedit.LockMigration(root)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func recoverInterruptedInverse(t *testing.T, root, prior string, expectedRows int) string {
	t.Helper()
	crashMigration(t, root, "published", prior)
	rows, err := cataloghistory.Inspect(root)
	if err != nil || len(rows) != expectedRows || rows[0].State != "published_unfinalized" {
		t.Fatal(rows, err)
	}
	id := rows[0].ID
	p, err := RecoverMigration(t.Context(), root, id, "", false)
	if err != nil || p.Action != "finalize" {
		t.Fatal(p, err)
	}
	if out, err := RecoverMigration(t.Context(), root, id, p.Revision, true); err != nil || !out.Applied {
		t.Fatal(out, err)
	}
	return id
}

func TestMigrationRecoveryInverse(t *testing.T) {
	root, tx := migrationInverseFixture(t, false)
	if err := tx.commit(false); err != nil {
		t.Fatal(err)
	}
	tx.abort()
	prior := tx.changes.ID
	for i, next := range []string{"redo", "undo"} {
		id := recoverInterruptedInverse(t, root, prior, i+2)
		e, err := PreviewReverse(t.Context(), root, id)
		if err != nil || !e.Eligible || e.Action != next {
			t.Fatal(e, err)
		}
		prior = id
	}
}

func TestMigrationRecoveryRefusesDrift(t *testing.T) {
	for _, point := range []string{"renamed", "published", "sealed"} {
		t.Run(point, func(t *testing.T) {
			root, tx := migrationInverseFixture(t, false)
			tx.abort()
			crashMigration(t, root, point, "")
			rows, err := cataloghistory.Inspect(root)
			if err != nil || len(rows) != 1 {
				t.Fatal(rows, err)
			}
			s := rows[0]
			p, err := RecoverMigration(t.Context(), root, s.ID, "", false)
			if err != nil {
				t.Fatal(err)
			}
			media := filepath.Join("_Orbit", "media", "box-front.launchbox.jpg")
			files := []string{filepath.Join(root, s.Backup, media)}
			if point == "renamed" {
				files = append(files, filepath.Join(root, s.Stage, "platforms", "Console", media))
			} else {
				files = append(files, filepath.Join(tx.originalPath, media))
			}
			for _, path := range files {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				writeFoldFile(t, path, "other")
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				inspectOne(t, root, "uncertain")
				if _, err := RecoverMigration(t.Context(), root, s.ID, p.Revision, true); err == nil {
					t.Fatal("overrode drift", path)
				}
				if b, err := os.ReadFile(path); err != nil || string(b) != "other" {
					t.Fatal(path, err)
				}
				writeFoldFile(t, path, "cover")
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				inspectOne(t, root, s.State)
			}
			for _, base := range []string{filepath.Join(root, s.Backup), filepath.Join(root, s.Stage, "platforms", "Console")} {
				if _, err := os.Stat(base); os.IsNotExist(err) {
					continue
				}
				index := filepath.Join(base, "_index.sqlite")
				writeFoldFile(t, index, "foreign file")
				inspectOne(t, root, "uncertain")
				if _, err := RecoverMigration(t.Context(), root, s.ID, p.Revision, true); err == nil {
					t.Fatal("removed unrecorded temporary file", index)
				}
				if err := os.Remove(index); err != nil {
					t.Fatal(err)
				}
				inspectOne(t, root, s.State)
			}
			extra := filepath.Join(root, s.Stage, "unrelated")
			writeFoldFile(t, extra, "user bytes")
			if _, err := RecoverMigration(t.Context(), root, s.ID, p.Revision, true); err == nil {
				t.Fatal("removed foreign stage contents")
			}
			if b, err := os.ReadFile(extra); err != nil || string(b) != "user bytes" {
				t.Fatal(err)
			}
		})
	}
}

func TestMigrationRecoveryRetryRefresh(t *testing.T) {
	root, tx := migrationInverseFixture(t, false)
	tx.abort()
	crashMigration(t, root, "published", "")
	s := inspectOne(t, root, "published_unfinalized")
	ctx := t.Context()
	p, err := RecoverMigration(ctx, root, s.ID, "", false)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := catalogedit.LockRecovery(root)
	if err != nil {
		t.Fatal(err)
	}
	_, err = cataloghistory.RecoverMigration(ctx, root, s.ID, p.Revision, func(string) error { return os.ErrPermission })
	unlock()
	if err == nil {
		t.Fatal("failed refresh was ignored")
	}
	s = inspectOne(t, root, "cleanup_pending")
	if s.Stage == "" || s.Backup == "" {
		t.Fatal("removed evidence before refresh", s)
	}
	if _, err := RecoverMigration(ctx, root, s.ID, p.Revision, true); err == nil {
		t.Fatal("accepted obsolete recovery state")
	}
	p, err = RecoverMigration(ctx, root, s.ID, "", false)
	if err != nil || p.Action != "cleanup" {
		t.Fatal(p, err)
	}
	if _, err = RecoverMigration(ctx, root, s.ID, p.Revision, true); err != nil {
		t.Fatal(err)
	}
	inspectOne(t, root, "committed")
}
