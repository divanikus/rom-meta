package cataloghistory

import (
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMetadataBarrierLinux(t *testing.T) {
	root := t.TempDir()
	var st unix.Statfs_t
	if err := unix.Statfs(root, &st); err != nil {
		t.Fatal(err)
	}
	b, err := metadataBarrier(root, root)
	if err != nil {
		t.Fatal(err)
	}
	if b == nil {
		if st.Type == zfsMagic {
			f, err := os.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := mountID(f); err == nil {
				t.Fatal("missed supported ZFS mount")
			}
		}
		return
	}
	defer b.Close()
	if st.Type != zfsMagic {
		t.Fatal("selected unverified filesystem")
	}
	if err := b.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat("/proc/self"); e == nil && b.directory("/proc/self") == nil {
		t.Fatal("accepted a different mount")
	}
}
