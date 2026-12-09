package catalogfold

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogchanges"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/exporter"
)

// Materialize only the metadata projection. A directory swap would remove
// unrepresented files, so never pass this stage to the swap implementation.
func copyMetadata(ctx context.Context, live, stage string, tree catalogtxn.Tree) error {
	info, ok := tree.Lookup(".")
	if !ok || !tree.IsMetadata() {
		return fmt.Errorf("expected a metadata tree")
	}
	if err := os.MkdirAll(stage, 0700); err != nil {
		return err
	}
	if err := os.Chmod(stage, info.Mode); err != nil {
		return err
	}
	src, err := os.OpenRoot(live)
	if err != nil {
		return err
	}
	defer src.Close()
	for _, name := range tree.MetadataPaths() {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := filepath.FromSlash(name)
		target := filepath.Join(stage, rel)
		st, _ := tree.Lookup(name)
		if st.Mode.IsDir() {
			if err := os.Mkdir(target, 0700); err != nil {
				return err
			}
			if err := os.Chmod(target, st.Mode); err != nil {
				return err
			}
			continue
		}
		if err := copyDocument(src, rel, target, st); err != nil {
			return err
		}
	}
	return nil
}

func copyDocument(src *os.Root, rel, target string, st catalogtxn.State) error {
	f, err := src.Open(rel)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != st.Size {
		return fmt.Errorf("changed migration input %q", rel)
	}
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, f)
	if err == nil {
		err = dst.Chmod(st.Mode.Perm())
	}
	return errors.Join(err, dst.Close())
}

func stageMetadata(ctx context.Context, base, platform, origin string) (*platformTransaction, error) {
	live := filepath.Join(base, "platforms", platform)
	if err := cataloghistory.CheckPlatformPath(base, platform, false); err != nil {
		return nil, err
	}
	before, err := catalogtxn.InspectMetadata(ctx, live)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(filepath.Join(base, ".rommeta"), "fold-")
	if err != nil {
		return nil, err
	}
	t := &platformTransaction{ctx: ctx, history: true, before: before, root: stage, stageRoot: stage, originalPath: live, stagePath: filepath.Join(stage, "platforms", platform), changes: catalogtxn.ChangeSet{ID: catalogtxn.NewID(), ParentID: catalogtxn.NewID(), Origin: origin, Platform: platform, ExpectedRevision: before.Revision}}
	if err := copyMetadata(ctx, live, t.stagePath, before); err != nil {
		t.abort()
		return nil, err
	}
	return t, nil
}

func refreshMetadata(root, platform string) error {
	batch := catalogchanges.Begin(exporter.RefreshPlatformIndex)
	return errors.Join(catalogchanges.Touch(filepath.Join(root, "platforms", platform)), batch.Finish())
}

// Keep recovery evidence after Prepare even if activation, index maintenance
// or cleanup fails. Never let a deferred abort consume a pending stage.
func (tx *platformTransaction) commitMetadata() error {
	base := filepath.Dir(filepath.Dir(tx.originalPath))
	if !tx.before.IsMetadata() || tx.changes.BeforeSchema == 0 {
		return fmt.Errorf("invalid metadata transaction")
	}
	staged, err := catalogtxn.InspectMetadata(tx.ctx, tx.stagePath)
	if err != nil {
		return err
	}
	tx.changes.Files = tx.before.Diff(staged)
	check := func() error {
		actual, err := catalogtxn.InspectMetadata(tx.ctx, tx.originalPath)
		if err != nil {
			return err
		}
		if actual.Revision != tx.before.Revision {
			return fmt.Errorf("platform metadata changed during apply")
		}
		return tx.verifyReverse()
	}
	if err := check(); err != nil {
		return err
	}
	if err := tx.checkSchemas(tx.changes.Files); err != nil {
		return err
	}
	unlock, err := catalogaccess.Exclusive(base)
	if err != nil {
		return err
	}
	defer unlock()
	tx.record, err = cataloghistory.Prepare(tx.ctx, base, tx.stageRoot, "", false, tx.changes, tx.before, staged)
	if err != nil {
		return fmt.Errorf("recording required, no publication: %w", err)
	}
	tx.preserveStage = true
	if err = check(); err == nil {
		err = tx.record.PublishMetadata(tx.ctx, func() error {
			return refreshMetadata(base, tx.changes.Platform)
		})
	}
	tx.published = tx.record.Committed()
	if err != nil {
		return fmt.Errorf("metadata migration %s interrupted, inspect catalog migrate --recover %s: %w", tx.changes.ID, tx.changes.ID, err)
	}
	return nil
}
