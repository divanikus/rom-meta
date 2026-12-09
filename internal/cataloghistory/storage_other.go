//go:build !windows

package cataloghistory

import (
	"context"
	"fmt"
	"os"
	"syscall"
)

func reparse(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func privateMode(info os.FileInfo) bool { return info.Mode().Perm()&0077 == 0 }

func checkPrivateFile(f *os.File, info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 || !privateMode(info) {
		return fmt.Errorf("history file must be private and unlinked from other names: %s", f.Name())
	}
	return nil
}

// Flush copied data and directory entries before publishing the prepared
// record. Closing a copied archive alone need not make its bytes durable.
func syncStage(ctx context.Context, dir string) error {
	return (*metadataFlush)(nil).walkStage(ctx, dir)
}
