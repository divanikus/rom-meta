package cataloghistory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// A non-nil barrier owns a descriptor for the whole phase. Each deferred
// file or directory flush must first prove it belongs to that same mount.
// A sync failure must stop the phase before the next journal transition.
type metadataFlush struct {
	file   *os.File
	check  func(*os.File) error
	syncfs func(int) error
}

func (b *metadataFlush) Sync() error {
	err := b.syncfs(int(b.file.Fd()))
	runtime.KeepAlive(b)
	return err
}
func (b *metadataFlush) Close() error { return b.file.Close() }

func (b *metadataFlush) flush(f *os.File) error {
	if b == nil {
		return f.Sync()
	}
	return b.check(f)
}

func (b *metadataFlush) directory(dir string) error {
	if b == nil {
		return syncDir(dir)
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err == nil && !st.IsDir() {
		err = fmt.Errorf("expected directory %q", dir)
	}
	if err == nil {
		err = b.check(f)
	}
	return errors.Join(err, f.Close())
}

func (b *metadataFlush) walkStage(ctx context.Context, dir string) error {
	root, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("unexpected staged entry %q", name)
		}
		f, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		err = b.flush(f)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return err
	})
	if err != nil {
		return err
	}
	for i := 0; i < 4; i++ {
		dir = filepath.Dir(dir)
		if err := b.directory(dir); err != nil {
			return err
		}
	}
	return nil
}
