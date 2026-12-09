package catalogfold

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
)

// Stop without running defers, at an observed filesystem boundary rather
// than after a fixed delay. No crash switch is linked into the CLI.
type stopAtMetadata struct {
	context.Context
	root, point string
}

func (c stopAtMetadata) Err() error {
	runtime := filepath.Join(c.root, ".rommeta")
	id, err := os.ReadFile(filepath.Join(runtime, "migration-pending"))
	if err != nil {
		return c.Context.Err()
	}
	b, err := os.ReadFile(filepath.Join(runtime, "history", "transactions", string(id)+".json"))
	var m struct {
		Phase, Stage string
		Changes      catalogtxn.ChangeSet
	}
	if err != nil || json.Unmarshal(b, &m) != nil || len(m.Changes.Files) == 0 || (c.point == "second" && len(m.Changes.Files) < 2) {
		return c.Context.Err()
	}
	consumed := func(i int) bool {
		_, err := os.Stat(filepath.Join(c.root, m.Stage, "platforms", m.Changes.Platform, m.Changes.Files[i].Path))
		return os.IsNotExist(err)
	}
	if c.point == "before" || c.point == "first" && consumed(0) || c.point == "second" && consumed(1) ||
		c.point == "last" && consumed(len(m.Changes.Files)-1) || c.point == "committed" && m.Phase == "committed" {
		os.Exit(79)
	}
	return c.Context.Err()
}

func TestMetadataInterruptedWriter(t *testing.T) {
	root := os.Getenv("ROMMETA_TEST_CRASH_ROOT")
	if root == "" {
		t.Skip("subprocess only")
	}
	if b, e := os.ReadFile(filepath.Join(root, "test-crash-fixture")); e != nil || string(b) != "isolated" {
		t.Fatal("missing test fixture")
	}
	ctx := stopAtMetadata{t.Context(), root, os.Getenv("ROMMETA_TEST_CRASH_POINT")}
	platform := os.Getenv("ROMMETA_TEST_CRASH_PLATFORM")
	id := os.Getenv("ROMMETA_TEST_CRASH_ID")
	var err error
	switch a := os.Getenv("ROMMETA_TEST_CRASH_ACTION"); a {
	case "migrate":
		o := MigrationOptions{AssembleDiscSets: true, DeferDiscReview: true}
		p, e := Migrate(t.Context(), root, platform, o)
		if e != nil {
			t.Fatal(e)
		}
		o.Apply, o.Revision = true, p.Revision
		_, err = Migrate(ctx, root, platform, o)
	case "undo", "redo":
		p, e := PreviewReverse(t.Context(), root, id)
		if e != nil {
			t.Fatal(e)
		}
		_, err = ApplyReverse(ctx, root, id, a, p.Revision, "cli", false)
	case "recover":
		p, e := RecoverMigration(t.Context(), root, id, "", false)
		if e != nil {
			t.Fatal(e)
		}
		_, err = RecoverMigration(ctx, root, id, p.Revision, true)
	}
	t.Fatalf("did not reach interruption point: %v", err)
}

func interruptMetadata(t *testing.T, root, action, id, point, state string) cataloghistory.MigrationRecovery {
	t.Helper()
	migrationWrite(t, filepath.Join(root, "test-crash-fixture"), "isolated")
	cmd := exec.Command(os.Args[0], "-test.run=^TestMetadataInterruptedWriter$")
	cmd.Env = append(os.Environ(), "ROMMETA_TEST_CRASH_PLATFORM=Console", "ROMMETA_TEST_CRASH_ROOT="+root, "ROMMETA_TEST_CRASH_ID="+id, "ROMMETA_TEST_CRASH_ACTION="+action, "ROMMETA_TEST_CRASH_POINT="+point)
	b, err := cmd.CombinedOutput()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 79 {
		t.Fatalf("%v %s", err, b)
	}
	if release, e := catalogaccess.Read(root); e == nil {
		release()
		t.Fatal("reader entered during interrupted publication")
	}
	if release, e := catalogedit.Lock(root); e == nil {
		release()
		t.Fatal("ordinary writer entered during interrupted publication")
	}
	marker, e := os.ReadFile(filepath.Join(root, ".rommeta", "migration-pending"))
	if e != nil {
		t.Fatal(e)
	}
	statuses, e := cataloghistory.Inspect(root)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range statuses {
		if s.ID == string(marker) && s.State == state {
			p, e := RecoverMigration(t.Context(), root, s.ID, "", false)
			if e != nil || p.Revision == "" || p.Applied {
				t.Fatal(p, e)
			}
			return p
		}
	}
	t.Fatalf("expected %s, got %+v", state, statuses)
	return cataloghistory.MigrationRecovery{}
}

func finishInterrupted(t *testing.T, root string, p cataloghistory.MigrationRecovery) {
	t.Helper()
	done, err := RecoverMigration(t.Context(), root, p.ID, p.Revision, true)
	if err != nil || !done.Applied {
		t.Fatal(done, err)
	}
	if release, e := catalogaccess.Read(root); e != nil {
		t.Fatal(e)
	} else {
		release()
	}
	if paths, err := filepath.Glob(filepath.Join(root, ".rommeta", "fold-*")); err != nil || len(paths) != 0 {
		t.Fatal(paths, err)
	}
}

func TestMetadataRestartBoundaries(t *testing.T) {
	for _, tc := range []struct{ point, state, action string }{{"before", "unapplied", "abort"}, {"last", "published_unfinalized", "finalize"}, {"committed", "cleanup_pending", "cleanup"}} {
		t.Run(tc.point, func(t *testing.T) {
			root, dir := migrationFixture(t, true)
			before := migrationDigest(t, dir)
			p := interruptMetadata(t, root, "migrate", "", tc.point, tc.state)
			if p.Action != tc.action {
				t.Fatal(p)
			}
			finishInterrupted(t, root, p)
			if (migrationDigest(t, dir) == before) != (tc.action == "abort") {
				t.Fatal("wrong endpoint")
			}
		})
	}
}

func TestMetadataRestartAllDirections(t *testing.T) {
	root, dir := migrationFixture(t, false)
	video := filepath.Join(dir, "_Orbit", "clip.mp4")
	migrationWrite(t, video, "original")
	info, e := os.Stat(video)
	if e != nil {
		t.Fatal(e)
	}
	digest := func() string {
		tree, e := catalogtxn.InspectMetadata(t.Context(), dir)
		if e != nil {
			t.Fatal(e)
		}
		return tree.ContentDigest()
	}
	before := digest()
	p := interruptMetadata(t, root, "migrate", "", "first", "partially_published")
	if p.Action != "resume" {
		t.Fatal(p)
	}
	// A second interruption must invalidate even an otherwise matching preview.
	next := interruptMetadata(t, root, "recover", p.ID, "second", "partially_published")
	if next.Revision == p.Revision {
		t.Fatal("unchanged recovery token")
	}
	if _, err := RecoverMigration(t.Context(), root, p.ID, p.Revision, true); err == nil {
		t.Fatal("accepted stale preview")
	}
	finishInterrupted(t, root, next)
	after := digest()
	if before == after {
		t.Fatal("no migration")
	}
	migrationWrite(t, video, "owner changed this after migration")
	for _, action := range []string{"undo", "redo"} {
		p = interruptMetadata(t, root, action, p.ID, "first", "partially_published")
		finishInterrupted(t, root, p)
		if got := digest(); action == "undo" && got != before || action == "redo" && got != after {
			t.Fatal("wrong document digest", action)
		}
		st, err := os.Stat(video)
		if err != nil || !os.SameFile(info, st) {
			t.Fatal("media replaced", err)
		}
		if b, err := os.ReadFile(video); err != nil || string(b) != "owner changed this after migration" {
			t.Fatal("media overwritten", err)
		}
	}
}

func TestMetadataRecoveryRejectsForeignChanges(t *testing.T) {
	root, dir := migrationFixture(t, true)
	p := interruptMetadata(t, root, "migrate", "", "first", "partially_published")
	stages, e := filepath.Glob(filepath.Join(root, ".rommeta", "fold-*"))
	if e != nil || len(stages) != 1 {
		t.Fatal(stages, e)
	}
	for _, path := range []string{filepath.Join(dir, "_Orbit", "metadata.zip"), filepath.Join(dir, "_platform.yaml"), filepath.Join(stages[0], "platforms", "Console", "_platform.yaml"), filepath.Join(stages[0], "foreign.txt")} {
		orig, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		migrationWrite(t, path, "owner change")
		if _, e := RecoverMigration(t.Context(), root, p.ID, p.Revision, true); e == nil {
			t.Fatal("accepted foreign bytes", path)
		}
		if b, e := os.ReadFile(path); e != nil || string(b) != "owner change" {
			t.Fatal("lost foreign bytes", e)
		}
		if err == nil {
			migrationWrite(t, path, string(orig))
		} else if e := os.Remove(path); e != nil {
			t.Fatal(e)
		}
	}
	fresh, e := RecoverMigration(t.Context(), root, p.ID, "", false)
	if e != nil {
		t.Fatal(e)
	}
	finishInterrupted(t, root, fresh)
}
