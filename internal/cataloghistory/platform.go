package cataloghistory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"rommeta/internal/catalogtxn"
)

func recordableKind(kind string) bool {
	switch kind {
	case "merge", "separate", "split", "edit", "raw", "fingerprints", "disc-set", "dat", "variants", "provider", "media", "mame":
		return true
	}
	return false
}

// Platform metadata belongs to a DAT transition. Never extend the payload
// allowlist to general root-level documents or derived indexes.
func PlatformFile(name string) bool {
	switch name {
	case "_platform.yaml", "_catalog.yaml", "catalog-storage.yaml":
		return true
	}
	return false
}

func CheckAbsent(root, platform string) error {
	if !single(platform) {
		return fmt.Errorf("unsafe platform name")
	}
	if err := checkDir(root, "platforms"); err != nil {
		if os.IsNotExist(err) {
			return CheckPlatformPath(root, platform, true)
		}
		return err
	}
	dir, err := checkedRoot(filepath.Join(root, "platforms"))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := exactName(dir, platform); err != nil {
		return err
	}
	if _, err := dir.Lstat(platform); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return fmt.Errorf("platform destination already exists: %s", platform)
}

// Deleting a newly created platform is permitted only if its full membership
// still matches. The two derived files are regenerated outside transactions.
func (r *Record) checkPlatformMembers() error {
	expected := map[string]bool{}
	for _, f := range r.m.Changes.Files {
		expected[f.Path] = true
	}
	d, err := checkedRoot(r.live())
	if err != nil {
		return err
	}
	defer d.Close()
	return fs.WalkDir(d.FS(), ".", func(name string, entry fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if name == "." || expected[name] {
			return nil
		}
		if (name == "_catalog-revision" || name == "_index.sqlite") && entry.Type().IsRegular() {
			return nil
		}
		return fmt.Errorf("unexpected platform member %q", name)
	})
}

func (r *Record) transitionStatus(s Status) Status {
	uncertain := func(err error) Status { s.State = "uncertain"; s.Detail = err.Error(); return s }
	if r.m.Changes.PlatformDelta == 1 {
		if s.Backup != "" {
			return uncertain(fmt.Errorf("unexpected original during creation"))
		}
		if r.matches(r.live(), false) == nil {
			s.State = "unapplied"
			return s
		}
		if err := r.matches(r.live(), true); err != nil {
			return uncertain(err)
		}
		if err := r.checkPlatformMembers(); err != nil {
			return uncertain(err)
		}
		if err := checkDir(r.root, r.m.Stage+"/platforms/"+s.Platform); !errors.Is(err, fs.ErrNotExist) {
			return uncertain(fmt.Errorf("creation stage still present"))
		}
	} else {
		if s.Backup == "" {
			if err := r.matches(r.live(), false); err != nil {
				return uncertain(err)
			}
			s.State = "unapplied"
			return s
		}
		if err := r.matches(r.live(), true); err != nil {
			return uncertain(err)
		}
		if err := r.matches(filepath.Join(r.root, filepath.FromSlash(s.Backup)), false); err != nil {
			return uncertain(err)
		}
	}
	s.State = "published_unfinalized"
	return s
}

// Estimate reuses the same input policy and object verification as Prepare,
// without creating a journal or reserving a backup.
func Estimate(ctx context.Context, root, live, stage string, changes []catalogtxn.Change) (newBytes, reused int64, err error) {
	seen := map[string]bool{}
	for _, f := range changes {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		for _, v := range []struct {
			base  string
			state *catalogtxn.State
		}{{live, f.Before}, {stage, f.After}} {
			if v.state == nil || v.state.Mode.IsDir() {
				continue
			}
			digest, e := validatedDigest(v.base, f.Path)
			if e != nil {
				return 0, 0, fmt.Errorf("history coverage for %s: %w", f.Path, e)
			}
			if v.state.SHA256 != "" && v.state.SHA256 != digest {
				return 0, 0, fmt.Errorf("history input changed: %s", f.Path)
			}
			if v.state != f.Before {
				continue
			}
			if seen[digest] {
				reused += v.state.Size
				continue
			}
			seen[digest] = true
			e = verifyObject(root, digest)
			if errors.Is(e, os.ErrNotExist) {
				newBytes += v.state.Size
			} else if e != nil {
				return 0, 0, e
			} else {
				reused += v.state.Size
			}
		}
	}
	return newBytes, reused, nil
}

func CheckPlatformPath(base, platform string, allowNew bool) error {
	if !single(platform) {
		return fmt.Errorf("unsafe platform name")
	}
	r, err := checkedRoot(base)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := exactName(r, "platforms"); err != nil {
		return err
	}
	if err := walkDir(r, "platforms", false); err != nil {
		if allowNew && os.IsNotExist(err) {
			return nil
		}
		return err
	}
	path := filepath.Join("platforms", platform)
	if err := exactName(r, path); err != nil {
		return err
	}
	if err := walkDir(r, "platforms/"+platform, false); err != nil {
		if allowNew && os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return nil
}
