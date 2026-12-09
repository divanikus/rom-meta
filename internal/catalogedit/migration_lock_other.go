//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package catalogedit

import "os"

func openLease(path string) (*os.File, error) { return nil, os.ErrInvalid }
