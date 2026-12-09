//go:build windows || linux || darwin || freebsd || netbsd || openbsd || dragonfly

package catalogaccess

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLeaseAndInterruptedMigration(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "platforms"), 0755); err != nil {
		t.Fatal(err)
	}
	mustAcquire := func(lock func(string) (func(), error)) func() {
		t.Helper()
		release, err := lock(root)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		return release
	}
	mustBlock := func(lock func(string) (func(), error)) {
		t.Helper()
		if release, err := lock(root); err == nil {
			release()
			t.Fatal("unexpected access")
		}
	}
	one, two := mustAcquire(Read), mustAcquire(Read)
	// Ordinary writers also hold read leases. A lease must not prevent
	// their existing platform directory swaps on Windows.
	stage := filepath.Join(root, "platforms", ".stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stage, filepath.Join(root, "platforms", "Console")); err != nil {
		t.Fatal(err)
	}
	mustBlock(Exclusive)
	one()
	mustBlock(Exclusive)
	two()
	if _, err := os.Stat(filepath.Join(root, ".rommeta")); !os.IsNotExist(err) {
		t.Fatal("reader changed catalog")
	}
	end := mustAcquire(Exclusive)
	mustBlock(Read)
	// Journal path checks use the root-relative API under the exclusive lease.
	data, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	f, err := data.Open("platforms")
	if err != nil {
		t.Fatal("writer cannot inspect directory:", err)
	}
	f.Close()
	runtime := filepath.Join(root, ".rommeta")
	if err := os.Mkdir(runtime, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(runtime, "migration-pending")
	if err := os.WriteFile(marker, []byte("private-transaction"), 0600); err != nil {
		t.Fatal(err)
	}
	end()
	mustBlock(Read)
	end = mustAcquire(Exclusive)
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	mustBlock(Read)
	end()
	mustAcquire(Read)()
}
