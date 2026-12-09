package cataloghistory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// Status is a read-only diagnosis. No operation is replayed by inspection.
type Status struct {
	ID          string    `json:"id"`
	OperationID string    `json:"operation_id,omitempty"`
	Platform    string    `json:"platform,omitempty"`
	State       string    `json:"state"`
	Detail      string    `json:"detail,omitempty"`
	Backup      string    `json:"backup,omitempty"`
	Stage       string    `json:"stage,omitempty"`
	Created     time.Time `json:"created"`
	StoredBytes int64     `json:"stored_bytes"`
}

func (r *Record) objectsOK() error {
	seen := map[string]bool{}
	for _, f := range r.m.Changes.AllFiles() {
		if f.Before != nil && f.Before.Mode.IsRegular() && !seen[f.Before.SHA256] {
			if err := verifyObject(r.root, f.Before.SHA256); err != nil {
				return fmt.Errorf("damaged recovery object for %s: %w", f.Path, err)
			}
			seen[f.Before.SHA256] = true
		}
	}
	return nil
}

// Match only recorded paths. Derived indexes and catalog revision stamps
// may legitimately be refreshed by the caller after the platform swap.
func (r *Record) matches(dir string, after bool) error {
	if filepath.Clean(dir) == filepath.Clean(r.live()) && (after && r.m.Changes.PlatformDelta == -1 || !after && r.m.Changes.PlatformDelta == 1) {
		return CheckAbsent(r.root, r.m.Changes.Platform)
	}
	root, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	members := map[string]bool{}
	treeRoots := map[string]bool{}
	var trees []string
	for _, f := range r.m.Changes.Files {
		want := f.Before
		if after {
			want = f.After
		}
		rel := filepath.FromSlash(f.Path)
		info, err := root.Lstat(rel)
		if want == nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("expected absent: %q", f.Path)
			}
			continue
		}
		if err != nil {
			return err
		}
		if reparse(info) || info.Mode() != want.Mode {
			return fmt.Errorf("type or permissions changed: %q", f.Path)
		}
		members[f.Path] = true
		if info.IsDir() {
			if f.Before == nil || f.After == nil {
				trees = append(trees, f.Path)
				treeRoots[f.Path] = true
			}
			continue
		}
		if info.Size() != want.Size {
			return fmt.Errorf("size changed: %q", f.Path)
		}
		sum, err := hashFile(dir, f.Path)
		if err != nil {
			return err
		}
		if sum != want.SHA256 {
			return fmt.Errorf("content changed: %q", f.Path)
		}
	}
	// A newly created or removed tree belongs to the operation in full.
	for _, name := range trees {
		if treeRoots[filepath.ToSlash(filepath.Dir(name))] {
			continue
		}
		err := fs.WalkDir(root.FS(), name, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !members[p] {
				return fmt.Errorf("unexpected child %q", p)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Record) live() string { return filepath.Join(r.root, "platforms", r.m.Changes.Platform) }

// VerifyBefore complements the platform revision for stat-only media.
func (r *Record) VerifyBefore() error {
	if err := r.matchBinding(r.root, false); err != nil {
		return err
	}
	if err := r.matchBinding(filepath.Join(r.root, filepath.FromSlash(r.m.Stage)), true); err != nil {
		return err
	}
	if err := r.matches(r.live(), false); err != nil {
		return fmt.Errorf("history input drift: %w", err)
	}
	return r.matches(filepath.Join(r.root, filepath.FromSlash(r.m.Stage), "platforms", r.m.Changes.Platform), true)
}

func (r *Record) Abort() error { return r.save(aborted) }

// Commit seals the publication while the original platform is still available.
func (r *Record) Commit() error {
	if err := r.matchBinding(r.root, true); err != nil {
		return err
	}
	if err := r.objectsOK(); err != nil {
		return err
	}
	if err := r.matches(r.live(), true); err != nil {
		return err
	}
	if r.MetadataOnly() {
		if err := r.checkContents(context.Background(), r.live(), true); err != nil {
			return err
		}
	}
	if r.m.Version == 3 {
		ctx := context.Background()
		if err := r.checkContents(ctx, r.live(), true); err != nil {
			return err
		}
		if err := r.verifyTemporary(ctx, filepath.Join(r.root, filepath.FromSlash(r.m.Backup)), false); err != nil {
			return fmt.Errorf("migration original: %w", err)
		}
	}
	return r.save(committed)
}

// SyncSwap flushes both directory entries after each rename where supported.
func (r *Record) SyncSwap(from, to string) error {
	return errors.Join(syncDir(filepath.Dir(from)), syncDir(filepath.Dir(to)))
}

func (r *Record) status() Status { return r.statusContext(context.Background()) }

func (r *Record) statusContext(ctx context.Context) Status {
	if ok, _ := pendingSwitch(r.root, r.m.Changes.ID); ok {
		p, err := recoverSwitch(ctx, r.root, r.m.Changes.ID, "", nil)
		s := Status{ID: r.m.Changes.ID, Platform: r.m.Changes.Platform, OperationID: r.m.Changes.ParentID, Created: r.m.Created, State: p.State, Stage: filepath.ToSlash(switchDir(r.m.Changes.ID)), StoredBytes: r.m.StoredBytes}
		if err != nil {
			s.State = "uncertain"
			s.Detail = err.Error()
		}
		return s
	}
	if r.MetadataOnly() {
		s, _, _ := r.metadataStatus(ctx)
		return s
	}
	s := r.basicStatus()
	if r.m.Version != 3 || s.State == "uncertain" || s.State == expired {
		return s
	}
	if (s.State == committed || s.State == aborted) && s.Stage != "" {
		s.State = "cleanup_pending"
		s.Detail = "migration stage remains after resolution"
	}
	if r.m.Phase == prepared || s.State == "cleanup_pending" {
		if err := r.verifyMigrationState(ctx, s); err != nil {
			s.State, s.Detail = "uncertain", err.Error()
		}
	}
	return s
}

func (r *Record) basicStatus() Status {
	m := r.m
	s := Status{ID: m.Changes.ID, OperationID: m.Changes.ParentID, Platform: m.Changes.Platform, State: m.Phase, Created: m.Created, StoredBytes: m.StoredBytes}
	uncertain := func(err error) Status { s.State = "uncertain"; s.Detail = err.Error(); return s }
	for name, dst := range map[string]*string{m.Backup: &s.Backup, m.Stage: &s.Stage} {
		if err := checkDir(r.root, name); err == nil {
			*dst = name
		} else if !errors.Is(err, fs.ErrNotExist) {
			return uncertain(err)
		}
	}
	if m.Phase == aborted || m.Phase == expired {
		return s
	}
	if err := r.objectsOK(); err != nil {
		return uncertain(err)
	}
	if m.Phase == committed {
		if !m.KeepBackup && s.Backup != "" {
			s.State = "cleanup_pending"
			s.Detail = "publication verified, temporary original still present"
		}
		return s
	}
	if m.Changes.PlatformDelta != 0 {
		return r.transitionStatus(s)
	}
	if err := checkDir(r.root, "platforms/"+m.Changes.Platform); err != nil {
		if errors.Is(err, fs.ErrNotExist) && s.Backup != "" {
			if err := r.matches(filepath.Join(r.root, filepath.FromSlash(s.Backup)), false); err != nil {
				return uncertain(err)
			}
			s.State = "recovery_required"
			s.Detail = "live platform missing, original retained"
			return s
		}
		return uncertain(err)
	}
	before := errors.Join(r.matches(r.live(), false), r.matchBinding(r.root, false))
	after := errors.Join(r.matches(r.live(), true), r.matchBinding(r.root, true))
	switch {
	case before == nil && after != nil && s.Backup == "":
		s.State = "unapplied"
	case after == nil && before != nil && s.Backup != "":
		// Matching external edits alone cannot prove a swap. Activation consumes
		// the staged platform and leaves the original until the commit is sealed.
		if err := checkDir(r.root, m.Stage+"/platforms/"+m.Changes.Platform); !errors.Is(err, fs.ErrNotExist) {
			return uncertain(fmt.Errorf("cannot confirm staged platform was moved"))
		}
		if err := r.matches(filepath.Join(r.root, filepath.FromSlash(s.Backup)), false); err != nil {
			return uncertain(fmt.Errorf("original does not match: %w", err))
		}
		s.State = "published_unfinalized"
	default:
		return uncertain(fmt.Errorf("cannot establish a unique live state (before: %v, after: %v)", before, after))
	}
	return s
}

func Inspect(root string) ([]Status, error) {
	rows, err := Reviews(context.Background(), root)
	if err != nil {
		return nil, err
	}
	out := make([]Status, len(rows))
	for i, row := range rows {
		out[i] = row.Status
	}
	return out, nil
}

// Reconcile is called under the writer lock. It changes only the phase in
// the journal, never the catalog or recovery files. A blank scope guards a
// writer whose target platform is unknown.
func Reconcile(ctx context.Context, root, platform string) error {
	if id, err := pendingID(root); err != nil {
		return err
	} else if id != "" {
		return fmt.Errorf("migration %s requires explicit recovery: catalog migrate --recover %s", id, id)
	}
	ids, err := recordIDs(root)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := load(root, id)
		if err != nil {
			return fmt.Errorf("cannot establish history scope for %s: %w", id, err)
		}
		if platform != "" && !strings.EqualFold(platform, r.m.Changes.Platform) {
			continue
		}
		if err := r.checkMigrationPending(); err != nil {
			return err
		}
		if r.m.Phase != prepared {
			// Scope the expensive verification of retained bytes to the
			// platform being changed, never to every platform on lock acquisition.
			if platform != "" && r.m.Phase == committed {
				if err := r.objectsOK(); err != nil {
					return fmt.Errorf("history %s uncertain: %w", id, err)
				}
			}
			continue
		}
		s := r.status()
		switch s.State {
		case "unapplied":
			err = r.Abort()
		case "published_unfinalized":
			err = r.Commit()
		default:
			return fmt.Errorf("history %s %s: %s (backup %q, stage %q)", id, s.State, s.Detail, s.Backup, s.Stage)
		}
		if err != nil {
			return fmt.Errorf("cannot finalize history %s: %w", id, err)
		}
	}
	return nil
}
