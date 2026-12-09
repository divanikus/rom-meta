// Package catalogtxn describes one staged platform publication.
// A local journal can seal this description with content hashes before activation.
package catalogtxn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// NewID identifies one operation or platform publication without using catalog paths.
func NewID() string { return rand.Text() }

// ChangeSet keeps the reviewed intent separate from the physical diff.
// Paths are slash-separated, relative to Platform. ParentID groups publications
// from one command or browser batch without implying cross-platform atomicity.
type ChangeSet struct {
	Binding                        *Change `json:"binding,omitempty"`
	ID, ParentID, Origin, Platform string
	ExpectedRevision               string
	Actions                        []Action
	Files                          []Change
	// BeforeSchema marks a sealed schema transition or a metadata-only
	// native disc edit (2 to 2). CatalogSchema identifies the destination.
	BeforeSchema  int    `json:"before_schema,omitempty"`
	CatalogSchema int    `json:"catalog_schema,omitempty"`
	PlatformDelta int    `json:"platform_delta,omitempty"`
	Reverses      string `json:"reverses,omitempty"`
}

// InverseSchemas keeps ordinary edits on their native schema and swaps the
// direction of an explicit migration. Zero preserves legacy manifest encoding.
func (c ChangeSet) InverseSchemas() (from, to int) {
	if c.BeforeSchema != 0 {
		return c.CatalogSchema, c.BeforeSchema
	}
	return 0, c.CatalogSchema
}

// Inputs are the card folders read by the action, including a surviving card.
// The platform revision also guards dependencies outside those folders.
type Action struct {
	Kind            string
	Inputs, Targets []string
	Transfers       []Transfer
}

type Transfer struct{ Kind, From, To string }

// A nil side means the path must be absent on that side of the swap.
type Change struct {
	Path          string
	Before, After *State
}

type State struct {
	Mode           os.FileMode
	Size, Modified int64
	SHA256         string
}

type Tree struct {
	Revision string
	paths    map[string]State
	content  string
	metadata bool
}

// Inspect walks the physical tree so archives are compared as units and
// directory creation/removal (even empty directories) changes the revision.
// Read catalog documents even when size and mtime agree. Do not stream the
// entire media library through the hasher on every merge.
func Inspect(ctx context.Context, root string) (Tree, error) {
	return inspect(ctx, root, make(map[string]State), false)
}

// Revision checks a live tree without retaining another full inventory.
func Revision(ctx context.Context, root string) (string, error) {
	tree, err := inspect(ctx, root, nil, false)
	return tree.Revision, err
}

// InspectPayload hashes every regular file for writers that may replace
// media without changing size or timestamp.
func InspectPayload(ctx context.Context, root string) (Tree, error) {
	return inspect(ctx, root, make(map[string]State), true)
}
func Absent() Tree {
	return Tree{Revision: fmt.Sprintf("%x", sha256.Sum256([]byte("absent platform")))}
}

// ContentDigest identifies the bytes in an InspectPayload or InspectMetadata tree.
// It ignores copy timestamps and regenerable root indexes, but includes
// permissions, relative names, empty directories and all other bytes.
func (t Tree) ContentDigest() string { return t.content }
func (t Tree) Bytes() int64 {
	var n int64
	for _, s := range t.paths {
		n += s.Size
	}
	return n
}
func inspect(ctx context.Context, root string, paths map[string]State, full bool) (Tree, error) {
	return inspectScope(ctx, root, paths, full, nil)
}

// InspectScope keeps the whole platform in the drift guard. Only files
// materialized for this writer enter the physical diff and content hashing.
func InspectScope(ctx context.Context, root string, include func(string) bool) (Tree, error) {
	return inspectScope(ctx, root, make(map[string]State), false, include)
}
func inspectScope(ctx context.Context, root string, paths map[string]State, full bool, include func(string) bool) (Tree, error) {
	tree := Tree{paths: paths}
	content := sha256.New()
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported catalog file type: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		selected := include == nil || info.IsDir() || include(rel)
		st := State{Mode: info.Mode()}
		if !info.IsDir() {
			st.Size, st.Modified = info.Size(), info.ModTime().UnixNano()
			name := strings.ToLower(d.Name())
			if full || (include != nil && selected) || strings.HasSuffix(name, ".yaml") || name == "metadata.zip" || name == "_index.sqlite" {
				st.SHA256, err = digest(path)
				if err != nil {
					return err
				}
			}
		}
		if full && !(st.Mode.IsRegular() && (rel == "_index.sqlite" || rel == "_catalog-revision")) {
			fmt.Fprintf(content, "%q %d %d %s\n", rel, st.Mode, st.Size, st.SHA256)
		}
		if paths != nil && selected {
			paths[rel] = st
		}
		fmt.Fprintf(h, "%q %d %d %d %s\n", rel, st.Mode, st.Size, st.Modified, st.SHA256)
		return nil
	})
	if err != nil {
		return Tree{}, err
	}
	if full {
		tree.content = fmt.Sprintf("%x", content.Sum(nil))
	}
	tree.Revision = fmt.Sprintf("%x", h.Sum(nil))
	return tree, nil
}

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// CheckNames enforces a portable physical namespace for a recorded tree.
func (t Tree) CheckNames(validate func(string) error) error {
	return t.CheckCardNames(validate, nil)
}

// CheckCardNames preserves case only for exact, separately verified sibling
// card roots. All other components must still use portable unique spellings.
func (t Tree) CheckCardNames(validate func(string) error, exact map[string]bool) error {
	reserved := make(map[string]bool, len(exact))
	for card := range exact {
		reserved[strings.ToLower(card)] = true
	}
	seen := make(map[string]bool, len(t.paths))
	for name := range t.paths {
		if name == "." {
			continue
		}
		if err := validate(name); err != nil {
			return err
		}
		key := strings.ToLower(name)
		if len(exact) != 0 {
			owner, suffix, _ := strings.Cut(name, "/")
			if reserved[strings.ToLower(owner)] {
				if !exact[owner] {
					return fmt.Errorf("case collision at %q", name)
				}
				key = owner + "/" + strings.ToLower(suffix)
			}
		}
		if seen[key] {
			return fmt.Errorf("case collision at %q", name)
		}
		seen[key] = true
	}
	return nil
}

// Diff excludes timestamp noise from copying an unchanged document. Physical
// deletes and creates are retained even for moves and deduplication, whose
// logical endpoints are recorded separately by the planner.
func (t Tree) Diff(staged Tree) []Change {
	var changes []Change
	for path, old := range t.paths {
		if path == "." && staged.paths == nil {
			continue
		}
		next, ok := staged.paths[path]
		if !ok {
			changes = append(changes, Change{Path: path, Before: &old})
		} else if old != next && !(old.SHA256 != "" && old.SHA256 == next.SHA256 && old.Mode == next.Mode) {
			changes = append(changes, Change{Path: path, Before: &old, After: &next})
		}
	}
	for path, next := range staged.paths {
		if path == "." && t.paths == nil {
			continue
		}
		if _, ok := t.paths[path]; !ok {
			changes = append(changes, Change{Path: path, After: &next})
		}
	}
	slices.SortFunc(changes, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return changes
}

// AllFiles includes the external MAME catalog binding when counting recovery
// references. Files alone always uses platform-relative names.
func (c ChangeSet) AllFiles() []Change {
	if c.Binding == nil {
		return c.Files
	}
	return append(slices.Clip(c.Files), *c.Binding)
}

func (t Tree) Lookup(name string) (State, bool) { v, ok := t.paths[name]; return v, ok }
