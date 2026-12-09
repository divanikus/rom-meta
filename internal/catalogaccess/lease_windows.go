package catalogaccess

import (
	"os"

	"golang.org/x/sys/windows"
)

// Deny delete sharing on platforms itself, while permitting ordinary
// writers to swap its children. The publisher requests this access right
// without deleting the directory or using FILE_FLAG_DELETE_ON_CLOSE.
// The kernel drops the lease even on process exit.
func lease(path string, write bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	access := uint32(windows.FILE_LIST_DIRECTORY)
	if write {
		access = windows.DELETE
	}
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}
