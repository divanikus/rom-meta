package cataloghistory

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// OpenZFS ZFS_SUPER_MAGIC. Restrict group commit to a native Linux ZFS
// mount. A network client can have entirely different durability semantics.
const zfsMagic = 0x2fc12fc1

func mountID(f *os.File) (uint64, error) {
	var st unix.Statx_t
	err := unix.Statx(int(f.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st)
	if err != nil {
		return 0, err
	}
	if st.Mask&unix.STATX_MNT_ID == 0 || st.Mnt_id == 0 {
		return 0, unix.EOPNOTSUPP
	}
	return st.Mnt_id, nil
}

func metadataBarrier(root string, dirs ...string) (*metadataFlush, error) {
	f, err := os.OpenFile(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	var st unix.Statfs_t
	if err = unix.Fstatfs(int(f.Fd()), &st); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	if st.Type != zfsMagic {
		return nil, f.Close()
	}
	// STATX_MNT_ID and syncfs writeback error reporting both require Linux
	// 5.8 or later. Fall back before deferring any flush on older kernels.
	id, err := mountID(f)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EOPNOTSUPP) {
		return nil, f.Close()
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	b := &metadataFlush{file: f, syncfs: unix.Syncfs, check: func(other *os.File) error {
		got, err := mountID(other)
		if err != nil {
			return err
		}
		if got != id {
			return fmt.Errorf("metadata spans mounts at %q", other.Name())
		}
		return nil
	}}
	for _, dir := range dirs {
		if err = b.directory(dir); err != nil {
			return nil, errors.Join(err, b.Close())
		}
	}
	return b, nil
}
