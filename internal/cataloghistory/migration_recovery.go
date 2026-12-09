package cataloghistory

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"rommeta/internal/catalogtxn"
)

// MigrationRecovery describes exactly one reviewed resolution of an interrupted
// schema change, including an inverse. Revision binds the diagnosis to the
// sealed manifest, the swap position, and the remaining recovery directories.
type MigrationRecovery struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	State    string `json:"state"`
	Action   string `json:"action"`
	Revision string `json:"revision"`
	Applied  bool   `json:"applied"`
}

// Only the recorded platform may be present in a stage. After publication its
// empty parent can still exist. Never recursively remove an unverified sibling.
func (r *Record) verifyStage(ctx context.Context, published bool, removeWith *os.Root) error {
	dir := filepath.Join(r.root, filepath.FromSlash(r.m.Stage))
	for _, part := range []string{"platforms", r.m.Changes.Platform} {
		files, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return nil
		}
		if len(files) != 1 || files[0].Name() != part {
			return fmt.Errorf("unexpected migration stage contents")
		}
		dir = filepath.Join(dir, part)
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || reparse(st) {
			return fmt.Errorf("unsafe migration stage")
		}
	}
	if published {
		return fmt.Errorf("staged migration has not been consumed")
	}
	if err := r.verifyTemporary(ctx, dir, true); err != nil {
		return err
	}
	if removeWith != nil {
		return removeWith.RemoveAll(filepath.Join(filepath.FromSlash(r.m.Stage), "platforms", r.m.Changes.Platform))
	}
	return nil
}

func (r *Record) verifyMigrationState(ctx context.Context, s Status) error {
	if err := CheckPlatformPath(r.root, s.Platform, s.State == "recovery_required"); err != nil {
		return err
	}
	published := s.State == "published_unfinalized" || s.State == "cleanup_pending" && r.m.Phase == committed
	if s.State == "recovery_required" {
		if err := CheckAbsent(r.root, s.Platform); err != nil {
			return err
		}
	} else if err := r.checkContents(ctx, r.live(), published); err != nil {
		return err
	}
	if s.Backup != "" {
		if !published && s.State != "recovery_required" {
			return fmt.Errorf("unexpected original for unactivated migration")
		}
		if err := r.verifyTemporary(ctx, filepath.Join(r.root, filepath.FromSlash(s.Backup)), false); err != nil {
			return fmt.Errorf("migration original: %w", err)
		}
	}
	if s.Stage != "" {
		if err := r.verifyStage(ctx, published, nil); err != nil {
			return fmt.Errorf("migration stage: %w", err)
		}
	}
	return nil
}

// RecoverMigration is read-only when refresh is nil. Its caller holds
// the catalog-wide writer lock for the entire apply, including index refresh.
func RecoverMigration(ctx context.Context, root, id, revision string, refresh func(platform string) error) (MigrationRecovery, error) {
	p := MigrationRecovery{ID: id}
	if ok, err := pendingSwitch(root, id); err != nil {
		return p, err
	} else if ok {
		return recoverSwitch(ctx, root, id, revision, refresh)
	}
	ids, err := recordIDs(root)
	if err != nil {
		return p, err
	}
	var r *Record
	for _, other := range ids {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		rec, err := load(root, other)
		if err != nil {
			return p, err
		}
		if other == id {
			r = rec
		} else if rec.m.Phase == prepared {
			return p, fmt.Errorf("conflicting prepared history %s", other)
		}
	}
	if r != nil && r.MetadataOnly() {
		return r.recoverMetadata(ctx, revision, refresh)
	}
	if r == nil || r.m.Version != 3 {
		return p, fmt.Errorf("expected a migration transaction")
	}
	s := r.statusContext(ctx)
	if err := ctx.Err(); err != nil {
		return p, err
	}
	p.Platform, p.State = s.Platform, s.State
	switch s.State {
	case "unapplied":
		p.Action = "abort"
	case "recovery_required":
		p.Action = "restore"
	case "published_unfinalized":
		p.Action = "finalize"
	case "cleanup_pending":
		p.Action = "cleanup"
	default:
		return p, fmt.Errorf("cannot safely recover migration %s (%s): %s", id, s.State, s.Detail)
	}
	p.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(r.Revision()+"\x00"+s.State+"\x00"+s.Backup+"\x00"+s.Stage)))
	if refresh == nil {
		return p, nil
	}
	if revision != p.Revision {
		return p, fmt.Errorf("stale migration recovery preview for %s", id)
	}
	base, err := checkedRoot(root)
	if err != nil {
		return p, err
	}
	defer base.Close()
	live := filepath.Join("platforms", s.Platform)
	backup := filepath.FromSlash(s.Backup)
	if p.Action == "restore" {
		if err := CheckAbsent(root, s.Platform); err != nil {
			return p, err
		}
		if err := base.Rename(backup, live); err != nil {
			return p, err
		}
		if err := r.SyncSwap(filepath.Join(root, backup), r.live()); err != nil {
			return p, err
		}
		if err := r.checkContents(context.Background(), r.live(), false); err != nil {
			return p, err
		}
	}
	switch p.Action {
	case "abort", "restore":
		err = r.Abort()
	case "finalize":
		// If the process died between rename and fsync, seal only after
		// flushing both parents still present.
		err = syncDir(filepath.Dir(r.live()))
		if err == nil && s.Stage != "" {
			err = syncDir(filepath.Join(root, filepath.FromSlash(s.Stage), "platforms"))
			if errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
		if err == nil {
			err = r.Commit()
		}
	}
	if err != nil {
		return p, err
	}
	p.Applied = true
	if r.m.Phase == committed {
		// Keep cleanup outstanding until index maintenance succeeds. A second
		// process interruption can then retry this step from cleanup_pending.
		if err := refresh(s.Platform); err != nil {
			return p, fmt.Errorf("migration committed; refresh pending: %w", err)
		}
	}
	// A crash from here on can only leave verified cleanup work. Explicitly
	// retained backups are never consumed after publication.
	if r.m.Phase == committed && !r.m.KeepBackup && backup != "" {
		if err := r.verifyTemporary(ctx, filepath.Join(root, backup), false); err != nil {
			return p, err
		}
		if err := base.RemoveAll(backup); err != nil {
			return p, fmt.Errorf("migration committed; cleanup pending: %w", err)
		}
	}
	if s.Stage != "" {
		if err := r.verifyStage(ctx, r.m.Phase == committed, base); err != nil {
			return p, err
		}
		// Removing these parents non-recursively preserves any unrelated
		// entries which appeared while verifying the staged platform.
		stage := filepath.FromSlash(s.Stage)
		for _, name := range []string{filepath.Join(stage, "platforms"), stage} {
			if err := base.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return p, fmt.Errorf("migration resolved; cleanup pending: %w", err)
			}
		}
	}
	return p, nil
}

// Test only the manifest and recovery paths here. Rehashing the full history
// of every platform on ordinary lock acquisition would defeat scoped checks.
func (r *Record) checkMigrationPending() error {
	m := r.m
	if m.Version < 3 || m.Phase == expired {
		return nil
	}
	required := fmt.Errorf("migration %s requires explicit recovery: catalog migrate --recover %s", m.Changes.ID, m.Changes.ID)
	if r.MetadataOnly() {
		if marker, err := pendingID(r.root); err != nil {
			return err
		} else if marker == m.Changes.ID {
			return required
		}
	}
	if m.Phase == prepared {
		return required
	}
	for _, rel := range []string{m.Stage, m.Backup} {
		if rel == "" || rel == m.Backup && (m.KeepBackup || m.Phase != committed) {
			continue
		}
		if err := checkDir(r.root, rel); err == nil {
			return required
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// The live tree may have refreshed derived files after publication. An
// original or staged tree must still match *every* byte, timestamp and name
// before it can be restored or discarded.
func (r *Record) verifyTemporary(ctx context.Context, dir string, after bool) error {
	base, err := checkedRoot(dir)
	if err != nil {
		return err
	}
	defer base.Close()
	tree, err := catalogtxn.InspectPayload(ctx, dir)
	if err != nil {
		return err
	}
	rev, content := r.m.Changes.ExpectedRevision, r.m.BeforeContent
	if after {
		rev, content = r.m.AfterRevision, r.m.AfterContent
	}
	if tree.Revision != rev || tree.ContentDigest() != content {
		return fmt.Errorf("temporary migration tree changed")
	}
	return nil
}
