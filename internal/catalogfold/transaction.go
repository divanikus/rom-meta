package catalogfold

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/dat"
)

type platformTransaction struct {
	scope             cardScope
	ctx               context.Context
	history           bool
	full              bool
	record            *cataloghistory.Record
	preserveStage     bool
	verifyReverse     func() error
	inverseNativeKind string
	// Per-transaction seams exercise rename, finalization and cleanup failures.
	rename         func(string, string) error
	removeOriginal func(string) error
	before         catalogtxn.Tree
	changes        catalogtxn.ChangeSet
	published      bool
	root           string
	originalPath   string
	previewRoot    string
	stageRoot      string
	stagePath      string
	backupPath     string
}

func startPlatformTransaction(ctx context.Context, root, platform, origin, parentID string) (*platformTransaction, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := cataloghistory.Reconcile(ctx, root, platform); err != nil {
		return nil, err
	}
	originalPath := filepath.Join(root, "platforms", platform)
	before, err := catalogtxn.Inspect(ctx, originalPath)
	if err != nil {
		return nil, err
	}
	runtimePath := filepath.Join(root, ".rommeta")
	if err := catalogfs.MkdirAll(runtimePath, 0o755); err != nil {
		return nil, err
	}
	stageRoot, err := os.MkdirTemp(runtimePath, "fold-")
	if err != nil {
		return nil, err
	}
	transaction := &platformTransaction{
		ctx:            ctx,
		rename:         renameFoldDirectory,
		removeOriginal: catalogfs.RemoveAll,
		before:         before,
		changes: catalogtxn.ChangeSet{
			ID: catalogtxn.NewID(), ParentID: parentID, Origin: origin,
			Platform: platform, ExpectedRevision: before.Revision,
		},
		root:         stageRoot,
		originalPath: originalPath,
		stageRoot:    stageRoot,
		stagePath:    filepath.Join(stageRoot, "platforms", platform),
	}
	if err := clonePlatformForFoldContext(ctx, originalPath, transaction.stagePath); err != nil {
		transaction.abort()
		return nil, err
	}
	return transaction, nil
}

func (transaction *platformTransaction) commit(keepBackup bool) error {
	if transaction.before.IsMetadata() {
		return fmt.Errorf("cannot swap a metadata-only stage")
	}
	// Compute the physical delta before the final live check. Only a
	// complete stage can replace the whole platform.
	inspect := catalogtxn.Inspect
	if transaction.full {
		inspect = catalogtxn.InspectPayload
	}
	staged, err := inspect(transaction.ctx, transaction.stagePath)
	if err != nil {
		return err
	}
	transaction.changes.Files = transaction.before.Diff(staged)
	if err = transaction.checkScope(transaction.changes.Files); err != nil {
		return err
	}
	if transaction.scope != nil && keepBackup && transaction.changes.PlatformDelta == 0 {
		return fmt.Errorf("cannot retain a sparse platform as a full backup")
	}
	if err := transaction.checkCurrent(); err != nil {
		return err
	}
	if err := transaction.ctx.Err(); err != nil {
		return err
	}
	if len(transaction.changes.Files) == 0 {
		return nil
	}
	if err := transaction.checkSchemas(transaction.changes.Files); err != nil {
		return err
	}
	backupPath, err := reserveFoldBackupPath(transaction.originalPath)
	if err != nil {
		return err
	}
	if transaction.history {
		base := filepath.Dir(filepath.Dir(transaction.originalPath))
		transaction.record, err = cataloghistory.Prepare(transaction.ctx, base, transaction.stageRoot, backupPath, keepBackup, transaction.changes, transaction.before, staged)
		if err != nil {
			return fmt.Errorf("recording required, no publication: %w", err)
		}
		if err := transaction.record.VerifyBefore(); err != nil {
			return transaction.cancelRecord(err)
		}
		if transaction.verifyReverse != nil {
			if err := transaction.verifyReverse(); err != nil {
				return transaction.cancelRecord(err)
			}
		}
		if transaction.changes.BeforeSchema != 0 {
			// Recheck the clone as well as the live platform. Validation, preimage
			// capture and predecessor verification may all have taken time.
			current, err := catalogtxn.InspectPayload(transaction.ctx, transaction.stagePath)
			if err != nil {
				return transaction.cancelRecord(err)
			}
			if current.Revision != staged.Revision {
				return transaction.cancelRecord(fmt.Errorf("migration stage changed before publication"))
			}
		}
		// Capturing large preimages may have taken time. Reject unrelated live
		// edits since staging, even if they were outside the selected folders.
		if err := transaction.checkCurrent(); err != nil {
			return transaction.cancelRecord(err)
		}
	} else if transaction.changes.CatalogSchema == 2 {
		// Checking the entire v2 graph can take time even without a journal.
		if err := transaction.checkCurrent(); err != nil {
			return err
		}
	}
	// Once the first rename starts, finish activation or restoration even if cancelled.
	if err := transaction.ctx.Err(); err != nil {
		return transaction.cancelRecord(err)
	}
	if transaction.changes.PlatformDelta != 0 {
		return transaction.activateTransition(backupPath, keepBackup)
	}
	if transaction.scope != nil {
		return transaction.publishFiles()
	}
	return transaction.activate(backupPath, keepBackup)
}

func (tx *platformTransaction) cancelRecord(cause error) error {
	if tx.record != nil {
		if err := tx.record.Abort(); err != nil {
			return errors.Join(cause, fmt.Errorf("record %s could not be marked aborted: %w", tx.changes.ID, err))
		}
	}
	return cause
}

func (tx *platformTransaction) activate(backupPath string, keepBackup bool) error {
	if err := tx.rename(tx.originalPath, backupPath); err != nil {
		return tx.cancelRecord(err)
	}
	restore := func(cause error) error {
		if err := tx.rename(backupPath, tx.originalPath); err != nil {
			tx.preserveStage = true
			return fmt.Errorf("activate folded platform: %v; restore original from %s: %w (stage %s)", cause, backupPath, err, tx.stageRoot)
		}
		if tx.record != nil {
			if err := tx.record.SyncSwap(backupPath, tx.originalPath); err != nil {
				tx.preserveStage = true
				return errors.Join(cause, fmt.Errorf("restoration sync failed, inspect history %s and stage %s: %w", tx.changes.ID, tx.stageRoot, err))
			}
		}
		return tx.cancelRecord(cause)
	}
	if tx.record != nil {
		if err := tx.record.SyncSwap(tx.originalPath, backupPath); err != nil {
			return restore(err)
		}
	}
	if err := tx.rename(tx.stagePath, tx.originalPath); err != nil {
		return restore(err)
	}
	if tx.changes.Binding != nil {
		if err := tx.record.PublishBinding(tx.stageRoot); err != nil {
			// The binding was not replaced. Move the new platform back to
			// staging before restoring the original. Keep both on any doubt.
			if rollback := tx.rename(tx.originalPath, tx.stagePath); rollback != nil {
				tx.preserveStage = true
				return fmt.Errorf("MAME binding: %v; platform rollback failed, original %s, stage %s: %w", err, backupPath, tx.stageRoot, rollback)
			}
			return restore(err)
		}
	}
	tx.published = true
	tx.backupPath = backupPath
	if tx.record != nil {
		err := errors.Join(tx.record.SyncSwap(tx.stagePath, tx.originalPath), tx.record.SyncBinding(tx.stageRoot))
		if err == nil {
			err = tx.record.Commit()
		}
		if err != nil {
			return fmt.Errorf("platform activated, history %s needs verification; original retained at %s: %w", tx.changes.ID, backupPath, err)
		}
	}
	if keepBackup && tx.changes.Binding != nil {
		if err := tx.record.RestoreBinding(backupPath); err != nil {
			return fmt.Errorf("MAME transaction published, original binding remains in history but backup incomplete: %w", err)
		}
	}
	if !keepBackup {
		if err := tx.removeOriginal(backupPath); err != nil {
			return fmt.Errorf("platform applied; could not remove temporary original at %s: %w", backupPath, err)
		}
		tx.backupPath = ""
	}
	return nil
}

func (transaction *platformTransaction) abort() {
	if transaction == nil || transaction.preserveStage {
		return
	}
	if transaction.previewRoot != "" {
		_ = os.RemoveAll(transaction.previewRoot)
		return
	}
	_ = catalogfs.RemoveAll(transaction.stageRoot)
}

func (tx *platformTransaction) describeFold(g Group) {
	if g.native {
		tx.changes.CatalogSchema = 2
	}
	a := catalogtxn.Action{Kind: "merge", Inputs: []string{g.Keep.Folder}, Targets: []string{g.Keep.Folder}}
	for _, other := range g.Merge {
		a.Inputs = append(a.Inputs, other.Folder)
	}
	if g.Ignored {
		a.Kind = "separate"
		a.Targets = a.Inputs[1:]
	} else {
		for _, f := range g.FileChanges {
			a.Transfers = append(a.Transfers, catalogtxn.Transfer{
				Kind: f.Action, From: filepath.ToSlash(filepath.Join(f.FromFolder, f.Path)),
				To: filepath.ToSlash(filepath.Join(g.Keep.Folder, f.Target)),
			})
		}
	}
	tx.changes.Actions = append(tx.changes.Actions, a)
}

func (tx *platformTransaction) describeSplit(g SplitGroup) {
	a := catalogtxn.Action{Kind: "split", Inputs: []string{g.Folder}}
	for _, part := range g.Parts {
		a.Targets = append(a.Targets, part.Folder)
	}
	for _, f := range g.Files {
		from := filepath.ToSlash(filepath.Join(g.Folder, f.Path))
		for _, target := range f.Targets {
			to := filepath.ToSlash(filepath.Join(target.Folder, target.Path))
			if from == to {
				continue
			}
			kind := "move"
			if len(f.Targets) > 1 {
				kind = "share"
			}
			a.Transfers = append(a.Transfers, catalogtxn.Transfer{Kind: kind, From: from, To: to})
		}
	}
	tx.changes.Actions = append(tx.changes.Actions, a)
}

// Platform creation and its inverse have only one live rename. Preserve
// the original and the prepared record whenever finalization fails.
func (tx *platformTransaction) activateTransition(backup string, keep bool) error {
	create := tx.changes.PlatformDelta == 1
	from, to := tx.originalPath, backup
	if create {
		from, to = tx.stagePath, tx.originalPath
		if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
			return tx.cancelRecord(err)
		}
		if err := tx.checkCurrent(); err != nil {
			return tx.cancelRecord(err)
		}
	}
	if err := tx.rename(from, to); err != nil {
		return tx.cancelRecord(err)
	}
	tx.published = true
	if !create {
		tx.backupPath = backup
	}
	if tx.record == nil {
		// The unrecorded DAT path can create a platform, never remove one.
		return nil
	}
	err := tx.record.SyncSwap(from, to)
	if err == nil {
		err = tx.record.Commit()
	}
	if err != nil {
		return fmt.Errorf("platform transition published, inspect history %s: %w", tx.changes.ID, err)
	}
	if !create && !keep {
		if err := tx.removeOriginal(backup); err != nil {
			return fmt.Errorf("platform removed, cleanup pending at %s: %w", backup, err)
		}
		tx.backupPath = ""
	}
	return nil
}

// Check only owners changed by the swap. In particular, a merge can consume
// an unsupported card even when its resulting documents look entirely v1.
func (tx *platformTransaction) checkSchemas(files []catalogtxn.Change) error {
	if tx.changes.BeforeSchema == 2 && tx.changes.CatalogSchema == 2 {
		return tx.checkNativeEditSchemas()
	}
	if tx.changes.BeforeSchema != 0 {
		return tx.checkMigrationSchemas()
	}
	if tx.changes.CatalogSchema == 2 {
		// Both sides must be native. This path never upgrades a v1 card.
		links := map[string]bool{}
		splits := map[string]bool{}
		for _, action := range tx.changes.Actions {
			if action.Kind == "split" {
				for _, name := range action.Inputs {
					splits[name] = true
				}
			}
		}
		var missing map[string]string
		for _, dir := range []string{tx.originalPath, tx.stagePath} {
			if err := tx.ctx.Err(); err != nil {
				return err
			}
			if dir == tx.originalPath && tx.changes.PlatformDelta == 1 {
				continue
			}
			cards, err := catalogmodel.ReadNativePlatform(dir)
			if err != nil {
				return err
			}
			if dir == tx.originalPath {
				missing = catalogmodel.UnresolvedAddons(cards)
				for _, c := range cards {
					links[c.Folder] = c.Game.AddonFor != nil
					if ref := c.Game.AddonFor; ref != nil {
						if splits[ref.Card] {
							return fmt.Errorf("split of %q requires review of addon_for on %q", ref.Card, c.Folder)
						}
					}
				}
			} else if err := checkAddonTransition(links, missing, cards); err != nil {
				return err
			}
		}
		return nil
	}
	seen := map[string]bool{}
	for _, f := range files {
		name, _, child := strings.Cut(f.Path, "/")
		if !child || seen[name] {
			continue
		}
		if err := tx.ctx.Err(); err != nil {
			return err
		}
		seen[name] = true
		for _, base := range []string{tx.originalPath, tx.stagePath} {
			if err := catalogschema.CheckCard(filepath.Join(base, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// A schema transition replaces every card, preserving its folder. Check both
// complete graphs even on undo, when the destination is a legacy platform.
func (tx *platformTransaction) checkMigrationSchemas() error {
	c := tx.changes
	if !tx.history || (!tx.full && !tx.before.IsMetadata()) || c.Binding != nil || c.PlatformDelta != 0 || len(c.Actions) != 1 ||
		!(c.BeforeSchema == 1 && c.CatalogSchema == 2 || c.BeforeSchema == 2 && c.CatalogSchema == 1) {
		return fmt.Errorf("invalid schema transition or missing full history")
	}
	a := c.Actions[0]
	if len(a.Inputs) == 0 || !slices.Equal(a.Inputs, a.Targets) {
		return fmt.Errorf("invalid migration scope")
	}
	// Inspect schema 1 first in both directions. Keep only the cards that
	// need an assembly proof while reading the complete native platform.
	legacyDir, nativeDir := tx.originalPath, tx.stagePath
	if c.BeforeSchema == 2 {
		legacyDir, nativeDir = nativeDir, legacyDir
	}
	unresolved := map[string]*catalogmodel.Card{}
	for _, side := range []struct {
		dir     string
		version int
	}{{legacyDir, 1}, {nativeDir, 2}} {
		if err := tx.ctx.Err(); err != nil {
			return err
		}
		version, err := catalogschema.DetectPlatformVersion(side.dir)
		if err != nil {
			return err
		}
		if version != side.version {
			return fmt.Errorf("migration expected schema %d, found %d", side.version, version)
		}
		cards, err := catalogmodel.ReadPlatform(side.dir)
		if err != nil {
			return err
		}
		var companions map[string]bool
		if side.version == 2 {
			companions, err = dat.VerifyCrossReviews(unresolved, cards)
			if err != nil {
				return err
			}
			if err := unresolvedAddon(cards); err != nil {
				return err
			}
		}
		if len(cards) != len(a.Inputs) {
			return fmt.Errorf("migration must cover every card on the platform")
		}
		for i, card := range cards {
			if card.Folder != a.Inputs[i] || card.Version != side.version || (side.version == 2 && len(card.Holds) > 0) || len(card.Inventory) > 0 {
				return fmt.Errorf("migration expected resolved schema %d card %q, found %q (schema %d)", side.version, a.Inputs[i], card.Folder, card.Version)
			}
			if side.version == 1 {
				if len(card.Holds) > 0 {
					unresolved[card.Folder] = card
				}
				continue
			}
			if companions[card.Folder] {
				continue
			}
			if old := unresolved[card.Folder]; old != nil {
				if err := verifyDiscAssembly(old, card); err != nil {
					return fmt.Errorf("migration assembly %q: %w", card.Folder, err)
				}
			} else if card.HasDeferredDiscs() {
				return fmt.Errorf("migration review on %q requires unresolved legacy discs", card.Folder)
			} else if card.Game.AddonFor != nil {
				return fmt.Errorf("migration addon_for on %q requires reviewed legacy fragments", card.Folder)
			}
		}
	}
	return nil
}
