package cataloghistory

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogtxn"
)

// Only the projection of an accepted MAME snapshot belongs to a fold.
// Source archives, routing rules and planned mappings never enter history.
func bindingName(rel string) bool {
	parts := strings.Split(rel, "/")
	return len(parts) == 5 && strings.HasPrefix(rel, "bindings/romsets/mame/") && single(parts[3]) && !strings.HasPrefix(parts[3], ".") && parts[4] == "catalog.yaml"
}

func bindingState(base, rel string) (*catalogtxn.State, error) {
	if !bindingName(rel) {
		return nil, fmt.Errorf("invalid MAME binding path")
	}
	f, err := openRegular(base, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	hash, err := validatedDigest(base, rel)
	if err != nil {
		return nil, err
	}
	return &catalogtxn.State{Size: info.Size(), Modified: info.ModTime().UnixNano(), Mode: info.Mode(), SHA256: hash}, nil
}

func BindingChange(root, stage, rel string) (*catalogtxn.Change, error) {
	before, err := bindingState(root, rel)
	if err != nil {
		return nil, err
	}
	after, err := bindingState(stage, rel)
	if err != nil {
		return nil, err
	}
	return &catalogtxn.Change{Path: rel, Before: before, After: after}, nil
}

func validateBinding(c catalogtxn.ChangeSet) error {
	b := c.Binding
	mame := false
	for _, a := range c.Actions {
		mame = mame || a.Kind == "mame"
	}
	if b == nil {
		if mame {
			return fmt.Errorf("missing MAME bindings")
		}
		return nil
	}
	if (!mame && c.Reverses == "") || c.Platform != "Arcade" || c.PlatformDelta != 0 || !bindingName(b.Path) {
		return fmt.Errorf("invalid MAME binding scope")
	}
	for _, st := range []*catalogtxn.State{b.Before, b.After} {
		if st == nil || !st.Mode.IsRegular() || st.Size <= 0 || !digestOK(st.SHA256) {
			return fmt.Errorf("missing binding evidence")
		}
	}
	return nil
}

func (r *Record) matchBinding(base string, after bool) error {
	b := r.m.Changes.Binding
	if b == nil {
		return nil
	}
	want := b.Before
	if after {
		want = b.After
	}
	state, err := bindingState(base, b.Path)
	if err != nil {
		return err
	}
	if !samePayload(state, want) {
		return fmt.Errorf("MAME binding changed at %q", b.Path)
	}
	return nil
}

func (r *Record) storeBinding(stage string) error {
	b := r.m.Changes.Binding
	if b == nil {
		return nil
	}
	if err := r.matchBinding(stage, true); err != nil {
		return err
	}
	if err := r.matchBinding(r.root, false); err != nil {
		return err
	}
	id, n, fresh, err := storeObject(r.root, r.root, b.Path, b.Before.SHA256)
	if err != nil {
		return err
	}
	if id != b.Before.SHA256 || n != b.Before.Size {
		return fmt.Errorf("MAME binding changed during capture")
	}
	if fresh {
		r.m.StoredBytes += n
	}
	return nil
}

// RestoreBinding recreates a separate staged file without touching the live
// binding. The same routine supplies the optional original platform backup.
func (r *Record) RestoreBinding(stage string) error {
	b := r.m.Changes.Binding
	if b == nil {
		return nil
	}
	root, err := checkedRoot(stage)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := walkDir(root, filepath.ToSlash(filepath.Dir(b.Path)), true); err != nil {
		return err
	}
	if err := r.restoreFile(root, filepath.FromSlash(b.Path), b.Before); err != nil {
		return err
	}
	return r.matchBinding(stage, false)
}

func CopyBinding(root, stage, rel string) error {
	if !bindingName(rel) {
		return fmt.Errorf("invalid MAME projection")
	}
	in, err := openRegular(root, rel)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	dst := filepath.Join(stage, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

func (r *Record) PublishBinding(stage string) error {
	b := r.m.Changes.Binding
	if b == nil {
		return nil
	}
	if err := r.matchBinding(stage, true); err != nil {
		return err
	}
	if err := r.matchBinding(r.root, false); err != nil {
		return err
	}
	path := filepath.FromSlash(b.Path)
	return os.Rename(filepath.Join(stage, path), filepath.Join(r.root, path))
}

func (r *Record) SyncBinding(stage string) error {
	b := r.m.Changes.Binding
	if b == nil {
		return nil
	}
	p := filepath.FromSlash(b.Path)
	return r.SyncSwap(filepath.Join(stage, p), filepath.Join(r.root, p))
}
