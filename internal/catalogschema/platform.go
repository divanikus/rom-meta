package catalogschema

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogyaml"
)

// PlatformVersion only describes a native writer boundary. Portable cards
// remain independently readable without either platform header.
func PlatformVersion(dir string) (int, error) {
	p := filepath.Join(dir, "_platform.yaml")
	info, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, os.ErrInvalid
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, err
	}
	return HeaderVersion(b)
}

// DetectPlatformVersion selects a writer for an existing platform or a
// portable copy. A headerless card still declares its own schema. This is
// routing only: writers must verify the entire graph or guard each v1 write.
func DetectPlatformVersion(dir string) (int, error) {
	return detectPlatformVersion(dir, 1)
}

// ImportVersion keeps existing platforms on their own schema. Missing or
// empty platforms start at v2 unless the caller explicitly requests v1.
func ImportVersion(dir string, requested int) (int, error) {
	if requested != 0 && requested != 1 && requested != 2 {
		return 0, fmt.Errorf("unsupported import schema %d", requested)
	}
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return 0, fmt.Errorf("invalid platform directory %s", dir)
	} else if err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	version, err := detectPlatformVersion(dir, 0)
	if err != nil {
		return 0, err
	}
	if version == 0 {
		if requested != 0 {
			return requested, nil
		}
		return 2, nil
	}
	if requested != 0 && requested != version {
		return 0, fmt.Errorf("platform schema_version %d conflicts with requested schema %d; import cannot change catalog versions", version, requested)
	}
	return version, nil
}

func detectPlatformVersion(dir string, empty int) (int, error) {
	version := 0
	for _, name := range []string{"_platform.yaml", "_catalog.yaml"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if !info.Mode().IsRegular() {
			return 0, fmt.Errorf("invalid catalog header %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		v, err := HeaderVersion(data)
		if err != nil && name == "_catalog.yaml" {
			// Older v1 catalogs used zero for the generated catalog summary.
			if doc, parseErr := catalogyaml.Parse(data); parseErr == nil {
				if n := catalogyaml.Value(doc.Root(), "schema_version"); n != nil && n.Tag == "!!int" && n.Value == "0" {
					v, err = 1, nil
				}
			}
		}
		if err != nil {
			return 0, fmt.Errorf("%s: %w", path, err)
		}
		if version != 0 && version != v {
			return 0, fmt.Errorf("%s: conflicting platform schema_version", path)
		}
		version = v
	}
	if version != 0 {
		return version, nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return empty, nil
	}
	if err != nil {
		return 0, err
	}
	packed, err := catalogfs.PlatformLayout(dir)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		physical := "game.yaml"
		if packed {
			physical = "metadata.zip"
		}
		if _, err := os.Lstat(filepath.Join(path, physical)); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return 0, err
		}
		data, _, err := catalogfs.ReadCardDocuments(path, packed)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		return Version(data)
	}
	return empty, nil
}
