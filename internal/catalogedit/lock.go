package catalogedit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"rommeta/internal/cataloghistory"
)

var ownedLocks sync.Map

// Lock coordinates CLI and web writers. A leftover lock is reported, never stolen.
func Lock(root string) (func(), error) {
	dir := filepath.Join(root, ".rommeta")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("catalog runtime directory cannot be a symlink")
	}
	path := filepath.Join(dir, "catalog-write.lock")
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, fmt.Errorf("catalog writer is busy; wait for the other operation (lock: %s): %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	ownedLocks.Store(abs, true)
	unlock := func() { ownedLocks.Delete(abs); _ = os.Remove(path) }
	// This lock grants a catalog-wide write scope. Resolve only proven
	// interrupted journal phases. Never replay a filesystem operation.
	if err := cataloghistory.Reconcile(context.Background(), root, ""); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}
