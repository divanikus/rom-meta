package catalogtxn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// InspectMetadata is the physical scope of a schema-only migration. Inspect
// exactly two levels, never descending into media or opening any sidecars.
// Like InspectPayload, hash document bytes even if size and mtime agree.
func InspectMetadata(ctx context.Context, root string) (Tree, error) {
	if err := ctx.Err(); err != nil {
		return Tree{}, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return Tree{}, err
	}
	if !info.IsDir() {
		return Tree{}, fmt.Errorf("expected a platform directory: %s", root)
	}
	base, err := os.OpenRoot(root)
	if err != nil {
		return Tree{}, err
	}
	defer base.Close()
	paths := map[string]State{".": {Mode: info.Mode()}}
	entries, err := metadataEntries(base, ".", info)
	if err != nil {
		return Tree{}, err
	}
	for _, d := range entries {
		if err := ctx.Err(); err != nil {
			return Tree{}, err
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		switch strings.ToLower(name) {
		case "catalog-conversion.pending":
			return Tree{}, fmt.Errorf("catalog conversion incomplete: %s", root)
		case "_catalog.yaml", "_platform.yaml", "catalog-storage.yaml":
			if err := metadataFile(base, name, paths); err != nil {
				return Tree{}, err
			}
			continue
		}
		if d.Type()&os.ModeSymlink != 0 {
			return Tree{}, fmt.Errorf("linked platform member %q", name)
		}
		if !d.IsDir() {
			continue
		}
		if !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:") {
			return Tree{}, fmt.Errorf("invalid card folder %q", name)
		}
		st, err := base.Lstat(name)
		if err != nil {
			return Tree{}, err
		}
		files, err := metadataEntries(base, name, st)
		if err != nil {
			return Tree{}, err
		}
		// Match catalogfs.IsCardDir. Keep missing documents visible to normal
		// validation but leave legacy underscore service directories alone.
		card := !strings.HasPrefix(name, "_")
		for _, f := range files {
			switch strings.ToLower(f.Name()) {
			case "game.yaml", "fingerprints.yaml", "metadata.zip":
				if err := metadataFile(base, name+"/"+f.Name(), paths); err != nil {
					return Tree{}, err
				}
				card = true
			}
		}
		if card {
			paths[name] = State{Mode: st.Mode()}
		}
	}
	return sealMetadata(paths), nil
}

func metadataEntries(root *os.Root, name string, info os.FileInfo) ([]os.DirEntry, error) {
	if !info.IsDir() {
		return nil, fmt.Errorf("expected metadata directory %q", name)
	}
	dir, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	st, err := dir.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, st) {
		return nil, fmt.Errorf("metadata directory changed: %q", name)
	}
	return dir.ReadDir(-1)
}

func metadataFile(root *os.Root, path string, paths map[string]State) error {
	name := filepath.FromSlash(path)
	if file := filepath.Base(name); file != strings.ToLower(file) {
		return fmt.Errorf("unexpected metadata spelling %q", path)
	}
	st, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("unsupported metadata file type: %s", path)
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	got, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(st, got) || n != st.Size() || n != got.Size() || st.Mode() != got.Mode() || !st.ModTime().Equal(got.ModTime()) {
		return fmt.Errorf("metadata changed while reading %q", path)
	}
	paths[path] = State{Mode: st.Mode(), Size: n, Modified: st.ModTime().UnixNano(), SHA256: hex.EncodeToString(h.Sum(nil))}
	return nil
}

// IsMetadata distinguishes a schema-only inventory from a full payload scan.
func (t Tree) IsMetadata() bool { return t.metadata }

// MetadataPaths returns sorted physical paths, including card directories.
// The root itself is available separately via Lookup(".").
func (t Tree) MetadataPaths() []string {
	if !t.metadata {
		return nil
	}
	names := make([]string, 0, len(t.paths)-1)
	for path := range t.paths {
		if path != "." {
			names = append(names, path)
		}
	}
	slices.Sort(names)
	return names
}

// WithMetadataStates reconstructs either endpoint of a partially applied
// replacement. Reject missing, unrelated or externally changed documents.
// Copy timestamps alone may differ. The digest includes all unchanged paths.
func (t Tree) WithMetadataStates(files []Change, after bool) (Tree, error) {
	if !t.metadata {
		return Tree{}, fmt.Errorf("expected a metadata inventory")
	}
	paths := maps.Clone(t.paths)
	seen := map[string]bool{}
	for _, f := range files {
		current, ok := paths[f.Path]
		if !ok || seen[f.Path] || !current.Mode.IsRegular() || !metadataState(f.Before) || !metadataState(f.After) {
			return Tree{}, fmt.Errorf("invalid metadata replacement %q", f.Path)
		}
		seen[f.Path] = true
		matches := func(s *State) bool {
			return s.Mode == current.Mode && s.Size == current.Size && s.SHA256 == current.SHA256
		}
		if !matches(f.Before) && !matches(f.After) {
			return Tree{}, fmt.Errorf("metadata differs from both migration states: %q", f.Path)
		}
		if after {
			paths[f.Path] = *f.After
		} else {
			paths[f.Path] = *f.Before
		}
	}
	return sealMetadata(paths), nil
}

func metadataState(s *State) bool {
	if s == nil || !s.Mode.IsRegular() || s.Size < 0 || len(s.SHA256) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s.SHA256)
	return err == nil
}

func sealMetadata(paths map[string]State) Tree {
	// Match filepath.WalkDir order, even for adjacent names like "A" and "A B".
	keys := slices.Collect(maps.Keys(paths))
	slices.SortFunc(keys, func(a, b string) int {
		if a == b {
			return 0
		}
		if a == "." {
			return -1
		}
		if b == "." {
			return 1
		}
		left, _, _ := strings.Cut(a, "/")
		right, _, _ := strings.Cut(b, "/")
		if left != right {
			return strings.Compare(left, right)
		}
		return strings.Compare(a, b)
	})
	rev, content := sha256.New(), sha256.New()
	for _, k := range keys {
		s := paths[k]
		fmt.Fprintf(content, "%q %d %d %s\n", k, s.Mode, s.Size, s.SHA256)
		fmt.Fprintf(rev, "%q %d %d %d %s\n", k, s.Mode, s.Size, s.Modified, s.SHA256)
	}
	return Tree{metadata: true, paths: paths, Revision: hex.EncodeToString(rev.Sum(nil)), content: hex.EncodeToString(content.Sum(nil))}
}
