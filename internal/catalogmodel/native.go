package catalogmodel

import (
	"fmt"
	"os"
	"path/filepath"

	"rommeta/internal/catalogschema"
)

// ReadNativePlatform checks all cards, including companions that a writer
// did not edit. A missing header is valid on a portable copy.
func ReadNativePlatform(dir string) ([]*Card, error) {
	for _, name := range []string{"_platform.yaml", "_catalog.yaml"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid platform header %s", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		version, err := catalogschema.HeaderVersion(data)
		if err != nil {
			return nil, err
		}
		if version != 2 {
			return nil, fmt.Errorf("schema 2 import cannot upgrade v1 header %s", name)
		}
	}
	cards, err := ReadPlatform(dir)
	if err != nil {
		return nil, err
	}
	for _, c := range cards {
		if c.Version != 2 {
			return nil, fmt.Errorf("schema 2 import cannot migrate v%d card %q", c.Version, c.Folder)
		}
	}
	return cards, nil
}
