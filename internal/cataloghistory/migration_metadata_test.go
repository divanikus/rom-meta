package cataloghistory

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogtxn"
)

func TestMigrationMetadataJournal(t *testing.T) {
	s := example(t, 1, false)
	if err := os.Remove(filepath.Dir(s.backup)); err != nil {
		t.Fatal(err)
	}
	// The staged tree deliberately omits sidecars and unchanged media.
	media := filepath.Join(s.live, "Game000", "artwork.local.zip")
	if err := os.WriteFile(media, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{s.live, s.staged} {
		if err := os.WriteFile(filepath.Join(dir, "Game000", "fingerprints.yaml"), []byte("items: []\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	inspect := func(dir string) catalogtxn.Tree {
		t.Helper()
		tree, err := catalogtxn.InspectMetadata(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	before, after := inspect(s.live), inspect(s.staged)
	c := s.changes
	c.BeforeSchema, c.CatalogSchema = 1, 2
	c.Actions[0].Kind = "migrate"
	c.ExpectedRevision = before.Revision
	c.Files = before.Diff(after)
	prepare := func(b string, keep bool, staged catalogtxn.Tree) (*Record, error) {
		return Prepare(t.Context(), s.root, s.stage, b, keep, c, before, staged)
	}
	if _, err := prepare(s.backup, false, after); err == nil {
		t.Fatal("accepted a directory backup")
	}
	if _, err := prepare("", true, after); err == nil {
		t.Fatal("accepted --keep-backup")
	}
	if _, err := prepare("", false, s.after); err == nil {
		t.Fatal("accepted mixed inventory scope")
	}
	r, err := prepare("", false, after)
	if err != nil || !r.MetadataOnly() || r.m.Backup != "" || r.m.KeepBackup || !r.Prepared() {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(filepath.Dir(s.backup)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("created backup directory", err)
	}
	if ok, err := IsMigration(s.root, c.ID); err != nil || !ok {
		t.Fatal(ok, err)
	}
	stored, err := load(s.root, c.ID)
	if err != nil || !stored.MetadataOnly() || stored.Revision() != r.Revision() {
		t.Fatal(stored, err)
	}
	if err := stored.VerifyBefore(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version int
		backup  string
		keep    bool
	}{
		{3, "", false}, {4, "backups/Console.fold-backup-save", false}, {4, "", true}, {5, "", false},
	} {
		m := stored.m
		m.Version, m.Backup, m.KeepBackup = tc.version, tc.backup, tc.keep
		if err := m.validate(); err == nil {
			t.Fatalf("accepted version/scope mismatch: %+v", tc)
		}
	}
	ambiguous := stored.m
	ambiguous.Changes.Files = append([]catalogtxn.Change(nil), c.Files...)
	ambiguous.Changes.Files[0].After = ambiguous.Changes.Files[0].Before
	if err := ambiguous.validate(); err == nil {
		t.Fatal("accepted indistinguishable states")
	}
	// Exercise the post-publication guard independently from the crash protocol.
	next, err := os.ReadFile(filepath.Join(s.staged, "Game000", "game.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.live, "Game000", "game.yaml"), next, 0644); err != nil {
		t.Fatal(err)
	}
	stored.m.Phase = committed
	if err := os.WriteFile(media, []byte("new artwork"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stored.CheckResult(t.Context()); err != nil {
		t.Fatal("media entered v4 scope", err)
	}
	if err := os.WriteFile(filepath.Join(s.live, "Game000", "fingerprints.yaml"), []byte("items: [1]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := stored.CheckResult(t.Context()); err == nil {
		t.Fatal("missed drift of unchanged metadata")
	}
}

func TestMigrationObjectsWithoutHardLinks(t *testing.T) {
	root, _ := storageFixture(t)
	r, err := checkedRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	const body = "private reversible metadata"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	rel, err := objectPath(digest)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.FromSlash(rel)
	if err := walkDir(r, filepath.ToSlash(filepath.Dir(target)), true); err != nil {
		t.Fatal(err)
	}
	tmp, _, err := stageBytes(r, objects, "object-", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	unsupported := func(string, string) error { return errors.ErrUnsupported }
	if err = publishObject(r, tmp, target, unsupported); err != nil {
		t.Fatal(err)
	}
	if err = verifyObject(root, digest); err != nil {
		t.Fatal(err)
	}
	if err = r.WriteFile(target, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = publishObject(r, tmp, target, unsupported); !errors.Is(err, fs.ErrExist) {
		t.Fatal("overwrote a collision", err)
	}
	if b, err := r.ReadFile(target); err != nil || string(b) != "unrelated" {
		t.Fatal("damaged existing object", err)
	}
	if err := verifyObject(root, digest); err == nil {
		t.Fatal("trusted unknown existing bytes")
	}
	if err = r.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := copyObject(r, target, io.MultiReader(strings.NewReader("partial"), storageFailureReader{})); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("expected write error", err)
	}
	if _, err = r.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("left a partial object", err)
	}
	if err = publishObject(r, tmp, target, unsupported); err != nil {
		t.Fatal(err)
	}
	if err = verifyObject(root, digest); err != nil {
		t.Fatal(err)
	}
}
