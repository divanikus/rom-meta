package enrichment

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
)

// Reports survive the isolated view. Keep their paths relative to the
// portable catalog, including edition-wide media and duplicate references.
func mediaReport(views []editionView) func(map[string]string) error {
	byFolder := map[string]editionView{}
	for _, v := range views {
		byFolder[filepath.Base(v.path)] = v
	}
	return func(row map[string]string) error {
		for _, field := range []string{"target", "duplicate_of"} {
			if field == "duplicate_of" && row[field] == "" {
				continue
			}
			parts := strings.Split(row[field], "/")
			if (len(parts) != 5 && len(parts) != 6) || parts[0] != "platforms" || parts[3] != "media" {
				return fmt.Errorf("invalid provider media path %q", row[field])
			}
			v, ok := byFolder[parts[2]]
			if !ok || filepath.Base(filepath.Dir(v.owner)) != parts[1] {
				return fmt.Errorf("unknown provider media folder %q", parts[2])
			}
			key := ""
			if len(parts) == 6 {
				key = parts[4]
			}
			owner, ok := v.owners[key]
			file := parts[len(parts)-1]
			if !ok || !catalogedit.Component(file) || strings.ContainsAny(v.card.Folder+parts[1]+owner+file, "\r\n") {
				return fmt.Errorf("unsafe or ambiguous provider media target %q", row[field])
			}
			row[field] = strings.Join([]string{"platforms", parts[1], v.card.Folder, "media", owner, file}, "/")
			if field == "target" {
				row["game"] = v.card.Folder
				row["edition"] = v.key
			}
		}
		return nil
	}
}

// A provider may produce a shared file or a release-local file. A shared
// file belongs to this edition only. Fail closed if its directory is also
// owned by a release, a disc, a variant or a historical name.
func (v editionView) mediaOwners() (map[string]string, error) {
	dirs := v.card.Game.MediaOwners(v.key, "")
	owners := map[string]string{}
	for dir, key := range dirs {
		// Only canonical names are write destinations.
		if key != "" && key != dir {
			continue
		}
		for other := range dirs {
			if dir != other && strings.EqualFold(dir, other) {
				return nil, fmt.Errorf("ambiguous media directory %q", dir)
			}
		}
		owners[key] = dir
	}
	if len(owners) == 0 {
		return nil, fmt.Errorf("no unambiguous media directory for %q", v.key)
	}
	return owners, nil
}

func (v *editionView) projectMedia(planOnly bool) error {
	for key := range v.card.Game.Editions[v.key].Releases {
		if !catalogedit.Component(key) || !filepath.IsLocal(key) {
			return fmt.Errorf("unsafe media release path %q", key)
		}
	}
	owners, err := v.mediaOwners()
	if err != nil {
		return err
	}
	v.owners = owners
	v.media = map[string][32]byte{}
	info, err := catalogfs.Lstat(filepath.Join(v.owner, "media"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && !info.IsDir() {
		return fmt.Errorf("unsafe media path")
	}
	for key, sub := range owners {
		source := filepath.Join(v.owner, "media", sub)
		info, err := catalogfs.Lstat(source)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("unsafe media directory %q", sub)
		}
		entries, err := catalogfs.ReadDir(source)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if !e.Type().IsRegular() || !catalogedit.Component(e.Name()) {
				return fmt.Errorf("unsafe media member %q", e.Name())
			}
			rel := filepath.Join(key, e.Name())
			dst := filepath.Join(v.path, "media", rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
				return err
			}
			if planOnly {
				// Discovery checks existence and whether a legacy file is nonempty.
				// Avoid reading image and video contents just to build a plan.
				info, err := e.Info()
				if err != nil {
					return err
				}
				var marker []byte
				if info.Size() > 0 {
					marker = []byte{1}
				}
				if err := os.WriteFile(dst, marker, 0600); err != nil {
					return err
				}
				continue
			}
			h, err := copyMedia(filepath.Join(source, e.Name()), dst)
			if err != nil {
				return err
			}
			v.media[rel] = h
		}
	}
	return nil
}

func copyMedia(source, destination string) ([32]byte, error) {
	var sum [32]byte
	r, err := catalogfs.Open(source)
	if err != nil {
		return sum, err
	}
	defer r.Close()
	w, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return sum, err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(w, h), r)
	closeErr := w.Close()
	if err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, closeErr
}
func (v editionView) mergeMedia() error {
	packed, err := catalogfs.PlatformLayout(filepath.Dir(v.owner))
	if err != nil {
		return err
	}
	changes := map[string]string{}
	root := filepath.Join(v.path, "media")
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return nil
	}
	err = filepath.WalkDir(root, func(name string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || !catalogedit.Component(d.Name()) {
			return fmt.Errorf("unsafe provider file")
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		key := filepath.Dir(rel)
		if key == "." {
			key = ""
		}
		owner, ok := v.owners[key]
		if !ok {
			return fmt.Errorf("unknown provider media owner %q", key)
		}
		if before, ok := v.media[rel]; ok {
			f, err := os.Open(name)
			if err != nil {
				return err
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return err
			}
			if before == [32]byte(h.Sum(nil)) {
				return nil
			}
			return fmt.Errorf("provider would overwrite existing media %q", rel)
		}
		member := filepath.Join("media", owner, d.Name())
		target := filepath.Join(v.owner, member)
		if _, err := catalogfs.Lstat(target); !os.IsNotExist(err) {
			return fmt.Errorf("occupied media target %q", member)
		}
		if packed {
			changes[filepath.ToSlash(member)] = name
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		_, err = copyMedia(name, target)
		return err
	})
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		return catalogfs.PutFiles(v.owner, changes, nil)
	}
	return nil
}
