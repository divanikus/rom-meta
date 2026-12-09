package cataloghistory

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"rommeta/internal/catalogtxn"
)

type sample struct {
	root, live, stage, staged, backup string
	before, after                     catalogtxn.Tree
	changes                           catalogtxn.ChangeSet
}

func example(t *testing.T, groups int, merge bool) sample {
	t.Helper()
	root := t.TempDir()
	stage := filepath.Join(root, ".rommeta", "fold-sample")
	live := filepath.Join(root, "platforms", "Console")
	staged := filepath.Join(stage, "platforms", "Console")
	backup := filepath.Join(root, "backups", "Console.fold-backup-sample")
	if err := os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
		t.Fatal(err)
	}
	put := func(base, rel, data string) {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	c := catalogtxn.ChangeSet{ID: catalogtxn.NewID(), ParentID: catalogtxn.NewID(), Origin: "cli", Platform: "Console"}
	for i := 0; i < groups; i++ {
		keep, other := fmt.Sprintf("Game%03d", i), fmt.Sprintf("Alt%03d", i)
		put(live, keep+"/game.yaml", "title: "+keep+"\n")
		put(staged, keep+"/game.yaml", "title: Revised "+keep+"\n")
		a := catalogtxn.Action{Kind: "separate", Inputs: []string{keep}, Targets: []string{keep}}
		if merge {
			a.Kind = "merge"
			a.Inputs = append(a.Inputs, other)
			a.Transfers = []catalogtxn.Transfer{{Kind: "move", From: other + "/media/cover.jpg", To: keep + "/media/cover.jpg"}}
			put(live, other+"/game.yaml", "title: "+other+"\n")
			put(live, other+"/fingerprints.yaml", "items: []\n")
			put(live, other+"/media/cover.jpg", strings.Repeat("a", 4096))
			put(staged, keep+"/media/cover.jpg", strings.Repeat("a", 4096))
		}
		c.Actions = append(c.Actions, a)
	}
	before, err := catalogtxn.Inspect(t.Context(), live)
	if err != nil {
		t.Fatal(err)
	}
	after, err := catalogtxn.Inspect(t.Context(), staged)
	if err != nil {
		t.Fatal(err)
	}
	c.ExpectedRevision = before.Revision
	c.Files = before.Diff(after)
	return sample{root, live, stage, staged, backup, before, after, c}
}

func (s sample) prepare(t *testing.T) *Record {
	t.Helper()
	rec, err := Prepare(t.Context(), s.root, s.stage, s.backup, false, s.changes, s.before, s.after)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestHistoryStorageCost(t *testing.T) {
	for _, tc := range []struct {
		name   string
		groups int
		merge  bool
	}{{"edit", 1, false}, {"merge", 1, true}, {"batch", 100, true}} {
		t.Run(tc.name, func(t *testing.T) {
			s := example(t, tc.groups, tc.merge)
			r := s.prepare(t)
			if err := r.VerifyBefore(); err != nil {
				t.Fatal(err)
			}
			raw, err := readRecord(s.root, r.m.Changes.ID)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte(s.root)) {
				t.Fatal("absolute path persisted")
			}
			var unique = map[string]int64{}
			var logical, stored int64
			for _, f := range r.m.Changes.Files {
				if f.Before != nil && f.Before.Mode.IsRegular() {
					unique[f.Before.SHA256] = f.Before.Size
					logical += f.Before.Size
				}
			}
			for _, n := range unique {
				stored += n
			}
			if stored != r.m.StoredBytes || tc.groups > 1 && stored >= logical {
				t.Fatal(logical, stored, r.m.StoredBytes)
			}
			t.Logf("changed paths=%d logical=%d new object bytes=%d unique objects=%d manifest=%d", len(s.changes.Files), logical, stored, len(unique), len(raw))
			if err := r.Abort(); err != nil {
				t.Fatal(err)
			}
			s.changes.ID = catalogtxn.NewID()
			if second := s.prepare(t); second.m.StoredBytes != 0 {
				t.Fatal("duplicate recovery objects")
			}
		})
	}
}

func TestHistoryDetectsUnexpectedDirectoryChildren(t *testing.T) {
	s := example(t, 1, true)
	r := s.prepare(t)
	if err := os.Rename(s.live, s.backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(s.staged, s.live); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.live, "Game000", "media", "manual.jpg"), []byte("extra"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(); err == nil {
		t.Fatal("unexpected child accepted")
	}
	if status := r.status(); status.State != "uncertain" {
		t.Fatal(status)
	}
}

func TestHistoryDamagedManifestBlocksWrites(t *testing.T) {
	s := example(t, 1, true)
	r := s.prepare(t)
	raw, err := readRecord(s.root, r.m.Changes.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("prepared"), []byte("committed"), 1)
	if err = writeRecord(s.root, r.m.Changes.ID, raw); err != nil {
		t.Fatal(err)
	}
	rows, err := Inspect(s.root)
	if err != nil || len(rows) != 1 || rows[0].State != "uncertain" {
		t.Fatal(rows, err)
	}
	if err := Reconcile(t.Context(), s.root, ""); err == nil {
		t.Fatal("trusted tampered history")
	}
}

func TestHistoryUnsafeManifestNames(t *testing.T) {
	s := example(t, 1, false)
	m := s.prepare(t).m
	for _, bad := range []string{"../escape", "/absolute", "Game/../file", "Game/secret.key", "Game/token=example", "Game\\file"} {
		m.Changes.Files[0].Path = bad
		if m.validate() == nil {
			t.Fatalf("accepted unsafe path %q", bad)
		}
	}
}

type fullVolume struct{}

func (fullVolume) Read([]byte) (int, error) { return 0, syscall.ENOSPC }

func TestHistoryNoSpaceAndReadOnly(t *testing.T) {
	s := example(t, 1, false)
	if err := ensureStore(s.root); err != nil {
		t.Fatal(err)
	}
	r, err := checkedRoot(s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, _, err := stageBytes(r, objects, "object-", io.MultiReader(strings.NewReader("partial"), fullVolume{})); !errors.Is(err, syscall.ENOSPC) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(filepath.Join(s.root, objects)); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	dir := filepath.Join(s.root, transactions)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if _, err := Prepare(t.Context(), s.root, s.stage, s.backup, false, s.changes, s.before, s.after); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("read-only journal: %v", err)
	}
	if rows, err := Inspect(s.root); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestHistoryRequiresSwapEvidence(t *testing.T) {
	s := example(t, 1, false)
	r := s.prepare(t)
	game := filepath.Join(s.live, "Game000", "game.yaml")
	if err := os.WriteFile(game, []byte("title: Revised Game000\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := r.matches(s.live, true); err != nil {
		t.Fatal(err)
	}
	if r.status().State != "uncertain" || Reconcile(t.Context(), s.root, "Console") == nil {
		t.Fatal("manual edit mistaken for activation")
	}
	if err := writeRecord(s.root, s.changes.ID, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := r.Abort(); err == nil {
		t.Fatal("replaced corrupt prepared evidence")
	}
}

func TestHistoryCommittedObjectGuard(t *testing.T) {
	s := example(t, 1, false)
	r := s.prepare(t)
	if err := os.Rename(s.live, s.backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(s.staged, s.live); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(); err != nil {
		t.Fatal(err)
	}
	path, err := objectPath(s.changes.Files[0].Before.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.root, path)); err != nil {
		t.Fatal(err)
	}
	if err := Reconcile(t.Context(), s.root, "Other"); err != nil {
		t.Fatal(err)
	}
	if err := Reconcile(t.Context(), s.root, "Console"); err == nil {
		t.Fatal("damaged recovery data allowed a conflicting write")
	}
}
