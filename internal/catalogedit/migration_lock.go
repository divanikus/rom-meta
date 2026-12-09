package catalogedit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"rommeta/internal/cataloghistory"
)

// LockMigration keeps the ordinary mkdir barrier for all other clients.
// Only a matching migration lease can be reacquired after process death.
func LockMigration(root string) (func(), error) {
	unlock, err := LockRecovery(root)
	if err != nil {
		return nil, err
	}
	if err := cataloghistory.Reconcile(context.Background(), root, ""); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

// LockRecovery does not reconcile the very transaction being recovered.
// The caller must verify the journal under this lock before changing files.
func LockRecovery(root string) (func(), error) { return lockRecovery(root, false) }

// ProtectPublication marks an ordinary writer only for the recoverable
// rename sequence. The outer caller retains its lock through index updates.
func ProtectPublication(root string) (func(), error) { return lockRecovery(root, true) }
func lockRecovery(root string, publication bool) (func(), error) {
	dir := filepath.Join(root, ".rommeta")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("unsafe catalog runtime directory")
	}
	lock := filepath.Join(dir, "catalog-write.lock")
	guard := filepath.Join(dir, "migration-guard")
	host, err := os.Hostname()
	if err != nil || host == "" {
		return nil, fmt.Errorf("cannot identify migration writer")
	}
	// The permanent nonce ties a marker to one guard. Recreating a lost guard
	// cannot authorize taking over an existing directory. Never unlink the
	// guard on unlock: another process might already hold its open file.
	f, err := os.OpenFile(guard, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = f.WriteString(rand.Text())
		if err == nil {
			err = f.Sync()
		}
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return nil, err
		}
	} else if !os.IsExist(err) {
		return nil, err
	}
	st, err := os.Lstat(guard)
	if err != nil || !st.Mode().IsRegular() || st.Size() != 26 {
		return nil, fmt.Errorf("invalid migration guard")
	}
	lease, err := openLease(guard)
	if err != nil {
		return nil, fmt.Errorf("catalog writer is busy or exclusive migration lock unavailable: %w", err)
	}
	acquired := false
	defer func() {
		if !acquired {
			lease.Close()
		}
	}()
	stat, err := lease.Stat()
	if err != nil || !os.SameFile(st, stat) {
		return nil, fmt.Errorf("migration guard changed")
	}
	var token [26]byte
	if _, err := io.ReadFull(lease, token[:]); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("migration-%x", sha256.Sum256([]byte(runtime.GOOS+"\x00"+host+"\x00"+string(token[:]))))
	marker := filepath.Join(lock, name)
	borrowed := false
	if err := os.Mkdir(lock, 0700); err == nil {
		if err := os.Mkdir(marker, 0700); err != nil {
			_ = os.Remove(lock)
			return nil, err
		}
	} else {
		// Reject legacy empty locks, another host, links, or any extra entry.
		busy := fmt.Errorf("catalog writer is busy or lock owner cannot be verified: %s", lock)
		info, e := os.Lstat(lock)
		if !os.IsExist(err) || e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, busy
		}
		files, e := os.ReadDir(lock)
		abs, err := filepath.Abs(lock)
		if err != nil {
			return nil, err
		}
		_, ours := ownedLocks.Load(abs)
		if e == nil && len(files) == 0 && publication && ours {
			if err := os.Mkdir(marker, 0700); err != nil {
				return nil, busy
			}
			borrowed = true
		} else if publication || e != nil || len(files) != 1 || files[0].Name() != name || !files[0].IsDir() {
			return nil, busy
		}
		children, e := os.ReadDir(marker)
		if e != nil || len(children) != 0 {
			return nil, busy
		}
	}
	acquired = true
	return sync.OnceFunc(func() {
		if os.Remove(marker) == nil && !borrowed {
			_ = os.Remove(lock)
		}
		_ = lease.Close()
	}), nil
}
