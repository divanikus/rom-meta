package dat

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"rommeta/internal/catalogfs"
)

// v1 used safePathName for the YAML key itself. Use that persisted key
// verbatim. Sanitizing again could select another release's directory.
func v2MediaSegment(s string) bool {
	return filepath.IsLocal(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0 &&
		!strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.ContainsAny(s, "/\\:<>\"|?*")
}

// A staged refresh learns which release keys move only after matching the
// input DAT. Bind the loader to the private stage, never to the live root.
var mediaStages sync.Map

func WithMediaStage(platform string, load func([]string) error, work func() error) error {
	if _, busy := mediaStages.LoadOrStore(filepath.Clean(platform), load); busy {
		return fmt.Errorf("duplicate DAT media stage")
	}
	defer mediaStages.Delete(filepath.Clean(platform))
	return work()
}

// The caller supplies a private platform stage for writes. A preview checks
// the same logical directories and destinations without creating scratch files.
func moveV2Media(platformPath string, moves []v2MediaMove, write bool) (int, error) {
	if len(moves) == 0 {
		return 0, nil
	}
	packed, err := catalogfs.PlatformLayout(platformPath)
	if err != nil {
		return 0, err
	}
	byGame := map[string][]v2MediaMove{}
	for _, m := range moves {
		if !v2MediaSegment(m.Folder) || !v2MediaSegment(m.From) || strings.EqualFold(m.From, "_fold") {
			return 0, fmt.Errorf("unsafe media source %q / %q", m.Folder, m.From)
		}
		if m.From != m.To {
			byGame[m.Folder] = append(byGame[m.Folder], m)
		}
	}
	var count int
	folders := slices.Sorted(maps.Keys(byGame))
	if load, ok := mediaStages.Load(filepath.Clean(platformPath)); ok {
		if err := load.(func([]string) error)(folders); err != nil {
			return 0, err
		}
	}
	for _, folder := range folders {
		game := filepath.Join(platformPath, folder)
		plan, err := planV2Media(game, byGame[folder], packed)
		if err != nil {
			return 0, fmt.Errorf("media in %q: %w", folder, err)
		}
		if write && len(plan.keys) > 0 {
			if err := plan.apply(game, packed); err != nil {
				return 0, fmt.Errorf("moving media in %q: %w", folder, err)
			}
		}
		count += len(plan.keys)
	}
	return count, nil
}

type v2MediaPlan struct {
	keys    []v2MediaMove
	members map[string]string // packed source member -> destination
}

func planV2Media(game string, moves []v2MediaMove, packed bool) (p v2MediaPlan, err error) {
	media := filepath.Join(game, "media")
	for _, dir := range []string{game, media} {
		info, e := catalogfs.Lstat(dir)
		if os.IsNotExist(e) {
			return p, nil
		}
		if e != nil {
			return p, e
		}
		if !info.IsDir() {
			return p, fmt.Errorf("expected directory %q", dir)
		}
	}
	entries, err := catalogfs.ReadDir(media)
	if err != nil {
		return p, err
	}
	existing := map[string]fs.DirEntry{}
	for _, e := range entries {
		k := strings.ToLower(e.Name())
		if existing[k] != nil {
			return p, fmt.Errorf("case-colliding media entries %q and %q", e.Name(), existing[k].Name())
		}
		existing[k] = e
	}
	sources, destinations := map[string]bool{}, map[string]bool{}
	for _, m := range moves {
		from, to := strings.ToLower(m.From), strings.ToLower(m.To)
		e := existing[from]
		if e == nil {
			continue
		}
		if e.Name() != m.From || !e.IsDir() {
			return p, fmt.Errorf("expected exact media directory %q", m.From)
		}
		if !v2MediaSegment(m.To) || strings.EqualFold(m.To, "_fold") {
			return p, fmt.Errorf("unsafe media destination %q", m.To)
		}
		if sources[from] || destinations[to] {
			return p, fmt.Errorf("ambiguous media move %q to %q", m.From, m.To)
		}
		sources[from], destinations[to] = true, true
		p.keys = append(p.keys, m)
	}
	p.members = map[string]string{}
	for _, m := range p.keys {
		to := strings.ToLower(m.To)
		if existing[to] != nil && !sources[to] {
			return p, fmt.Errorf("media destination %q already exists", m.To)
		}
		src := filepath.Join(media, m.From)
		if packed {
			if _, e := os.Lstat(src); !os.IsNotExist(e) {
				return p, fmt.Errorf("unexpected loose media in packed source %q", src)
			}
		}
		err = catalogfs.WalkDir(src, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("unsafe media entry %q", path)
			}
			if packed {
				rel, e := filepath.Rel(src, path)
				if e != nil {
					return e
				}
				tail := filepath.ToSlash(rel)
				p.members["media/"+m.From+"/"+tail] = "media/" + m.To + "/" + tail
			}
			return nil
		})
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

// Evacuate all sources before assigning any destination, including swaps
// and case-only renames on case-insensitive filesystems.
func (p v2MediaPlan) apply(game string, packed bool) (err error) {
	scratch, err := os.MkdirTemp(filepath.Dir(filepath.Dir(game)), ".rommeta-media-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	if !packed {
		for i, m := range p.keys {
			if err := os.Rename(filepath.Join(game, "media", m.From), filepath.Join(scratch, strconv.Itoa(i))); err != nil {
				return err
			}
		}
		for i, m := range p.keys {
			if err := os.Rename(filepath.Join(scratch, strconv.Itoa(i)), filepath.Join(game, "media", m.To)); err != nil {
				return err
			}
		}
		return nil
	}
	files := map[string]string{}
	for src, dst := range p.members {
		temp := filepath.Join(scratch, strconv.Itoa(len(files)))
		if err := copyV2MediaMember(filepath.Join(game, filepath.FromSlash(src)), temp); err != nil {
			return err
		}
		files[dst] = temp
	}
	// PutFiles applies removals last. Do not delete a replacement in a swap.
	var remove []string
	for src := range p.members {
		if _, replaced := files[src]; !replaced {
			remove = append(remove, src)
		}
	}
	return catalogfs.PutFiles(game, files, remove)
}

func copyV2MediaMember(src, dst string) (err error) {
	in, err := catalogfs.Open(src)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
