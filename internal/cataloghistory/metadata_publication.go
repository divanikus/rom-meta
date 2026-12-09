package cataloghistory

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogtxn"
)

const pendingPath = ".rommeta/migration-pending"

func pendingID(root string) (string, error) {
	f, err := openRegular(root, pendingPath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 129))
	if err != nil {
		return "", err
	}
	if !recordName.Match(b) {
		return "", fmt.Errorf("invalid migration marker")
	}
	return string(b), nil
}

func (r *Record) beginMetadata() error {
	base, err := checkedRoot(r.root)
	if err != nil {
		return err
	}
	defer base.Close()
	if id, err := pendingID(r.root); err != nil {
		return err
	} else if id != "" {
		return fmt.Errorf("migration %s already pending", id)
	}
	tmp, _, err := stageBytes(base, ".rommeta", "pending-", strings.NewReader(r.m.Changes.ID))
	if err != nil {
		return err
	}
	defer base.Remove(tmp)
	if err = base.Rename(tmp, filepath.FromSlash(pendingPath)); err != nil {
		return err
	}
	return syncDir(filepath.Join(r.root, ".rommeta"))
}

func (r *Record) stagedPlatform() string {
	return filepath.Join(r.root, filepath.FromSlash(r.m.Stage), "platforms", r.m.Changes.Platform)
}

// Each successful atomic replacement consumes one staged document. A valid
// prefix has exactly one explanation: the live bytes match After and the
// staged path has gone. Unchanged paths are covered by both endpoint hashes.
func (r *Record) metadataPosition(ctx context.Context, cleanup bool) (int, string, error) {
	c := r.m.Changes
	if err := CheckPlatformPath(r.root, c.Platform, false); err != nil {
		return 0, "", err
	}
	live, err := catalogtxn.InspectMetadata(ctx, r.live())
	if err != nil {
		return 0, "", err
	}
	if err = CheckMigrationNames(r.live(), live, c.Actions[0].Inputs); err != nil {
		return 0, "", err
	}
	before, err := live.WithMetadataStates(c.Files, false)
	if err != nil {
		return 0, "", err
	}
	after, err := live.WithMetadataStates(c.Files, true)
	if err != nil {
		return 0, "", err
	}
	if before.ContentDigest() != r.m.BeforeContent || after.ContentDigest() != r.m.AfterContent {
		return 0, "", fmt.Errorf("unexpected platform metadata")
	}
	count := 0
	for i, f := range c.Files {
		now, _ := live.Lookup(f.Path)
		if samePayload(&now, f.After) {
			if count != i {
				return 0, "", fmt.Errorf("unordered migration changes")
			}
			count++
		}
	}
	marker, err := pendingID(r.root)
	if err != nil {
		return 0, "", err
	}
	if marker != "" && marker != c.ID || count > 0 && marker == "" && r.Prepared() {
		return 0, "", fmt.Errorf("missing or conflicting migration marker")
	}
	if r.Committed() && count != len(c.Files) || r.m.Phase == aborted && count != 0 {
		return 0, "", fmt.Errorf("resolved migration no longer matches its endpoint")
	}
	if err = r.checkMetadataStage(ctx, after, count, cleanup); err != nil {
		return 0, "", err
	}
	evidence := fmt.Sprintf("%s/%d/%s/%s", r.Revision(), count, marker, live.Revision)
	return count, fmt.Sprintf("%x", sha256.Sum256([]byte(evidence))), nil
}

// Check the entire private stage, including unexpected non-document files.
// During cleanup a prior crash can already have removed a verified subset.
func (r *Record) checkMetadataStage(ctx context.Context, after catalogtxn.Tree, count int, remove bool) error {
	dir := filepath.Join(r.root, filepath.FromSlash(r.m.Stage))
	base, err := checkedRoot(dir)
	if errors.Is(err, fs.ErrNotExist) && !r.Prepared() {
		return nil
	}
	if err != nil {
		return err
	}
	defer base.Close()
	prefix := "platforms/" + r.m.Changes.Platform
	expected := map[string]catalogtxn.State{}
	root, _ := after.Lookup(".")
	expected[prefix] = root
	for _, path := range after.MetadataPaths() {
		st, _ := after.Lookup(path)
		expected[prefix+"/"+path] = st
	}
	for _, f := range r.m.Changes.Files[:count] {
		delete(expected, prefix+"/"+f.Path)
	}
	var paths []string
	err = fs.WalkDir(base.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if reparse(info) {
			return fmt.Errorf("unsafe migration stage member")
		}
		if path == "platforms" && info.IsDir() {
			paths = append(paths, path)
			return nil
		}
		want, ok := expected[path]
		if !ok || want.Mode != info.Mode() {
			return fmt.Errorf("unexpected staged member %q", path)
		}
		if !info.IsDir() {
			digest, err := hashFile(dir, path)
			if err != nil {
				return err
			}
			if info.Size() != want.Size || digest != want.SHA256 {
				return fmt.Errorf("staged metadata changed: %q", path)
			}
		}
		delete(expected, path)
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return err
	}
	if r.Prepared() && len(expected) != 0 {
		return fmt.Errorf("missing staged metadata")
	}
	if remove {
		if r.Prepared() {
			return fmt.Errorf("cannot remove a prepared migration")
		}
		for _, rel := range slices.Backward(paths) {
			if err = base.Remove(filepath.FromSlash(rel)); err != nil {
				return err
			}
		}
		if err = base.Close(); err != nil {
			return err
		}
		if err = os.Remove(dir); err != nil {
			return err
		}
		return syncDir(filepath.Dir(dir))
	}
	return nil
}

func (r *Record) metadataStatus(ctx context.Context) (Status, int, string) {
	m := r.m
	s := Status{ID: m.Changes.ID, OperationID: m.Changes.ParentID, Platform: m.Changes.Platform, State: m.Phase, Created: m.Created, StoredBytes: m.StoredBytes}
	fail := func(err error) (Status, int, string) { s.State = "uncertain"; s.Detail = err.Error(); return s, 0, "" }
	if m.Phase == expired {
		return s, 0, ""
	}
	if m.Phase != aborted {
		if err := r.objectsOK(); err != nil {
			return fail(err)
		}
	}
	if err := checkDir(r.root, m.Stage); err == nil {
		s.Stage = m.Stage
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fail(err)
	}
	owner, err := pendingID(r.root)
	if err != nil {
		return fail(err)
	}
	if !r.Prepared() && s.Stage == "" && owner != s.ID {
		return s, 0, ""
	}
	n, revision, err := r.metadataPosition(ctx, false)
	if err != nil {
		return fail(err)
	}
	switch {
	case !r.Prepared():
		s.State = "cleanup_pending"
	case n == 0:
		s.State = "unapplied"
	case n == len(m.Changes.Files):
		s.State = "published_unfinalized"
	default:
		s.State = "partially_published"
	}
	return s, n, revision
}

// Include both sides of every replacement, even a prefix already consumed
// by an interrupted writer. No additional paths may join this transaction.
func (r *Record) publicationBarrier() (*metadataFlush, error) {
	live, stage := r.live(), r.stagedPlatform()
	dirs := []string{live, stage}
	seen := map[string]bool{".": true}
	for _, f := range r.m.Changes.Files {
		parent := filepath.Dir(filepath.FromSlash(f.Path))
		if !seen[parent] {
			dirs = append(dirs, filepath.Join(live, parent), filepath.Join(stage, parent))
			seen[parent] = true
		}
	}
	return metadataBarrier(r.root, dirs...)
}

// A rename is atomic within the catalog volume. Do not copy, unlink or
// overwrite a destination whose ownership or original bytes have changed.
func (r *Record) publishRemaining(ctx context.Context, start int) error {
	barrier, err := r.publicationBarrier()
	if err != nil {
		return err
	}
	if barrier != nil {
		defer barrier.Close()
	}
	return r.publishDocuments(ctx, start, barrier)
}

func (r *Record) publishDocuments(ctx context.Context, start int, barrier *metadataFlush) error {
	base, err := checkedRoot(r.root)
	if err != nil {
		return err
	}
	defer base.Close()
	prefix := filepath.Join("platforms", r.m.Changes.Platform)
	for i, f := range r.m.Changes.Files {
		if err = ctx.Err(); err != nil {
			return err
		}
		dst := filepath.Join(prefix, filepath.FromSlash(f.Path))
		src := filepath.Join(filepath.FromSlash(r.m.Stage), dst)
		if i >= start {
			for _, side := range []struct {
				dir   string
				state *catalogtxn.State
			}{{r.live(), f.Before}, {r.stagedPlatform(), f.After}} {
				sum, e := hashFile(side.dir, f.Path)
				if e != nil {
					return e
				}
				st, e := os.Lstat(filepath.Join(side.dir, filepath.FromSlash(f.Path)))
				if e != nil || st.Mode() != side.state.Mode || st.Size() != side.state.Size || sum != side.state.SHA256 {
					return fmt.Errorf("changed migration document %q", f.Path)
				}
			}
			if err = base.Rename(src, dst); err != nil {
				return err
			}
		}
		// Also flush a prefix left by a crash immediately after Rename.
		if barrier == nil {
			if err = r.SyncSwap(filepath.Join(r.root, src), filepath.Join(r.root, dst)); err != nil {
				return err
			}
		}
	}
	// The journal and marker are already durable. Never seal the result
	// unless all document renames have also crossed the storage barrier.
	if barrier != nil {
		if err := barrier.Sync(); err != nil {
			return fmt.Errorf("sync published migration: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.Commit()
}

func (r *Record) finishMetadata(ctx context.Context, refresh func() error) error {
	if r.Committed() {
		if err := refresh(); err != nil {
			return fmt.Errorf("migration committed; refresh pending: %w", err)
		}
	}
	if _, _, err := r.metadataPosition(ctx, true); err != nil {
		return err
	}
	marker, err := pendingID(r.root)
	if err != nil {
		return err
	}
	if marker == "" {
		return nil
	}
	if marker != r.m.Changes.ID {
		return fmt.Errorf("foreign migration marker")
	}
	if err := os.Remove(filepath.Join(r.root, filepath.FromSlash(pendingPath))); err != nil {
		return err
	}
	return syncDir(filepath.Join(r.root, ".rommeta"))
}

func (r *Record) PublishMetadata(ctx context.Context, refresh func() error) error {
	if !r.MetadataOnly() || !r.Prepared() {
		return fmt.Errorf("expected a prepared metadata migration")
	}
	n, _, err := r.metadataPosition(ctx, false)
	if err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("metadata migration already started")
	}
	if err = r.objectsOK(); err != nil {
		return err
	}
	current, err := load(r.root, r.m.Changes.ID)
	if err != nil {
		return err
	}
	if current.Revision() != r.Revision() {
		return fmt.Errorf("prepared migration changed")
	}
	if err = r.beginMetadata(); err != nil {
		return err
	}
	if err = r.publishRemaining(ctx, 0); err != nil {
		return err
	}
	return r.finishMetadata(ctx, refresh)
}

func (r *Record) recoverMetadata(ctx context.Context, revision string, refresh func(string) error) (MigrationRecovery, error) {
	s, n, token := r.metadataStatus(ctx)
	p := MigrationRecovery{ID: s.ID, Platform: s.Platform, State: s.State, Revision: token}
	switch s.State {
	case "unapplied":
		p.Action = "abort"
	case "partially_published":
		p.Action = "resume"
	case "published_unfinalized":
		p.Action = "finalize"
	case "cleanup_pending":
		p.Action = "cleanup"
	default:
		return p, fmt.Errorf("cannot recover migration %s (%s): %s", p.ID, p.State, s.Detail)
	}
	if refresh == nil {
		return p, nil
	}
	if revision == "" || revision != token {
		return p, fmt.Errorf("stale migration recovery preview for %s", p.ID)
	}
	var err error
	switch p.Action {
	case "abort":
		err = r.Abort()
	case "resume", "finalize":
		err = r.publishRemaining(ctx, n)
	}
	if err != nil {
		return p, err
	}
	p.Applied = true
	return p, r.finishMetadata(ctx, func() error { return refresh(p.Platform) })
}

// IsMetadataMigration selects the multi-document publication lease.
func IsMetadataMigration(root, id string) (bool, error) {
	if ok, err := pendingSwitch(root, id); err != nil || ok {
		return ok, err
	}
	r, err := load(root, id)
	if err != nil {
		return false, err
	}
	return r.MetadataOnly(), nil
}
