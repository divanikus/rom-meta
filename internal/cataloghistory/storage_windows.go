package cataloghistory

import (
	"context"
	"fmt"
	"os"
	"syscall"
)

func reparse(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// Windows does not expose portable directory fsync. File bytes are flushed
// before the same-volume rename. SMB durability depends on the host and server.
func syncDir(dir string) error {
	r, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	return r.Close()
}

// Windows access is controlled by inherited ACLs. Reject extra links even
// when both names currently contain the expected bytes.
func privateMode(os.FileInfo) bool { return true }

func checkPrivateFile(f *os.File, _ os.FileInfo) error {
	var data syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &data); err != nil {
		return err
	}
	if data.NumberOfLinks != 1 {
		return fmt.Errorf("history file has extra links: %s", f.Name())
	}
	return nil
}

// Windows cannot provide a portable durable directory-tree barrier. A
// verified process restart is supported, not recovery from storage power loss.
func syncStage(ctx context.Context, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return syncDir(dir)
}
