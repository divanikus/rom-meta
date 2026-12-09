package catalogschema

import (
	"fmt"
	"os"
	"path/filepath"

	"rommeta/internal/catalogfs"
)

// CheckCard guards a single v1 publication target, including its companion
// register. New cards and deleted transaction inputs can have no documents.
// If an archive exists, always verify its marker and read the physical ZIP.
// Copying unrelated cards as opaque files needs no compatibility check.
func CheckCard(dir string) error {
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("unsafe catalog card %s", dir)
	}
	packed, err := catalogfs.PlatformLayout(filepath.Dir(dir))
	if err != nil {
		return err
	}
	_, err = os.Lstat(filepath.Join(dir, "metadata.zip"))
	if err == nil {
		game, fp, err := catalogfs.ReadCardDocuments(dir, packed)
		if err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
		if err = RequireV1(game); err != nil {
			return fmt.Errorf("%s/game.yaml: %w", dir, err)
		}
		if err = RequireV1(fp); err != nil {
			return fmt.Errorf("%s/fingerprints.yaml: %w", dir, err)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	for _, name := range []string{"game.yaml", "fingerprints.yaml"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if packed || !info.Mode().IsRegular() || info.Size() > catalogfs.MaxMemberSize {
			return fmt.Errorf("unexpected loose or unsafe %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err = RequireV1(data); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}
