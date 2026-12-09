// Package catalogaccess keeps cooperating readers out of a multi-file
// migration. The existing platforms directory gives the first reader and
// first writer the same lock target without creating a runtime directory.
package catalogaccess

import (
	"fmt"
	"os"
	"path/filepath"
)

// Read returns a scoped, non-blocking lease. A crash releases the kernel
// lease but leaves the journal's pending marker until recovery finishes.
func Read(root string) (func(), error) {
	release, err := acquire(root, false)
	if err != nil {
		return nil, err
	}
	if err = Check(root); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// Check is for callers that already serialize with migration writers.
func Check(root string) error {
	_, err := os.Lstat(filepath.Join(root, ".rommeta", "migration-pending"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot check migration status: %w", err)
	}
	return fmt.Errorf("catalog migration pending; inspect catalog history and use catalog migrate --recover")
}

// Exclusive supplements the writer lock during publication and recovery.
// Recovery itself must be able to acquire the lease with the marker present.
func Exclusive(root string) (func(), error) {
	return acquire(root, true)
}

func acquire(root string, write bool) (func(), error) {
	path := filepath.Join(root, "platforms")
	f, err := lease(path, write)
	if err != nil {
		// Commands that initialize or diagnose a missing catalog can still run.
		if !write && os.IsNotExist(err) {
			return func() {}, nil
		}
		return nil, fmt.Errorf("catalog busy or migration access guard unavailable: %w", err)
	}
	st, err := f.Stat()
	if err != nil || !st.IsDir() {
		f.Close()
		return nil, fmt.Errorf("invalid catalog platforms directory")
	}
	return func() { _ = f.Close() }, nil
}
