package cataloghistory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"rommeta/internal/catalogtxn"
)

// A manifest from T2 has no members. New records also pin unchanged siblings
// on the same cards, without copying those files into the object store.
type member struct {
	Path string
	Mode os.FileMode
	Hash string
}

func Cards(c catalogtxn.ChangeSet) []string {
	set := map[string]bool{}
	for _, a := range c.Actions {
		for _, name := range a.Inputs {
			set[name] = true
		}
		for _, name := range a.Targets {
			set[name] = true
		}
	}
	out := make([]string, 0, len(set))
	for card := range set {
		out = append(out, card)
	}
	slices.Sort(out)
	return out
}

func dependencies(ctx context.Context, dir string, c catalogtxn.ChangeSet) ([]member, error) {
	root, err := checkedRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	changed := map[string]bool{}
	for _, f := range c.Files {
		changed[f.Path] = true
	}
	var out []member
	names := make(nameIndex)
	for _, card := range Cards(c) {
		if err := names.check(root, card); err != nil {
			return nil, err
		}
		if _, err := root.Lstat(card); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		err := fs.WalkDir(root.FS(), card, func(name string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if changed[name] {
				return nil
			}
			st, e := d.Info()
			if e != nil {
				return e
			}
			if reparse(st) || (!st.IsDir() && !st.Mode().IsRegular()) || safeRel(name) != nil || secret.MatchString(name) {
				return fmt.Errorf("unsafe card dependency")
			}
			v := member{Path: name, Mode: st.Mode()}
			if !st.IsDir() {
				v.Hash, e = hashFile(dir, name)
				if e != nil {
					return e
				}
			}
			out = append(out, v)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Review retains the diagnosis even when a damaged record cannot be opened.
type Review struct {
	Status
	Record *Record
}

func Reviews(ctx context.Context, root string) ([]Review, error) {
	ids, err := recordIDs(root)
	if err != nil {
		return nil, err
	}
	rows := make([]Review, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r, err := load(root, id)
		if err != nil {
			rows = append(rows, Review{Status: Status{ID: id, State: "uncertain", Detail: err.Error()}})
			continue
		}
		status := r.statusContext(ctx)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows = append(rows, Review{status, r})
	}
	if pending, e := pendingID(root); e == nil && pending != "" && !slices.Contains(ids, pending) {
		if active, _ := pendingSwitch(root, pending); active {
			p, e := recoverSwitch(ctx, root, pending, "", nil)
			s := Status{ID: pending, Platform: p.Platform, State: p.State, Detail: "interrupted file publication; use catalog migrate --recover"}
			if e != nil {
				s.State = "uncertain"
				s.Detail = e.Error()
			}
			rows = append(rows, Review{Status: s})
		}
	}
	slices.SortStableFunc(rows, func(a, b Review) int { return b.Created.Compare(a.Created) })
	return rows, nil
}

func (r *Record) Changes() catalogtxn.ChangeSet { return r.m.Changes }
func (r *Record) KeptBackup() bool              { return r.m.KeepBackup }
func (r *Record) Revision() string              { return r.m.Checksum }
func (r *Record) Committed() bool               { return r.m.Phase == committed }
func (r *Record) Prepared() bool                { return r.m.Phase == prepared }

// Check the exact on-disk spelling of every existing component. An absent
// target must not have a case alias even on a case-sensitive filesystem.
// Cache directory listings only for this one validation pass. Scanning a
// whole platform once per changed path is prohibitive on large shares.
type nameIndex map[string]map[string]string

func (idx nameIndex) check(root *os.Root, p string) error {
	dir, leaf := filepath.Dir(p), filepath.Base(p)
	if idx[dir] == nil {
		f, err := root.Open(dir)
		if err != nil {
			return err
		}
		list, err := f.Readdirnames(-1)
		f.Close()
		if err != nil {
			return err
		}
		idx[dir] = make(map[string]string, len(list))
		for _, name := range list {
			key := strings.ToLower(name)
			if prev, ok := idx[dir][key]; ok && prev != name {
				if runtime.GOOS == "linux" && dir == "." {
					// Mark the spelling ambiguous. Checking either sibling or a
					// new alias still fails, but unrelated paths remain usable.
					idx[dir][key] = ""
					continue
				}
				return fmt.Errorf("case collision: %q and %q", prev, name)
			}
			idx[dir][key] = name
		}
	}
	if existing, ok := idx[dir][strings.ToLower(leaf)]; ok && existing != leaf {
		return fmt.Errorf("case collision at %q with %q", p, existing)
	}
	return nil
}
func (idx nameIndex) checkPath(root *os.Root, name string) error {
	p := "."
	for _, part := range strings.Split(name, "/") {
		p = filepath.Join(p, part)
		if err := idx.check(root, p); err != nil {
			return err
		}
		info, err := root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if reparse(info) {
			return fmt.Errorf("unsafe history path %q", p)
		}
	}
	return nil
}

func (r *Record) CheckResult(ctx context.Context) error {
	if !r.Committed() {
		return fmt.Errorf("transaction is %s", r.m.Phase)
	}
	c := r.m.Changes
	if err := r.matchBinding(r.root, true); err != nil {
		return err
	}
	if c.PlatformDelta == -1 {
		return CheckAbsent(r.root, c.Platform)
	}
	if c.PlatformDelta == 1 {
		if err := r.checkPlatformMembers(); err != nil {
			return err
		}
	}
	root, err := checkedRoot(r.live())
	if err != nil {
		return err
	}
	defer root.Close()
	names := make(nameIndex)
	cards := map[string]bool{}
	for _, card := range Cards(c) {
		cards[card] = true
	}
	for _, f := range c.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		owner, _, _ := strings.Cut(f.Path, "/")
		if !cards[owner] && !PlatformFile(f.Path) {
			return fmt.Errorf("path outside recorded cards: %q", f.Path)
		}
		// Migration rechecks every exact path in the recorded scope
		// in checkContents below, including unchanged documents.
		if r.m.Version < 3 {
			if err := names.checkPath(root, f.Path); err != nil {
				return err
			}
		}
	}
	if err := r.matches(r.live(), true); err != nil {
		return err
	}
	if r.m.Version >= 3 {
		return r.checkContents(ctx, r.live(), true)
	}
	if r.m.Version == 2 {
		current, err := dependencies(ctx, r.live(), c)
		if err != nil {
			return err
		}
		want := map[string]member{}
		for _, v := range r.m.Members {
			want[v.Path] = v
		}
		for _, v := range current {
			if want[v.Path] != v {
				return fmt.Errorf("changed or unexpected card dependency %q", v.Path)
			}
			delete(want, v.Path)
		}
		for _, v := range r.m.Members {
			if _, missing := want[v.Path]; missing {
				return fmt.Errorf("missing card dependency %q", v.Path)
			}
		}
	}
	return nil
}

// Restore only physical paths inside a private clone. Never write through a
// linked stage file, never remove a directory recursively, never unpack a ZIP.
func (r *Record) Restore(ctx context.Context, dir string) error {
	if !r.Committed() {
		return fmt.Errorf("cannot restore an uncommitted record")
	}
	if err := r.matches(dir, true); err != nil {
		return err
	}
	root, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files := slices.Clone(r.m.Changes.Files)
	slices.SortFunc(files, func(a, b catalogtxn.Change) int { return strings.Compare(a.Path, b.Path) })
	for _, f := range slices.Backward(files) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.After == nil || f.After.Mode.IsDir() && f.Before != nil && f.Before.Mode.IsDir() {
			continue
		}
		if err := root.Remove(filepath.FromSlash(f.Path)); err != nil {
			return fmt.Errorf("remove staged %s: %w", f.Path, err)
		}
	}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.Before == nil {
			continue
		}
		name := filepath.FromSlash(f.Path)
		if f.Before.Mode.IsDir() {
			if f.After == nil || !f.After.Mode.IsDir() {
				if err := root.Mkdir(name, 0700); err != nil {
					return err
				}
			}
			continue
		}
		if err := r.restoreFile(root, name, f.Before); err != nil {
			return fmt.Errorf("restore %s: %w", f.Path, err)
		}
		// Revalidate untrusted bytes using the destination's policy before parsing.
		sum, err := validatedDigest(dir, f.Path)
		if err != nil {
			return fmt.Errorf("validate %s: %w", f.Path, err)
		}
		if sum != f.Before.SHA256 {
			return fmt.Errorf("recovery object changed for %s", f.Path)
		}
	}
	for _, f := range slices.Backward(files) {
		if f.Before != nil && f.Before.Mode.IsDir() {
			if err := root.Chmod(filepath.FromSlash(f.Path), f.Before.Mode.Perm()); err != nil {
				return err
			}
		}
	}
	if err := r.checkContents(ctx, dir, false); err != nil {
		return err
	}
	return r.matches(dir, false)
}

func (r *Record) restoreFile(root *os.Root, name string, st *catalogtxn.State) error {
	obj, err := objectPath(st.SHA256)
	if err != nil {
		return err
	}
	src, err := openRegular(r.root, obj)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if info.Size() != st.Size {
		return fmt.Errorf("recovery object size changed")
	}
	dst, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	modified := time.Unix(0, st.Modified)
	if err := root.Chtimes(name, modified, modified); err != nil {
		return err
	}
	return root.Chmod(name, st.Mode.Perm())
}

// Recheck after staging and just before publication. Do not accept a swapped
// manifest, a damaged object or external changes since the first check.
func (r *Record) Recheck(ctx context.Context) error {
	current, err := load(r.root, r.m.Changes.ID)
	if err != nil {
		return err
	}
	if current.Revision() != r.Revision() {
		return fmt.Errorf("history transaction changed: %s", r.m.Changes.ID)
	}
	if err := current.objectsOK(); err != nil {
		return err
	}
	return current.CheckResult(ctx)
}

func samePayload(a, b *catalogtxn.State) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Mode == b.Mode && a.Size == b.Size && a.SHA256 == b.SHA256
}

// Only the inverse set of physical paths may enter the new publication.
// Ignore mtime precision differences across filesystems.
func (r *Record) VerifyInverse(next catalogtxn.ChangeSet) error {
	changes := next.AllFiles()
	from, to := r.m.Changes.InverseSchemas()
	if next.BeforeSchema != from || next.CatalogSchema != to {
		return fmt.Errorf("unexpected inverse schema for %s", r.m.Changes.ID)
	}
	if next.PlatformDelta != -r.m.Changes.PlatformDelta || len(changes) != len(r.m.Changes.AllFiles()) {
		return fmt.Errorf("unexpected inverse path count for %s", r.m.Changes.ID)
	}
	for i, old := range r.m.Changes.AllFiles() {
		f := changes[i]
		if f.Path != old.Path || !samePayload(f.Before, old.After) || !samePayload(f.After, old.Before) {
			return fmt.Errorf("unexpected inverse change at %q (expected %q)", f.Path, old.Path)
		}
	}
	return nil
}
