package catalogfold

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogchanges"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/exporter"
)

// A preview has no writer lock and must not change the catalog or its indexes.
// Copy the affected physical bundles into process-private scratch space. All
// unrelated incoming references are read from the live platform.
func previewCards(ctx context.Context, live, stage string, cards []string, scope cardScope) error {
	packed, err := catalogfs.PlatformLayout(live)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(stage, 0700); err != nil {
		return err
	}
	if packed {
		if err := os.WriteFile(filepath.Join(stage, catalogfs.Marker), []byte(catalogfs.MarkerContent), 0600); err != nil {
			return err
		}
	}
	for _, card := range cards {
		src := filepath.Join(live, card)
		if _, err := os.Lstat(src); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		err := filepath.WalkDir(src, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			rel, err := filepath.Rel(live, name)
			if err != nil {
				return err
			}
			dst := filepath.Join(stage, rel)
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.IsDir() {
				if err := os.Mkdir(dst, 0700); err != nil {
					return err
				}
				return os.Chmod(dst, info.Mode().Perm())
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("unsupported card file %q", rel)
			}
			if !scope.include(filepath.ToSlash(rel)) {
				return nil
			}
			in, err := os.Open(name)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, in)
			if closeErr := out.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
			return os.Chmod(dst, info.Mode().Perm())
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func PreviewReverse(ctx context.Context, root, id string) (HistoryEntry, error) {
	e, r, err := historyTarget(ctx, root, id)
	if err != nil || !e.Eligible {
		return e, err
	}
	tmp, err := os.MkdirTemp("", "rommeta-history-preview-")
	if err != nil {
		return HistoryEntry{}, err
	}
	defer os.RemoveAll(tmp)
	live := filepath.Join(root, "platforms", e.Platform)
	stage := filepath.Join(tmp, "platforms", e.Platform)
	beforeSchema, schema := r.Changes().InverseSchemas()
	if r.Changes().PlatformDelta != 0 {
		err = os.MkdirAll(stage, 0755)
	} else if r.MetadataOnly() {
		var tree catalogtxn.Tree
		tree, err = catalogtxn.InspectMetadata(ctx, live)
		if err == nil {
			err = copyMetadata(ctx, live, stage, tree)
		}
	} else if schema == 2 && beforeSchema == 0 && r.Changes().PlatformDelta == 0 {
		scope := inverseScope(r.Changes())
		err = copyMutationTree(ctx, live, stage, scope)
	} else if schema == 2 || beforeSchema != 0 {
		// Native validation needs unaffected cards and incoming disc links.
		err = copyMutationTree(ctx, live, stage)
	} else if err = previewCards(ctx, live, stage, e.Cards, inverseScope(r.Changes())); err == nil {
		for _, f := range r.Changes().Files {
			if !cataloghistory.PlatformFile(f.Path) || f.After == nil {
				continue
			}
			raw, e := os.ReadFile(filepath.Join(live, f.Path))
			if e != nil {
				return HistoryEntry{}, e
			}
			if err = os.WriteFile(filepath.Join(stage, f.Path), raw, f.After.Mode.Perm()); err != nil {
				return HistoryEntry{}, err
			}
			if err = os.Chmod(filepath.Join(stage, f.Path), f.After.Mode.Perm()); err != nil {
				return HistoryEntry{}, err
			}
		}
	}
	if err == nil {
		if r.Changes().PlatformDelta != 1 {
			err = r.Restore(ctx, stage)
		}
		if err == nil {
			err = r.RestoreBinding(tmp)
		}
		if err == nil {
			err = validateBindingCards(tmp, r.Changes().Binding, e.Cards)
		}
	}
	if err == nil {
		tx := platformTransaction{ctx: ctx, originalPath: live, stagePath: stage, history: true, full: true,
			changes: catalogtxn.ChangeSet{BeforeSchema: beforeSchema, CatalogSchema: schema, PlatformDelta: -r.Changes().PlatformDelta, Actions: []catalogtxn.Action{{Kind: e.Action, Inputs: e.Cards, Targets: e.Cards}}, Reverses: id}}
		tx.inverseNativeKind, err = r.NativeEditKind()
		if err == nil {
			err = tx.checkSchemas(r.Changes().Files)
		}
	}
	if err == nil && schema != 2 && beforeSchema == 0 {
		err = validateMutation(ctx, stage, e.Cards, live, -r.Changes().PlatformDelta)
	}
	if err == nil {
		err = r.Recheck(ctx)
	}
	if err != nil {
		e.Hold = strings.ReplaceAll(err.Error(), stage, e.Platform)
		e.Eligible = false
		return e, ctx.Err()
	}
	e.Revision = r.Revision()
	return e, nil
}

// ApplyReverse always records its own inverse. The predecessor ID and direction
// are part of the approval, so a duplicate request cannot turn undo into redo.
func ApplyReverse(ctx context.Context, root, id, action, revision, origin string, keepBackup bool) (ReverseResult, error) {
	result := ReverseResult{Reverses: id, Action: action}
	if id == "" || revision == "" || action != "undo" && action != "redo" || origin != "cli" && origin != "web" {
		return result, fmt.Errorf("a preview revision, transaction, action and origin are required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return result, err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return result, fmt.Errorf("catalog root unavailable")
	}
	migration, err := cataloghistory.IsMigration(abs, id)
	if err != nil {
		return result, err
	}
	lock := catalogedit.Lock
	if migration {
		lock = catalogedit.LockMigration
	}
	release, err := lock(abs)
	if err != nil {
		return result, err
	}
	defer release()
	e, r, err := historyTarget(ctx, abs, id)
	if err != nil {
		return result, err
	}
	result.Platform = e.Platform
	if !e.Eligible {
		return result, fmt.Errorf("%s", e.Hold)
	}
	if e.Action != action || r.Revision() != revision || migration != (e.BeforeSchema != 0) {
		return result, fmt.Errorf("stale or mismatched %s preview for %s", action, id)
	}
	var tx *platformTransaction
	if r.MetadataOnly() {
		if keepBackup {
			return result, fmt.Errorf("--keep-backup is unavailable for metadata-only inverses; history retains the original documents")
		}
		var needed int64
		for _, f := range r.Changes().Files {
			needed += f.Before.Size + f.After.Size
		}
		if err = checkMigrationSpace(filepath.Join(abs, ".rommeta"), needed, migrationFreeBytes); err != nil {
			return result, err
		}
		tx, err = stageMetadata(ctx, abs, e.Platform, origin)
	} else {
		var scope cardScope
		if r.Changes().PlatformDelta == 1 {
			scope = cardScope{"*": true, "/remove": true}
		}
		if !keepBackup && !migration && r.Changes().PlatformDelta == 0 {
			scope = inverseScope(r.Changes())
		}
		tx, err = stageMutation(ctx, abs, e.Platform, origin, r.Changes().PlatformDelta == -1, true, false, scope)
	}
	if err != nil {
		return result, err
	}
	defer tx.abort()
	tx.history = true
	tx.changes.BeforeSchema, tx.changes.CatalogSchema = r.Changes().InverseSchemas()
	tx.inverseNativeKind, err = r.NativeEditKind()
	if err != nil {
		return result, err
	}
	tx.changes.Reverses = id
	tx.changes.PlatformDelta = -r.Changes().PlatformDelta
	tx.changes.Actions = []catalogtxn.Action{{Kind: action, Inputs: e.Cards, Targets: e.Cards}}
	if r.Changes().PlatformDelta != 1 {
		if err := r.Restore(ctx, tx.stagePath); err != nil {
			return result, err
		}
	}
	if b := r.Changes().Binding; b != nil {
		if err := r.RestoreBinding(tx.stageRoot); err != nil {
			return result, err
		}
		if err := validateBindingCards(tx.stageRoot, b, e.Cards); err != nil {
			return result, err
		}
		tx.changes.Binding, err = cataloghistory.BindingChange(abs, tx.stageRoot, b.Path)
		if err != nil {
			return result, err
		}
	}
	if tx.changes.CatalogSchema != 2 && tx.changes.BeforeSchema == 0 {
		if err := validateMutation(ctx, tx.stagePath, e.Cards, tx.originalPath, tx.changes.PlatformDelta); err != nil {
			return result, fmt.Errorf("invalid %s result: %w", action, err)
		}
	}
	tx.verifyReverse = func() error {
		if err := r.Recheck(ctx); err != nil {
			return err
		}
		return r.VerifyInverse(tx.changes)
	}
	if r.MetadataOnly() {
		err = tx.commitMetadata()
		if tx.record != nil {
			result.ID = tx.changes.ID
		}
		result.Published = tx.published
		return result, err
	}
	batch := catalogchanges.Begin(exporter.RefreshPlatformIndex)
	err = tx.commit(keepBackup)
	if tx.published {
		result.ID, result.Published, result.Backup = tx.changes.ID, true, tx.backupPath
	} else if err == nil {
		err = fmt.Errorf("no inverse changes for %s", id)
	}
	return result, errors.Join(err, batch.Finish())
}
