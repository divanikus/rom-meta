//go:build !windows && !linux

package catalogfold

// No portable free-space query. Copy, history and sync failures still
// prevent activation on systems without a preflight.
func migrationFreeBytes(string) (uint64, error) { return ^uint64(0), nil }
