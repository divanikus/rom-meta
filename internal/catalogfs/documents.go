package catalogfs

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// IsCardDir keeps ordinary directories visible even when their documents
// are missing, so validation can report them. A leading underscore is also
// legal on a card, but legacy service directories use that prefix too.
// Check only these exceptional names and leave malformed or inaccessible
// documents to the normal readers. The caller decides whether to include BIOS.
func IsCardDir(platform string, entry os.DirEntry) bool {
	if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
		return false
	}
	if !strings.HasPrefix(entry.Name(), "_") {
		return true
	}
	for _, file := range []string{"game.yaml", "metadata.zip", "fingerprints.yaml"} {
		if _, err := os.Lstat(filepath.Join(platform, entry.Name(), file)); !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// ReadCardDocuments reads only the two portable documents. Unlike seekable
// media handles this never spills a large deflated member to a temporary file.
// Reject ambiguous physical layouts before treating fingerprints as optional.
func ReadCardDocuments(dir string, packed bool) (game, fingerprints []byte, err error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("expected card directory")
	}
	archive := filepath.Join(dir, "metadata.zip")
	zipInfo, err := os.Lstat(archive)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, err
	}
	if zipInfo != nil && (!packed || !zipInfo.Mode().IsRegular()) {
		return nil, nil, fmt.Errorf("unexpected metadata.zip, check platform storage marker")
	}
	if packed {
		if zipInfo == nil {
			return nil, nil, fmt.Errorf("missing metadata.zip")
		}
		if _, err = inventory(dir, "metadata.zip"); err != nil {
			return nil, nil, err
		}
	}
	for _, name := range []string{"game.yaml", "fingerprints.yaml"} {
		file := filepath.Join(dir, name)
		info, err := os.Lstat(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if packed || !info.Mode().IsRegular() || info.Size() > MaxMemberSize {
			return nil, nil, fmt.Errorf("unexpected loose or unsafe %s", name)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		if name == "game.yaml" {
			game = data
		} else {
			fingerprints = data
		}
	}
	if packed {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return nil, nil, err
		}
		defer z.Close()
		for _, member := range z.File {
			name := zipName(member)
			if name != "game.yaml" && name != "fingerprints.yaml" {
				continue
			}
			if member.UncompressedSize64 > uint64(MaxMemberSize) {
				return nil, nil, fmt.Errorf("oversized %s", name)
			}
			r, err := member.Open()
			if err != nil {
				return nil, nil, err
			}
			data, readErr := io.ReadAll(io.LimitReader(r, MaxMemberSize+1))
			if err = r.Close(); readErr != nil {
				return nil, nil, readErr
			}
			if err != nil {
				return nil, nil, err
			}
			if uint64(len(data)) != member.UncompressedSize64 {
				return nil, nil, fmt.Errorf("size mismatch for %s", name)
			}
			if name == "game.yaml" {
				game = data
			} else {
				fingerprints = data
			}
		}
	}
	if game == nil {
		return nil, nil, fmt.Errorf("missing game.yaml")
	}
	return game, fingerprints, nil
}
