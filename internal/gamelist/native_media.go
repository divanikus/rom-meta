package gamelist

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogmodel"
)

type nativeMediaFile struct {
	digest  string
	regular bool
}

func nativeMediaFolder(g *catalogmodel.Game, t target) string {
	owners := g.MediaOwners(t.edition, "")
	known := map[string]bool{}
	for ed, e := range g.Editions {
		known[ed] = true
		for release, r := range e.Releases {
			known[release] = true
			for _, key := range r.LegacyKeys {
				known[key] = true
			}
		}
	}
	for disc, d := range g.Discs {
		known[disc] = true
		for _, key := range d.LegacyKeys {
			known[key] = true
		}
	}
	for variant, v := range g.Variants {
		known[variant] = true
		for _, key := range v.LegacyKeys {
			known[key] = true
		}
	}
	for _, name := range append([]string{t.release}, g.Editions[t.edition].Releases[t.release].LegacyKeys...) {
		if owners[name] != t.release {
			continue
		}
		collision := false
		for other := range known {
			if other != name && strings.EqualFold(name, other) {
				collision = true
				break
			}
		}
		if !collision {
			return path.Join("media", name)
		}
	}
	return ""
}

// Allocate within an eligible release directory and retain all prior files.
// The observation alone determines whether earlier candidates remain active.
func (c *card) planNativeMedia(root string, t target, source, kind, ext string, a asset) (string, error) {
	folder := nativeMediaFolder(&c.native.Game, t)
	if folder == "" {
		return "", nil
	}
	directory := filepath.Join(t.game, filepath.FromSlash(folder))
	if err := checkParents(root, directory); err != nil {
		return "", err
	}
	if c.mediaFolders == nil {
		c.mediaFolders = map[string]map[string]*nativeMediaFile{}
	}
	files := c.mediaFolders[folder]
	if files == nil {
		// Check the physical spelling even on a case-insensitive filesystem.
		siblings, err := catalogfs.ReadDir(filepath.Dir(directory))
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		for _, sibling := range siblings {
			if sibling.Name() != path.Base(folder) && strings.EqualFold(sibling.Name(), path.Base(folder)) {
				return "", nil
			}
		}
		entries, err := catalogfs.ReadDir(directory)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		files = map[string]*nativeMediaFile{}
		for _, entry := range entries {
			files[entry.Name()] = &nativeMediaFile{regular: entry.Type().IsRegular()}
		}
		c.mediaFolders[folder] = files
	}
	role := importedMediaName.FindStringSubmatch(kind)[1]
	suffix := "." + source
	occupied := map[string]bool{}
	ordinals := map[int]bool{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f := files[name]
		occupied[strings.ToLower(name)] = true
		fileExt := path.Ext(name)
		stem := strings.TrimSuffix(name, fileExt)
		if !strings.HasSuffix(stem, suffix) {
			continue
		}
		parts := importedMediaName.FindStringSubmatch(strings.TrimSuffix(stem, suffix))
		if parts == nil || parts[1] != role {
			continue
		}
		n := 1
		if parts[2] != "" {
			n, _ = strconv.Atoi(parts[2])
		}
		ordinals[n] = true
		if !f.regular || !strings.EqualFold(fileExt, ext) {
			continue
		}
		rel := path.Join(folder, name)
		if f.digest == "" {
			hash, _, err := catalogDigest(filepath.Join(t.game, filepath.FromSlash(rel)))
			if err != nil {
				return "", err
			}
			f.digest = hash
		}
		if f.digest == a.digest {
			return rel, nil
		}
	}
	name := role + suffix + ext
	if len(ordinals) > 0 || occupied[name] {
		for n := 1; ; n++ {
			name = fmt.Sprintf("%s-%02d%s%s", role, n, suffix, ext)
			if !ordinals[n] && !occupied[name] {
				break
			}
		}
	}
	dest := path.Join(folder, name)
	files[name] = &nativeMediaFile{digest: a.digest, regular: true}
	c.media[dest] = a
	return dest, nil
}
