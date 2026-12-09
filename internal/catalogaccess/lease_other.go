//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package catalogaccess

import "os"

// Migration writer leases are unavailable on these systems. Keep ordinary
// reads possible and still reject any persisted pending marker.
func lease(path string, write bool) (*os.File, error) {
	if write {
		return nil, os.ErrInvalid
	}
	return os.Open(path)
}
