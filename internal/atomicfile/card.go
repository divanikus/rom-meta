package atomicfile

import (
	"fmt"
	"os"
	"path/filepath"

	"rommeta/internal/catalogschema"
)

// WriteV1CardFile protects both sides of a single-document catalog edit.
// Use WriteFile for independent files such as source policy and platform headers.
func WriteV1CardFile(path string, data []byte, mode os.FileMode) error {
	if err := catalogschema.CheckCard(filepath.Dir(path)); err != nil {
		return err
	}
	if err := catalogschema.RequireV1(data); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return WriteFile(path, data, mode)
}
