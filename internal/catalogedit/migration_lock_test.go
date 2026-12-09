package catalogedit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrationWriterLease(t *testing.T) {
	root := t.TempDir()
	unlock, err := LockMigration(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, lock := range []func(string) (func(), error){Lock, LockMigration, LockRecovery} {
		if release, err := lock(root); err == nil {
			release()
			t.Fatal("stole active migration lock")
		}
	}
	unlock()
	regular, err := Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	if release, err := LockRecovery(root); err == nil {
		release()
		t.Fatal("stole regular writer lock")
	}
	regular()
	dir := filepath.Join(root, ".rommeta", "catalog-write.lock")
	if err := os.MkdirAll(filepath.Join(dir, "migration-foreign"), 0700); err != nil {
		t.Fatal(err)
	}
	if release, err := LockMigration(root); err == nil {
		release()
		t.Fatal("stole foreign migration lock")
	}
	if _, err := os.Stat(filepath.Join(dir, "migration-foreign")); err != nil {
		t.Fatal(err)
	}
}
